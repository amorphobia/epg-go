package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"epg-go/internal/model"
)

const walLimit = 16 << 20

// Use URI modes ro and rw for maintenance so a mistyped path cannot create a
// database. Apply connection-local settings again if database/sql reconnects.
func connect(path, mode string) (*sql.DB, error) {
	dsn := ":memory:"
	if path != ":memory:" || mode != "rwc" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
		if u.Path[0] != '/' { // A Windows drive letter is part of the path, not a URI host.
			u.Path = "/" + u.Path
		}
		dsn = u.String()
	}
	q := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(5000)"}}
	if mode != "ro" {
		q.Add("_pragma", fmt.Sprintf("journal_size_limit(%d)", walLimit))
	}
	db, err := sql.Open("sqlite", dsn+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// Stats distinguishes logical page counts (including pending WAL changes)
// from the sizes of files currently on disk.
type Stats struct {
	FileBytes, WALBytes, PageSize, Pages, FreePages int64
	AutoVacuum                                      string
	LastSuccess                                     time.Time
}

func (s Stats) SizeBytes() int64 { return s.Pages * s.PageSize }
func (s Stats) FreeBytes() int64 { return s.FreePages * s.PageSize }
func (s Stats) FreePercent() float64 {
	if s.Pages == 0 {
		return 0
	}
	return 100 * float64(s.FreePages) / float64(s.Pages)
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func pageStats(ctx context.Context, q rowQuerier) (Stats, error) {
	var st Stats
	err := q.QueryRowContext(ctx, `
		SELECT page_size, page_count, freelist_count,
			CASE auto_vacuum WHEN 1 THEN 'FULL' WHEN 2 THEN 'INCREMENTAL' ELSE 'NONE' END
		FROM pragma_page_size, pragma_page_count, pragma_freelist_count, pragma_auto_vacuum`).
		Scan(&st.PageSize, &st.Pages, &st.FreePages, &st.AutoVacuum)
	return st, err
}

func walBytes(path string) (int64, error) {
	if path == ":memory:" {
		return 0, nil
	}
	info, err := os.Stat(path + "-wal")
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// Inspect opens an existing database read-only, without running Open's schema
// initialization or triggering a WAL checkpoint.
func Inspect(ctx context.Context, path string) (Stats, error) {
	db, err := connect(path, "ro")
	if err != nil {
		return Stats{}, err
	}
	defer db.Close()
	return inspect(ctx, db, path)
}

func inspect(ctx context.Context, db *sql.DB, path string) (Stats, error) {
	var schedules, state bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='schedules')
		       AND (SELECT count(*) FROM pragma_table_info('schedules')
		            WHERE name IN ('day','channel','source','coverage','updated','programmes')) = 6,
		       EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='epg_state')`).
		Scan(&schedules, &state)
	if err != nil {
		return Stats{}, err
	}
	if !schedules {
		return Stats{}, errors.New("未找到匹配的 schedules 表，请检查节目单数据库路径")
	}
	st, err := pageStats(ctx, db)
	if err != nil {
		return Stats{}, err
	}
	// Databases created by earlier versions have no refresh metadata.
	if state {
		var last int64
		err = db.QueryRowContext(ctx, "SELECT value FROM epg_state WHERE key='last_success'").Scan(&last)
		if err == nil {
			st.LastSuccess = time.Unix(last, 0).In(model.Zone)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return Stats{}, err
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return Stats{}, err
	}
	st.FileBytes = info.Size()
	st.WALBytes, err = walBytes(path)
	return st, err
}

// Vacuum is an explicit maintenance operation. Unlike normal startup it can
// rebuild a legacy NONE database to install the pointer maps for incremental GC.
func Vacuum(ctx context.Context, path string) (Stats, Stats, error) {
	db, err := connect(path, "rw")
	if err != nil {
		return Stats{}, Stats{}, err
	}
	defer db.Close()
	before, err := inspect(ctx, db, path)
	if err != nil {
		return Stats{}, Stats{}, err
	}
	if _, err = db.ExecContext(ctx, "PRAGMA auto_vacuum=INCREMENTAL; VACUUM"); err != nil {
		return before, Stats{}, err
	}
	if err = truncateWAL(ctx, db); err != nil {
		return before, Stats{}, err
	}
	after, err := inspect(ctx, db, path)
	if err == nil && after.AutoVacuum != "INCREMENTAL" {
		err = errors.New("未能启用增量回收")
	}
	return before, after, err
}

func truncateWAL(ctx context.Context, db *sql.DB) error {
	var busy, frames, copied int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &copied); err != nil {
		return err
	}
	if busy != 0 {
		return fmt.Errorf("数据库正忙，WAL 检查点未完成（%d/%d）", copied, frames)
	}
	return nil
}
