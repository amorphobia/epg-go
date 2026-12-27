package store

import (
	"path/filepath"
	"testing"
	"time"

	"epg-go/internal/model"
)

func TestSaveSkipsUnchangedProgrammes(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "guide.db")
	open := func() *Store {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	defer func() { s.Close() }()
	changes := func() int64 {
		t.Helper()
		var n int64
		if err := s.db.QueryRowContext(ctx, "SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	day := model.Midnight(time.Now())
	key := model.Key{Channel: "tv", Date: day}
	rank := func(_, source string) int {
		if source == "primary" {
			return 0
		}
		return 1
	}
	var want model.Day
	var lastChange time.Time
	for i, tt := range []struct {
		source, title string
		writes        int64
	}{
		{"backup", "初稿", 2}, // The schedule and its title index entry.
		{"backup", "初稿", 0},
		{"backup", "修正", 3},  // Update day, remove old title and insert correction.
		{"primary", "修正", 1}, // Same content, only source changes.
		{"backup", "初稿", 0},
		{"primary", "修正", 0},
	} {
		if i == 1 {
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = open()
		}
		now := day.Add(time.Duration(i) * time.Hour)
		next := model.Day{Source: tt.source, Programmes: []model.Programme{{
			Title: tt.title, Start: day, Stop: day.Add(time.Hour),
		}}}
		before := changes()
		if err := s.Save(ctx, now, model.Guide{key: next}, rank); err != nil {
			t.Fatal(err)
		}
		if n := changes() - before; n != tt.writes {
			t.Fatalf("refresh %d changed %d rows, want %d", i, n, tt.writes)
		}
		if tt.writes != 0 {
			want, lastChange = next, now
		}
		g, updated, err := s.Read(ctx, day, day.AddDate(0, 0, 1))
		got := g[key]
		if err != nil || !updated.Equal(lastChange) || got.Source != want.Source ||
			len(got.Programmes) != 1 || got.Programmes[0].Title != want.Programmes[0].Title {
			t.Fatalf("refresh %d: got %+v at %v, want %+v at %v, err %v", i, got, updated, want, lastChange, err)
		}
	}
}
