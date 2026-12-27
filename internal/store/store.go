// Package store keeps one atomic schedule per channel and broadcast day.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"epg-go/internal/model"

	_ "modernc.org/sqlite"
)

type Store struct {
	db   *sql.DB
	path string
}

func Open(path string) (*Store, error) {
	db, err := connect(path, "rwc")
	if err != nil {
		return nil, err
	}
	// Pointer maps must be enabled before the first table and before WAL.
	// Never rebuild an existing database during normal startup.
	var pages int64
	err = db.QueryRow("PRAGMA page_count").Scan(&pages)
	if err == nil && pages == 0 {
		_, err = db.Exec("PRAGMA auto_vacuum=INCREMENTAL")
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	_, err = db.Exec(`
		PRAGMA journal_mode=WAL;
		CREATE TABLE IF NOT EXISTS schedules (
			day INTEGER NOT NULL,
			channel TEXT NOT NULL,
			source TEXT NOT NULL,
			coverage INTEGER NOT NULL CHECK(coverage BETWEEN 1 AND 86400),
			updated INTEGER NOT NULL,
			programmes TEXT NOT NULL,
			PRIMARY KEY(day, channel)
		) WITHOUT ROWID;
		CREATE TABLE IF NOT EXISTS epg_state (
			key TEXT PRIMARY KEY,
			value INTEGER NOT NULL
		) WITHOUT ROWID;`)
	if err == nil {
		err = initSearch(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, path: path}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Save also enforces retention when all sources fail. Missing keys never
// delete a day. Only real, normalized listings are supplied by the collector.
func (s *Store) Save(ctx context.Context, now time.Time, g model.Guide, priority model.Priority) error {
	today := model.Midnight(now)
	from, until := today.AddDate(0, 0, -model.History), today.AddDate(0, 0, model.Future+1)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM schedules WHERE day < ?", from.Unix()); err != nil {
		return err
	}

	prev, err := tx.PrepareContext(ctx, "SELECT source, coverage FROM schedules WHERE day=? AND channel=?")
	if err != nil {
		return err
	}
	defer prev.Close()
	// Compare the stored JSON in SQLite so identical refreshes leave both the
	// programme pages and the content timestamp untouched.
	put, err := tx.PrepareContext(ctx, `
		INSERT INTO schedules(day,channel,source,coverage,updated,programmes) VALUES(?,?,?,?,?,?)
		ON CONFLICT(day,channel) DO UPDATE SET
			source=excluded.source, coverage=excluded.coverage,
			updated=excluded.updated, programmes=excluded.programmes
		WHERE schedules.source <> excluded.source
		   OR schedules.coverage <> excluded.coverage
		   OR schedules.programmes <> excluded.programmes`)
	if err != nil {
		return err
	}
	defer put.Close()

	for k, d := range g {
		if k.Date.Before(from) || !k.Date.Before(until) || len(d.Programmes) == 0 {
			continue
		}
		coverage := d.Coverage()
		var source string
		var seconds int64
		err := prev.QueryRowContext(ctx, k.Date.Unix(), k.Channel).Scan(&source, &seconds)
		if err == nil {
			if !model.Prefer(coverage, priority(k.Channel, d.Source), time.Duration(seconds)*time.Second, priority(k.Channel, source)) {
				continue
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		data, err := json.Marshal(d.Programmes)
		if err != nil {
			return err
		}
		res, err := put.ExecContext(ctx, k.Date.Unix(), k.Channel, d.Source, int64(coverage/time.Second), now.Unix(), string(data))
		if err != nil {
			return err
		}
		changed, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 0 {
			if err := indexDay(ctx, tx, k.Date.Unix(), k.Channel, d.Programmes); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// queryDays restricts both detailed and summary reads before touching the JSON.
func (s *Store) queryDays(ctx context.Context, from, until time.Time, ids []string, columns string) (*sql.Rows, error) {
	query := "SELECT day,channel,source,updated," + columns + " FROM schedules WHERE day>=? AND day<?"
	args := []any{from.Unix(), until.Unix()}
	if len(ids) > 0 {
		query += " AND channel IN (?" + strings.Repeat(",?", len(ids)-1) + ")"
		for _, id := range ids {
			args = append(args, id)
		}
	}
	return s.db.QueryContext(ctx, query, args...)
}

// Read returns a consistent snapshot and the most recent content change
// for the selected channels in the requested date range. Omit ids for all.
func (s *Store) Read(ctx context.Context, from, until time.Time, ids ...string) (model.Guide, time.Time, error) {
	rows, err := s.queryDays(ctx, from, until, ids, "programmes")
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()
	g := make(model.Guide)
	var last time.Time
	for rows.Next() {
		var k model.Key
		var d model.Day
		var date, updated int64
		var data []byte
		if err := rows.Scan(&date, &k.Channel, &d.Source, &updated, &data); err != nil {
			return nil, time.Time{}, err
		}
		k.Date = time.Unix(date, 0).In(model.Zone)
		if err := json.Unmarshal(data, &d.Programmes); err != nil {
			return nil, time.Time{}, err
		}
		g[k] = d
		if t := time.Unix(updated, 0).In(model.Zone); t.After(last) {
			last = t
		}
	}
	return g, last, rows.Err()
}

type Summary struct {
	Source         string
	Minutes, Count int
}

// Coverage uses saved durations and counts real programmes inside SQLite.
// It never transfers titles or descriptions to the dashboard.
func (s *Store) Coverage(ctx context.Context, from, until time.Time, ids ...string) (map[model.Key]Summary, time.Time, error) {
	rows, err := s.queryDays(ctx, from, until, ids, "coverage/60,json_array_length(programmes)")
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()
	result := make(map[model.Key]Summary)
	var last time.Time
	for rows.Next() {
		var k model.Key
		var d Summary
		var date, updated int64
		if err := rows.Scan(&date, &k.Channel, &d.Source, &updated, &d.Minutes, &d.Count); err != nil {
			return nil, time.Time{}, err
		}
		k.Date = time.Unix(date, 0).In(model.Zone)
		result[k] = d
		if t := time.Unix(updated, 0).In(model.Zone); t.After(last) {
			last = t
		}
	}
	return result, last, rows.Err()
}

// Archived reports days with enough history to skip another backfill. A short
// fragment from a midnight split should not prevent a full-day lookup.
func (s *Store) Archived(ctx context.Context, from, until time.Time) (map[model.Key]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT day,channel FROM schedules WHERE day>=? AND day<? AND coverage>=?", from.Unix(), until.Unix(), 12*3600)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := make(map[model.Key]bool)
	for rows.Next() {
		var day int64
		var id string
		if err := rows.Scan(&day, &id); err != nil {
			return nil, err
		}
		keys[model.Key{Date: time.Unix(day, 0).In(model.Zone), Channel: id}] = true
	}
	return keys, rows.Err()
}
