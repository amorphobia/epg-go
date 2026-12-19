package store

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"epg-go/internal/model"
)

func TestConcurrentSnapshots(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	today := model.Midnight(time.Now())
	guide := func(version int) model.Guide {
		g := make(model.Guide)
		for _, id := range []string{"one", "two"} {
			g[model.Key{Channel: id, Date: today}] = model.Day{Source: "a", Programmes: []model.Programme{{
				Start: today, Stop: today.Add(time.Hour), Title: strconv.Itoa(version),
			}}}
		}
		return g
	}
	rank := func(_, _ string) int { return 0 }
	if err := db.Save(ctx, today, guide(0), rank); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for i := 1; i <= 20; i++ {
			if err := db.Save(ctx, today, guide(i), rank); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for range 20 {
		g, _, err := db.Read(ctx, today, today.AddDate(0, 0, 1))
		if err != nil || len(g) != 2 {
			t.Fatalf("incomplete read: %v, %v", g, err)
		}
		a := g[model.Key{Channel: "one", Date: today}].Programmes[0].Title
		b := g[model.Key{Channel: "two", Date: today}].Programmes[0].Title
		if a != b {
			t.Fatalf("mixed versions %q and %q", a, b)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestReadChannel(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	today := model.Midnight(time.Now())
	tomorrow := today.AddDate(0, 0, 1)
	for i, id := range []string{"湖南卫视", "CCTV5+"} {
		g := model.Guide{
			{Channel: id, Date: today}: {Source: "s", Programmes: []model.Programme{
				{Title: id, Start: today, Stop: tomorrow},
			}},
		}
		if err := db.Save(ctx, today.Add(time.Duration(i)*time.Hour), g, func(string, string) int { return 0 }); err != nil {
			t.Fatal(err)
		}
	}
	g, updated, err := db.Read(ctx, today, tomorrow, "湖南卫视")
	if err != nil {
		t.Fatal(err)
	}
	if len(g) != 1 || len(g[model.Key{Channel: "湖南卫视", Date: today}].Programmes) != 1 || !updated.Equal(today) {
		t.Fatalf("single channel snapshot included other data: %v, %v", g, updated)
	}
}

func TestCoverageAndFilteredRead(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	today := model.Midnight(time.Now())
	tomorrow := today.AddDate(0, 0, 1)
	key := model.Key{Channel: "频道'1", Date: today}
	second := model.Key{Channel: "频道2", Date: today}
	d := model.Day{Source: "real", Programmes: []model.Programme{
		{Title: "早间", Start: today, Stop: today.Add(time.Minute)},
		{Title: "午间", Start: today.Add(time.Hour), Stop: today.Add(time.Hour + 59*time.Second)},
	}}
	g := model.Guide{key: d, second: d}
	if err := db.Save(ctx, today, g, func(string, string) int { return 0 }); err != nil {
		t.Fatal(err)
	}
	// Neither an unselected channel nor the next day should be decoded or counted.
	for _, excluded := range []model.Key{{Channel: "skip", Date: today}, {Channel: key.Channel, Date: tomorrow}} {
		if _, err := db.db.ExecContext(ctx, "INSERT INTO schedules VALUES(?,?, 'excluded', 60, ?, 'invalid')",
			excluded.Date.Unix(), excluded.Channel, tomorrow.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	ids := []string{key.Channel, second.Channel}
	summary, updated, err := db.Coverage(ctx, today, tomorrow, ids...)
	want := Summary{Source: "real", Minutes: 1, Count: 2}
	if err != nil || len(summary) != 2 || summary[key] != want || summary[second] != want || !updated.Equal(today) {
		t.Fatalf("unexpected coverage: %v, %v, %v", summary, updated, err)
	}
	guide, updated, err := db.Read(ctx, today, tomorrow, ids...)
	if err != nil || len(guide) != 2 || len(guide[key].Programmes) != 2 || !updated.Equal(today) {
		t.Fatalf("unexpected filtered snapshot: %v, %v, %v", guide, updated, err)
	}
}

func TestShortOvernightFragmentStillNeedsBackfill(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	today := model.Midnight(time.Now())
	date := today.AddDate(0, 0, -8)
	key := model.Key{Channel: "tv", Date: date}
	g := model.Guide{key: {Source: "a", Programmes: []model.Programme{{Start: date, Stop: date.Add(5 * time.Minute), Title: "尾声"}}}}
	if err := db.Save(t.Context(), today, g, func(string, string) int { return 0 }); err != nil {
		t.Fatal(err)
	}
	archived, err := db.Archived(t.Context(), date, today)
	if err != nil || archived[key] {
		t.Fatalf("fragment treated as complete: %v", err)
	}
}

func TestHistoryRestartAndFailedRefresh(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guide.db")
	open := func() *Store {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	now := model.Midnight(time.Now())
	at := func(delta int) time.Time { return now.AddDate(0, 0, delta) }
	key := func(delta int) model.Key { return model.Key{Channel: "tv", Date: at(delta)} }
	day := func(delta int, title, source string, length time.Duration) model.Day {
		return model.Day{Source: source, Programmes: []model.Programme{{Title: title, Start: at(delta), Stop: at(delta).Add(length)}}}
	}
	rank := func(_, src string) int {
		if src == "primary" {
			return 0
		}
		return 1
	}
	save := func(when time.Time, g model.Guide) {
		t.Helper()
		if err := s.Save(ctx, when, g, rank); err != nil {
			t.Fatal(err)
		}
	}
	g := make(model.Guide)
	for i := -31; i <= 8; i++ {
		g[key(i)] = day(i, "初稿", "primary", 24*time.Hour)
	}
	save(now, g)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open()
	defer s.Close()
	dates, err := s.Archived(ctx, at(-31), at(9))
	if err != nil || len(dates) != 38 || !dates[key(-30)] || !dates[key(7)] {
		t.Fatalf("dates = %d, %v", len(dates), err)
	}
	save(now.Add(time.Hour), model.Guide{
		key(-1): day(-1, "修正", "primary", 24*time.Hour),
		key(0):  day(0, "不完整", "primary", time.Hour),
		key(1):  day(1, "次选", "backup", 24*time.Hour),
		key(2):  {},
		key(3):  day(3, "缺尾档", "primary", 23*time.Hour),
	})
	save(at(1), nil)
	got, last, err := s.Read(ctx, at(-31), at(9))
	if err != nil || len(got) != 37 || !last.Equal(now.Add(time.Hour)) || len(got[key(-30)].Programmes) != 0 {
		t.Fatalf("read %d, %v, %v", len(got), last, err)
	}
	for i, want := range map[int]string{-1: "修正", 0: "初稿", 1: "初稿", 2: "初稿", 3: "初稿"} {
		if got[key(i)].Programmes[0].Title != want {
			t.Errorf("unexpected replacement at %d", i)
		}
	}
}
