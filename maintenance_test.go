package main

import (
	"os"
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
