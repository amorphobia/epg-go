package model

import (
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	day := Midnight(time.Date(2026, 1, 31, 19, 0, 0, 0, time.UTC))
	if day.Format(time.DateOnly) != "2026-02-01" {
		t.Fatal(day)
	}
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }
	p := func(start, stop int, title string) Programme {
		return Programme{Start: at(start), Stop: at(stop), Title: title}
	}
	g := make(Guide)
	rank := func(_, _ string) int { return 0 }
	g.Add("a", map[string][]Programme{"1": {
		p(2, 5, "B"), p(-1, 3, "A"), p(0, 1, "dup"), p(2, 5, "B"),
		p(4, 6, " "), p(8, 7, "bad"), p(8, 36, "absurd"), p(23, 26, "晚间"),
	}}, day, at(48), rank)
	d := g[Key{"1", day}]
	if len(g) != 2 || len(d.Programmes) != 3 || d.Coverage() != 6*time.Hour || !d.Programmes[0].Stop.Equal(at(2)) {
		t.Fatalf("unexpected days %+v", g)
	}
	if g[Key{"1", at(24)}].Coverage() != 2*time.Hour {
		t.Fatal("midnight split")
	}
}

func TestUpstreamPlaceholdersCannotHideUsableFeed(t *testing.T) {
	day := Midnight(time.Now())
	until := day.AddDate(0, 0, 1)
	rank := func(_, s string) int {
		if s == "a" {
			return 0
		}
		return 1
	}
	for _, title := range []string{" 暂无导播信息 ", "暂无节目单", "暂无节目信息", "精彩节目", "精彩呈现",
		"精彩节目-暂未提供节目预告", "頻道尚未提供當日節目表", "本台全日24小時為你送上精彩節目"} {
		g := make(Guide)
		g.Add("a", map[string][]Programme{"tv": {{Start: day, Stop: until, Title: title}}}, day, until, rank)
		if len(g) != 0 {
			t.Fatalf("placeholder %q counted as a broadcast", title)
		}
		g.Add("b", map[string][]Programme{"tv": {{Start: day, Stop: day.Add(time.Hour), Title: "节目预告"}}}, day, until, rank)
		if g[Key{"tv", day}].Source != "b" {
			t.Fatal("missing real alternative")
		}
	}
}

func TestSelectionIndependentOfFetchOrder(t *testing.T) {
	day := Midnight(time.Now())
	rank := func(_, s string) int {
		if s == "primary" {
			return 0
		}
		return 1
	}
	for _, order := range [][]string{{"primary", "backup"}, {"backup", "primary"}} {
		for _, hours := range []int{1, 23, 24} {
			g := make(Guide)
			for _, s := range order {
				duration := 24 * time.Hour
				if s == "primary" {
					duration = time.Duration(hours) * time.Hour
				}
				g.Add(s, map[string][]Programme{"1": {{Start: day, Stop: day.Add(duration), Title: s}}}, day, day.AddDate(0, 0, 1), rank)
			}
			d := g[Key{"1", day}]
			if len(d.Programmes) != 1 || (d.Source == "primary") != (hours >= 23) {
				t.Fatalf("order=%v, hours=%d, result=%+v", order, hours, d)
			}
		}
	}
}
