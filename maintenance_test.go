package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"epg-go/internal/store"
)

func TestDatabaseOptions(t *testing.T) {
	for _, name := range []string{"--db-stats", "--vacuum"} {
		opts, err := parseOptions([]string{name, "--db=custom.db"})
		if err != nil || opts.db != "custom.db" || opts.dbStats != (name == "--db-stats") || opts.vacuum != (name == "--vacuum") {
			t.Errorf("%s: got %+v, %v", name, opts, err)
		}
		for _, other := range []string{"--once", "-n", "--print-config"} {
			if _, err := parseOptions([]string{name, other}); err == nil {
				t.Errorf("accepted %s with %s", name, other)
			}
		}
	}
	for _, args := range [][]string{{"--db-stats", "--vacuum"}, {"-db-stats"}, {"-vacuum"}, {"-v"}} {
		if _, err := parseOptions(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestStatsReport(t *testing.T) {
	stats := store.Stats{
		FileBytes: 3 << 20, WALBytes: 2 << 20, PageSize: 4096, Pages: 1024, FreePages: 64,
		AutoVacuum: "NONE",
	}
	report := statsReport("old.db", stats)
	for _, want := range []string{"old.db", "3.00 MiB", "4.00 MiB", "3.75 MiB", "0.25 MiB", "6.25%", "2.00 MiB", "4096 B", "NONE", "--vacuum"} {
		if !strings.Contains(report, want) {
			t.Errorf("report missing %q in %s", want, report)
		}
	}
	if strings.Contains(report, "上次采集成功") {
		t.Fatal("legacy database has no recorded refresh time")
	}
	stats.AutoVacuum = "INCREMENTAL"
	stats.LastSuccess = time.Date(2026, 12, 31, 16, 5, 0, 0, time.UTC)
	report = statsReport("new.db", stats)
	if strings.Contains(report, "--vacuum") || !strings.Contains(report, "2027-01-01 00:05:00（北京时间）") {
		t.Fatalf("unexpected incremental report: %s", report)
	}
}

func TestDatabaseCommands(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "测试 节目.db"
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"--db-stats", "--vacuum"} {
		opts, err := parseOptions([]string{name, "-d", path, "-c", "missing.yaml", "-l", "invalid"})
		if err != nil {
			t.Fatal(err)
		}
		// Maintenance must not read the missing YAML or start the listener.
		if err := run(opts); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		opts.db = "absent.db"
		if err := run(opts); err == nil {
			t.Fatalf("%s accepted a nonexistent database", name)
		}
	}
	for _, path := range []string{"epg.db", "absent.db"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("maintenance should not create %s", path)
		}
	}
}

func TestDefaultDatabasePath(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	if err := os.WriteFile("local.yaml", []byte("channels: [{id: local, name: Test}]"), 0600); err != nil {
		t.Fatal(err)
	}
	invoke := func(args ...string) error {
		t.Helper()
		opts, err := parseOptions(args)
		if err != nil {
			t.Fatal(err)
		}
		return run(opts)
	}

	// Even a valid database at the old location must be ignored by default.
	if err := invoke("--once", "-c", "local.yaml", "-d", "epg.db"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile("epg.db")
	if err != nil {
		t.Fatal(err)
	}
	commands := []string{"--db-stats", "--vacuum"}
	for _, name := range commands {
		if err := invoke(name); err == nil {
			t.Fatalf("%s used the old database", name)
		}
	}
	if _, err := os.Stat("data"); !os.IsNotExist(err) {
		t.Fatal("an explicit database or maintenance command created data/")
	}
	if err := invoke("--once", "-c", "local.yaml"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Inspect(t.Context(), filepath.Join("data", "epg.db")); err != nil {
		t.Fatal(err)
	}
	for _, name := range commands {
		if err := invoke(name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if after, err := os.ReadFile("epg.db"); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("old database changed or disappeared: %v", err)
	}

	// A launcher can spell the default path with a leading ./ on either OS.
	t.Chdir(t.TempDir())
	if err := invoke("--once", "-c", filepath.Join(work, "local.yaml"), "-d", "./data/epg.db"); err != nil {
		t.Fatal(err)
	}
}
