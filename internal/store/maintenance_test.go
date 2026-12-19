package store

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"epg-go/internal/model"
)

func TestReclaimThresholds(t *testing.T) {
	for _, tt := range []struct {
		mode                    string
		size, pages, free, want int64
	}{
		{"INCREMENTAL", 4096, 8192, 4096, 0},  // exactly 16 MiB
		{"INCREMENTAL", 4096, 25000, 5000, 0}, // exactly 20%
		{"INCREMENTAL", 4096, 25000, 5001, 1024},
		{"INCREMENTAL", 8192, 8192, 2049, 512},
		{"INCREMENTAL", 65536, 512, 257, 64},
		{"NONE", 4096, 8192, 5000, 0},
		{"FULL", 4096, 8192, 5000, 0},
	} {
		st := Stats{AutoVacuum: tt.mode, PageSize: tt.size, Pages: tt.pages, FreePages: tt.free}
		if n := st.reclaimPages(); n != tt.want {
			t.Errorf("%+v: got %d pages, want %d", st, n, tt.want)
		}
	}
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func mustInspect(t *testing.T, path string) Stats {
	t.Helper()
	st, err := Inspect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestDailyReclaimAndWAL(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "EPG #1 % 中文.db")
	// Exercise an actual rollover at Beijing midnight and another --once
	// process on the same date, not just an in-memory timer.
	now := time.Date(2026, 12, 19, 15, 55, 0, 0, time.UTC)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var limit int64
	if err := s.db.QueryRow("PRAGMA journal_size_limit").Scan(&limit); err != nil || limit != walLimit {
		t.Fatalf("journal limit %d, err %v", limit, err)
	}
	// Retire a large old row. Force the WAL to stay large until maintenance.
	mustExec(t, s.db, "PRAGMA wal_autocheckpoint=0")
	mustExec(t, s.db, "INSERT INTO schedules VALUES(?, 'old', 'source', 1, ?, zeroblob(?))",
		model.Midnight(now).AddDate(0, 0, -31).Unix(), now.Unix(), 28<<20)
	if err := s.Save(ctx, now, nil, nil); err != nil {
		t.Fatal(err)
	}
	before := mustInspect(t, path)
	if before.AutoVacuum != "INCREMENTAL" || before.WALBytes <= walLimit || before.FreeBytes() < 27<<20 {
		t.Fatalf("unexpected initial state %+v", before)
	}
	// Reading stats must leave the uncheckpointed WAL alone.
	if again := mustInspect(t, path); again != before {
		t.Fatalf("stats changed the database: %+v -> %+v", before, again)
	}
	if err := s.FinishRefresh(ctx, now, true); err != nil {
		t.Fatal(err)
	}
	after := mustInspect(t, path)
	if delta := before.FreeBytes() - after.FreeBytes(); delta != reclaimBytes || after.WALBytes > walLimit || !after.LastSuccess.Equal(now) || after.SizeBytes() != after.FileBytes {
		t.Fatalf("one batch freed %d bytes: %+v -> %+v", delta, before, after)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	later := now.Add(time.Minute)
	if err := s.FinishRefresh(ctx, later, true); err != nil {
		t.Fatal(err)
	}
	same := mustInspect(t, path)
	if same.FreePages != after.FreePages || !same.LastSuccess.Equal(later) {
		t.Fatalf("repeated daily maintenance or stale refresh: %+v", same)
	}
	if err := s.FinishRefresh(ctx, now.Add(5*time.Minute), false); err != nil {
		t.Fatal(err)
	}
	next := mustInspect(t, path)
	if same.FreeBytes()-next.FreeBytes() != reclaimBytes || !next.LastSuccess.Equal(later) || next.FileBytes >= same.FileBytes {
		t.Fatalf("failed source day should reclaim space without advancing success: %+v -> %+v", same, next)
	}
	if err := s.FinishRefresh(ctx, now, true); err != nil {
		t.Fatal(err)
	}
	if stale := mustInspect(t, path); stale.FreePages != next.FreePages || !stale.LastSuccess.Equal(later) {
		t.Fatalf("out-of-order refresh reset maintenance state: %+v", stale)
	}
}

func TestLegacyDatabaseMigration(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mustExec(t, db, `PRAGMA auto_vacuum=NONE; PRAGMA journal_mode=WAL;
		CREATE TABLE schedules (
			day INTEGER NOT NULL, channel TEXT NOT NULL, source TEXT NOT NULL,
			coverage INTEGER NOT NULL CHECK(coverage BETWEEN 1 AND 86400),
			updated INTEGER NOT NULL, programmes TEXT NOT NULL,
			PRIMARY KEY(day, channel)
		) WITHOUT ROWID;
		CREATE TABLE padding(x); INSERT INTO padding VALUES (zeroblob(1048576)); DROP TABLE padding;`)
	date := time.Date(2026, 12, 19, 0, 0, 0, 0, model.Zone)
	const shows = `[{"start":"2026-12-19T00:00:00+08:00","stop":"2026-12-19T01:00:00+08:00","title":"历史节目"}]`
	mustExec(t, db, "INSERT INTO schedules VALUES(?, 'tv', 'source', 3600, ?, ?)", date.Unix(), date.Unix(), shows)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	st := mustInspect(t, path)
	if st.AutoVacuum != "NONE" || st.FreePages == 0 || !st.LastSuccess.IsZero() {
		t.Fatalf("legacy inspection: %+v", st)
	}
	check := func(mode string) {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		g, last, err := s.Read(ctx, date, date.AddDate(0, 0, 1))
		d := g[model.Key{Date: date, Channel: "tv"}]
		if err != nil || len(d.Programmes) != 1 || d.Programmes[0].Title != "历史节目" || d.Source != "source" || !last.Equal(date) {
			t.Fatalf("lost historical data: %+v %v %v", g, last, err)
		}
		if got := mustInspect(t, path); got.AutoVacuum != mode {
			t.Fatalf("unexpected mode: %+v", got)
		}
		if err := s.FinishRefresh(ctx, date, true); err != nil {
			t.Fatal(err)
		}
		var result string
		if err := s.db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
			t.Fatalf("integrity %s, %v", result, err)
		}
	}
	check("NONE")
	before, after, err := Vacuum(ctx, path)
	if err != nil || before.AutoVacuum != "NONE" || after.AutoVacuum != "INCREMENTAL" || after.FileBytes >= before.FileBytes || after.FreePages != 0 || !after.LastSuccess.Equal(date) {
		t.Fatalf("migration: %+v -> %+v, err %v", before, after, err)
	}
	check("INCREMENTAL")
}

func TestMaintenanceRejectsUnrelatedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "other.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "CREATE TABLE schedules (id INTEGER PRIMARY KEY, task TEXT)")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Vacuum(t.Context(), path); err == nil {
		t.Fatal("vacuum accepted a database from another application")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("modified an unrelated database")
	}
}
