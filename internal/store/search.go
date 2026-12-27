package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"epg-go/internal/model"
)

// SearchFilter bounds a page by Beijing broadcast days [From, Until).
// Now stays fixed across pages. Terms are already lowercased by the caller.
type SearchFilter struct {
	From, Until, Now time.Time
	IDs, Terms       []string
	Status           string
	Exact            bool
	Limit, Offset    int
}

type SearchHit struct {
	Channel, Source, Title string
	Start, Stop            time.Time
}

// Invalidate whole days even if an older binary writes the database. An
// accepted Save rebuilds the day in its transaction. A source-only change
// needs no title changes since search reads the source from schedules.
func initSearch(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS programme_search (
			day INTEGER NOT NULL,
			channel TEXT NOT NULL,
			start INTEGER NOT NULL,
			stop INTEGER NOT NULL,
			title TEXT NOT NULL,
			folded TEXT,
			PRIMARY KEY(day, channel, start)
		) WITHOUT ROWID;
		CREATE TRIGGER IF NOT EXISTS search_on_delete AFTER DELETE ON schedules
		BEGIN
			DELETE FROM programme_search WHERE day=OLD.day AND channel=OLD.channel;
		END;
		CREATE TRIGGER IF NOT EXISTS search_on_update AFTER UPDATE OF programmes ON schedules
		WHEN NEW.programmes <> OLD.programmes
		BEGIN
			DELETE FROM programme_search WHERE day=OLD.day AND channel=OLD.channel;
		END;`)
	if err != nil {
		return err
	}

	// A schedule and all its titles commit together. Their existence is
	// enough to resume after an interruption without decoding indexed days.
	const batch = 64
	day, channel := int64(math.MinInt64), ""
	for {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		days, err := missingDays(tx, day, channel, batch)
		if err != nil {
			tx.Rollback()
			return err
		}
		for _, d := range days {
			day, channel = d.day, d.channel
			if err := indexDay(context.Background(), tx, day, channel, d.programmes); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if len(days) < batch {
			return nil
		}
	}
}

type pendingDay struct {
	day        int64
	channel    string
	programmes []model.Programme
}

func missingDays(tx *sql.Tx, day int64, channel string, limit int) ([]pendingDay, error) {
	rows, err := tx.Query(`
		SELECT day, channel, programmes FROM schedules AS s
		WHERE (day,channel) > (?,?) AND NOT EXISTS (
			SELECT 1 FROM programme_search AS p WHERE p.day=s.day AND p.channel=s.channel
		) ORDER BY day, channel LIMIT ?`, day, channel, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var days []pendingDay
	for rows.Next() {
		var d pendingDay
		var data []byte
		if err := rows.Scan(&d.day, &d.channel, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &d.programmes); err != nil {
			return nil, fmt.Errorf("建立节目搜索索引 %s %d：%w", d.channel, d.day, err)
		}
		days = append(days, d)
	}
	return days, rows.Err()
}

func indexDay(ctx context.Context, tx *sql.Tx, day int64, channel string, programmes []model.Programme) error {
	// Bound SQLite parameters and avoid one statement per programme.
	for len(programmes) > 0 {
		n := min(len(programmes), 128)
		args := make([]any, 0, 6*n)
		for _, p := range programmes[:n] {
			if p.Title == "" || p.Title == "精彩节目" {
				continue
			}
			// SQLite lower() only folds ASCII. Most titles need just one copy.
			var folded any
			if lower := strings.ToLower(p.Title); lower != p.Title {
				folded = lower
			}
			args = append(args, day, channel, p.Start.Unix(), p.Stop.Unix(), p.Title, folded)
		}
		programmes = programmes[n:]
		if len(args) == 0 {
			continue
		}
		query := "INSERT INTO programme_search(day,channel,start,stop,title,folded) VALUES " +
			"(?,?,?,?,?,?)" + strings.Repeat(",(?,?,?,?,?,?)", len(args)/6-1) +
			" ON CONFLICT(day,channel,start) DO NOTHING"
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

// Search reads only the selected titles. No description or day JSON needs
// decoding, and the source lookup runs only for the resulting page.
func (s *Store) Search(ctx context.Context, f SearchFilter) ([]SearchHit, error) {
	today := model.Midnight(f.Now)
	where := "day>=? AND day<?"
	args := []any{f.From.Unix(), f.Until.Unix()}
	switch f.Status {
	case "live":
		where += " AND day=? AND start<=? AND stop>?"
		args = append(args, today.Unix(), f.Now.Unix(), f.Now.Unix())
	case "upcoming":
		where += " AND day>=? AND start>?"
		args = append(args, today.Unix(), f.Now.Unix())
	case "past":
		where += " AND day<=? AND stop<=?"
		args = append(args, today.Unix(), f.Now.Unix())
	case "all", "":
	default:
		return nil, fmt.Errorf("未知节目状态 %q", f.Status)
	}
	for _, term := range f.Terms {
		if f.Exact {
			where += " AND coalesce(folded,title)=?"
		} else {
			where += " AND instr(coalesce(folded,title),?)>0"
		}
		args = append(args, term)
	}
	if len(f.IDs) != 0 {
		where += " AND channel IN (?" + strings.Repeat(",?", len(f.IDs)-1) + ")"
		for _, id := range f.IDs {
			args = append(args, id)
		}
	}
	// Among unfinished broadcasts, ascending start already puts live shows
	// ahead of future ones. Ended broadcasts are ordered newest first.
	query := `
		SELECT p.channel, (SELECT source FROM schedules s WHERE s.day=p.day AND s.channel=p.channel),
		       p.title, p.start, p.stop
		FROM (
			SELECT day, channel, title, start, stop FROM programme_search WHERE ` + where + `
			ORDER BY stop<=?, CASE WHEN stop<=? THEN -stop ELSE start END, channel, start
			LIMIT ? OFFSET ?
		) AS p`
	args = append(args, f.Now.Unix(), f.Now.Unix(), f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []SearchHit
	for rows.Next() {
		var hit SearchHit
		var start, stop int64
		if err := rows.Scan(&hit.Channel, &hit.Source, &hit.Title, &start, &stop); err != nil {
			return nil, err
		}
		hit.Start = time.Unix(start, 0).In(model.Zone)
		hit.Stop = time.Unix(stop, 0).In(model.Zone)
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}
