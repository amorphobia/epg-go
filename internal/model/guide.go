package model

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

const (
	History   = 30
	Future    = 7
	PastShown = 6
	DaysShown = 8
)

// All requests, persisted dates and exports refer to the same broadcast clock.
var Zone = time.FixedZone("UTC+8", 8*60*60)

func Midnight(t time.Time) time.Time {
	y, m, d := t.In(Zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, Zone)
}

type Key struct {
	Channel string
	Date    time.Time
}

type Day struct {
	Source     string
	Programmes []Programme
}

type Guide map[Key]Day

func (d Day) Coverage() time.Duration {
	var duration time.Duration
	for _, p := range d.Programmes {
		duration += p.Stop.Sub(p.Start)
	}
	return duration
}

type Priority func(channel, source string) int

// Prefer puts nearly complete days in the same tier: a few extra minutes
// should not displace the preferred provider. Ties accept fresh corrections.
func Prefer(coverage time.Duration, rank int, previous time.Duration, previousRank int) bool {
	const full = 23 * time.Hour
	if rank == previousRank {
		return coverage >= previous
	}
	if min(coverage, full) == min(previous, full) {
		return rank < previousRank
	}
	return coverage > previous
}

// Add compares whole days. An empty or malformed input produces no replacement.
func (g Guide) Add(source string, raw map[string][]Programme, from, until time.Time, priority Priority) {
	for id, programmes := range raw {
		days := make(map[time.Time][]Programme)
		for _, p := range programmes {
			p.Title = strings.TrimSpace(p.Title)
			// Some feeds publish their own full-day placeholders. They must
			// not outrank a real schedule or inflate the coverage report.
			switch p.Title {
			case "", "暂无导播信息", "暂无节目单", "暂无节目信息", "精彩节目", "精彩呈现",
				"精彩节目-暂未提供节目预告", "頻道尚未提供當日節目表":
				continue
			}
			if strings.HasSuffix(p.Title, "全日24小時為你送上精彩節目") {
				continue
			}
			if p.Stop.Sub(p.Start) > 24*time.Hour {
				continue
			}
			start, stop := p.Start.In(Zone).Truncate(time.Second), p.Stop.In(Zone).Truncate(time.Second)
			if start.Before(from) {
				start = from
			}
			if stop.After(until) {
				stop = until
			}
			for start.Before(stop) {
				date := Midnight(start)
				p.Start, p.Stop = start, date.AddDate(0, 0, 1)
				if stop.Before(p.Stop) {
					p.Stop = stop
				}
				days[date] = append(days[date], p)
				start = p.Stop
			}
		}
		for date, ps := range days {
			key := Key{id, date}
			next := Day{source, normalize(ps)}
			prev, ok := g[key]
			if !ok || Prefer(next.Coverage(), priority(id, source), prev.Coverage(), priority(id, prev.Source)) {
				g[key] = next
			}
		}
	}
}

// Sort longer entries first at equal starts. Drop duplicates and contained
// intervals, then trim overlaps at the next distinct programme start.
func normalize(ps []Programme) []Programme {
	slices.SortFunc(ps, func(a, b Programme) int {
		return cmp.Or(a.Start.Compare(b.Start), b.Stop.Compare(a.Stop), cmp.Compare(a.Title, b.Title))
	})
	out := ps[:0]
	for _, p := range ps {
		if len(out) > 0 {
			prev := &out[len(out)-1]
			if !p.Stop.After(prev.Stop) {
				continue
			}
			if p.Start.Before(prev.Stop) {
				prev.Stop = p.Start
			}
		}
		out = append(out, p)
	}
	return out
}
