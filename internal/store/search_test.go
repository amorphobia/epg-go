package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"epg-go/internal/model"
)

func TestSearch(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	day := time.Date(2026, 12, 19, 0, 0, 0, 0, model.Zone)
	now := day.Add(12 * time.Hour)
	prog := func(hour int, title string) model.Programme {
		start := day.Add(time.Duration(hour) * time.Hour)
		return model.Programme{Title: title, Start: start, Stop: start.Add(time.Hour), Description: "简介"}
	}
	g := model.Guide{
		{Channel: "b", Date: day}: {Source: "s", Programmes: []model.Programme{
			prog(9, "中国 早间"), prog(12, "中国 CIÉL 100%_"), prog(13, "精彩节目"), prog(14, "中国 晚间"),
		}},
		{Channel: "a'", Date: day}: {Source: "s", Programmes: []model.Programme{
			prog(11, "中国 正午"), prog(12, "中国 体育"), prog(13, "中国 午后"),
		}},
		{Channel: "b", Date: day.AddDate(0, 0, 1)}: {Source: "s", Programmes: []model.Programme{prog(24, "中国 明日")}},
	}
	if err := s.Save(t.Context(), now, g, nil); err != nil {
		t.Fatal(err)
	}
	f := SearchFilter{From: day, Until: day.AddDate(0, 0, 1), Now: now.UTC(), Limit: 30, Terms: []string{"中国"}}
	check := func(status string, want ...string) {
		t.Helper()
		f.Status = status
		got, err := s.Search(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, p := range got {
			if p.Start.Location() != model.Zone || p.Stop.Sub(p.Start) != time.Hour || p.Source != "s" {
				t.Fatalf("unexpected result %+v", p)
			}
			titles = append(titles, p.Title)
		}
		if !slices.Equal(titles, want) {
			t.Fatalf("%+v: got %q, want %q", f, titles, want)
		}
	}
	check("all", "中国 体育", "中国 CIÉL 100%_", "中国 午后", "中国 晚间", "中国 正午", "中国 早间")
	check("live", "中国 体育", "中国 CIÉL 100%_")
	check("past", "中国 正午", "中国 早间")
	check("upcoming", "中国 午后", "中国 晚间")
	f.Limit, f.Offset = 2, 1
	check("all", "中国 CIÉL 100%_", "中国 午后")
	f.Limit, f.Offset = 30, 0
	f.Until = day.AddDate(0, 0, 2)
	f.IDs = []string{"a'"}
	check("all", "中国 体育", "中国 午后", "中国 正午")
	f.IDs = []string{"b"}
	check("upcoming", "中国 晚间", "中国 明日")
	f.Terms = []string{"ciél", "%_", "中国"}
	check("all", "中国 CIÉL 100%_")
	f.Exact = true
	f.Terms = []string{"中国 ciél"}
	check("all")
	f.Terms = []string{"中国 ciél 100%_"}
	check("all", "中国 CIÉL 100%_")
	f.Exact = false
	for _, term := range []string{"精彩节目", "简介", "' OR 1=1 --"} {
		f.Terms = []string{term}
		check("all")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Search(ctx, f); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search: %v", err)
	}
}

func TestSearchSaveAndRetention(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	day := model.Midnight(time.Now())
	f := SearchFilter{From: day, Until: day.AddDate(0, 0, 1), Now: day, Terms: []string{"节目"}, Limit: 300}
	key := model.Key{Channel: "one", Date: day}
	rank := func(_, source string) int {
		if source == "primary" {
			return 0
		}
		return 1
	}
	save := func(title, source string, n int) error {
		d := model.Day{Source: source}
		for i := range n {
			start := day.Add(time.Duration(i) * time.Minute)
			d.Programmes = append(d.Programmes, model.Programme{Start: start, Stop: start.Add(time.Minute), Title: title})
		}
		return s.Save(ctx, day, model.Guide{key: d}, rank)
	}
	check := func(title, source string, n int) {
		t.Helper()
		hits, err := s.Search(ctx, f)
		if err != nil || len(hits) != n {
			t.Fatalf("want %d search results; got %d, %v", n, len(hits), err)
		}
		for _, hit := range hits {
			if hit.Title != title || hit.Source != source {
				t.Fatalf("stale index: %+v", hit)
			}
		}
	}
	if err := save("节目初稿", "backup", 130); err != nil {
		t.Fatal(err)
	}
	check("节目初稿", "backup", 130)
	// A failure in the second insert must not expose a partial new day.
	mustExec(t, s.db, `CREATE TRIGGER fail_index BEFORE INSERT ON programme_search
		WHEN NEW.start >= NEW.day+128*60 BEGIN SELECT RAISE(ABORT, 'index failed'); END`)
	if err := save("节目修正", "backup", 130); err == nil {
		t.Fatal("expected index failure")
	}
	check("节目初稿", "backup", 130)
	got, _, err := s.Read(ctx, f.From, f.Until)
	if err != nil || got[key].Programmes[0].Title != "节目初稿" {
		t.Fatalf("schedule was not rolled back: %v", err)
	}
	mustExec(t, s.db, "DROP TRIGGER fail_index")
	if err := save("节目修正", "backup", 130); err != nil {
		t.Fatal(err)
	}
	if err := save("节目修正", "primary", 130); err != nil {
		t.Fatal(err)
	}
	if err := save("节目残缺", "primary", 12); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, day, nil, nil); err != nil {
		t.Fatal(err)
	}
	check("节目修正", "primary", 130)
	if err := s.Save(ctx, day.AddDate(0, 0, model.History+1), nil, nil); err != nil {
		t.Fatal(err)
	}
	check("", "", 0)
}

func TestSearchBackfill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	day := time.Date(2026, 12, 19, 0, 0, 0, 0, model.Zone)
	const raw = `[{"start":"2026-12-19T00:00:00+08:00","stop":"2026-12-19T01:00:00+08:00","title":"回看节目"}]`
	// Simulate a legacy database plus one fully committed batch.
	for i := range 130 {
		mustExec(t, s.db, "INSERT INTO schedules VALUES(?,?,'a',3600,?,?)", day.Unix(), fmt.Sprintf("tv%03d", i), day.Unix(), raw)
	}
	mustExec(t, s.db, `CREATE TRIGGER interrupt BEFORE INSERT ON programme_search
		WHEN NEW.channel='tv099' BEGIN SELECT RAISE(ABORT, 'interrupted'); END`)
	if err := initSearch(s.db); err == nil {
		t.Fatal("expected interrupted backfill")
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM programme_search").Scan(&count); err != nil || count != 64 {
		t.Fatalf("committed %d rows, %v", count, err)
	}
	mustExec(t, s.db, `DROP TRIGGER interrupt; CREATE TRIGGER skip_existing BEFORE INSERT ON programme_search
		WHEN NEW.channel='tv001' BEGIN SELECT RAISE(ABORT, 're-indexed'); END`)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	f := SearchFilter{From: day, Until: day.AddDate(0, 0, 1), Now: day, Terms: []string{"回看"}, Limit: 200}
	hits, err := s.Search(t.Context(), f)
	if err != nil || len(hits) != 130 {
		t.Fatalf("missing old schedules, %d, %v", len(hits), err)
	}
}
