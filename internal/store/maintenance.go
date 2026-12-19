package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"epg-go/internal/model"
)

const (
	minFreeBytes = 16 << 20
	reclaimBytes = 4 << 20
)

func (st Stats) reclaimPages() int64 {
	// Both thresholds are strict. Use page counts to avoid rounding the ratio.
	if st.AutoVacuum != "INCREMENTAL" || st.FreeBytes() <= minFreeBytes || st.FreePages*5 <= st.Pages {
		return 0
	}
	return reclaimBytes / st.PageSize
}

// FinishRefresh runs after all sources, when new listings have already reused
// pages freed by retention. A single success timestamp covers an entire run.
func (s *Store) FinishRefresh(ctx context.Context, now time.Time, received bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// An earlier --once process may finish after a newer one.
	const record = `INSERT INTO epg_state(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value WHERE epg_state.value < excluded.value`
	if received {
		if _, err := tx.ExecContext(ctx, record, "last_success", now.Unix()); err != nil {
			return err
		}
	}
	// Keep the daily gate in the same transaction as reclamation, including
	// across process restarts and separate invocations of --once.
	res, err := tx.ExecContext(ctx, record, "checked_day", model.Midnight(now).Unix())
	if err != nil {
		return err
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return err
	}
	var pages int64
	if changed != 0 {
		st, err := pageStats(ctx, tx)
		if err != nil {
			return err
		}
		pages = st.reclaimPages()
		if pages > 0 {
			if err := incrementalVacuum(ctx, tx, pages); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// journal_size_limit only applies on reset. Also handle a large final
	// transaction without waiting for another write to restart the WAL.
	size, err := walBytes(s.path)
	if err != nil {
		return err
	}
	if size > walLimit {
		return truncateWAL(ctx, s.db)
	}
	if pages > 0 {
		// Propagate the smaller logical size to the main file when readers allow.
		_, err = s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
	}
	return err
}

func incrementalVacuum(ctx context.Context, tx *sql.Tx, pages int64) error {
	// SQLite reports one step per row. Drain the result to reclaim the batch.
	rows, err := tx.QueryContext(ctx, fmt.Sprintf("PRAGMA incremental_vacuum(%d)", pages))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}
