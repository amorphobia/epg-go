// Package dashboard renders the eight-day programme coverage report.
package dashboard

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"strings"
	"time"
)

// Page uses eight consecutive local calendar dates, from six days ago to tomorrow.
type Page struct {
	Updated string
	Days    []string
	Rows    []Row
}

type Row struct {
	ID, Name string
	Cells    []Cell
}

// Cell excludes placeholder programmes from both Minutes and Count.
type Cell struct {
	Minutes, Count int
	Source         string
}

func (c Cell) Status() string {
	switch {
	case c.Minutes == 0 && c.Count == 0:
		return "empty"
	case c.Minutes == 1440:
		return "full"
	default:
		return "partial"
	}
}

func (c Cell) Percent() string {
	// A programme spanning midnight can leave less than a minute on this date.
	if c.Minutes == 0 && c.Count > 0 {
		return "<0.1%"
	}
	// Even a single missing minute must remain distinguishable from a full day.
	p := fmt.Sprintf("%.1f", float64(c.Minutes)*100/1440)
	return strings.TrimSuffix(p, ".0") + "%"
}

func dateLabel(day string) (time.Time, error) {
	return time.Parse(time.DateOnly, day)
}

func weekday(d time.Time) string {
	return [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[d.Weekday()]
}

//go:embed index.html
var html string

var report = template.Must(template.New("coverage").Funcs(template.FuncMap{
	"date":    dateLabel,
	"weekday": weekday,
}).Parse(html))

func Render(w io.Writer, data Page) error {
	return report.Execute(w, data)
}
