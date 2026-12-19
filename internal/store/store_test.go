package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"epg-go/internal/model"
)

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
	dates, err := s.Dates(ctx, at(-31), at(9))
	if err != nil || len(dates) != 38 || !dates[key(-30)] || !dates[key(7)] {
		t.Fatalf("dates = %d, %v", len(dates), err)
	}
	save(now.Add(time.Hour), model.Guide{
		key(-1): day(-1, "修正", "primary", 24*time.Hour),
		key(0):  day(0, "不完整", "primary", time.Hour),
		key(1):  day(1, "次选", "backup", 24*time.Hour),
		key(2):  {},
	})
	save(at(1), nil)
	got, last, err := s.Read(ctx, at(-31), at(9))
	if err != nil || len(got) != 37 || !last.Equal(now.Add(time.Hour)) || len(got[key(-30)].Programmes) != 0 {
		t.Fatalf("read %d, %v, %v", len(got), last, err)
	}
	for i, want := range map[int]string{-1: "修正", 0: "初稿", 1: "初稿", 2: "初稿"} {
		if got[key(i)].Programmes[0].Title != want {
			t.Errorf("unexpected replacement at %d", i)
		}
	}
}
