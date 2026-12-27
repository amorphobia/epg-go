package dashboard

import (
	"strings"
	"testing"
)

func TestCoverage(t *testing.T) {
	for _, tt := range []struct {
		minutes         int
		percent, status string
	}{
		{0, "0%", "empty"},
		{1, "0.1%", "partial"},
		{720, "50%", "partial"},
		{1439, "99.9%", "partial"},
		{1440, "100%", "full"},
	} {
		cell := Cell{Minutes: tt.minutes}
		if cell.Percent() != tt.percent || cell.Status() != tt.status {
			t.Errorf("%d minutes: got %s %s, want %s %s",
				tt.minutes, cell.Percent(), cell.Status(), tt.percent, tt.status)
		}
	}
}

func TestSubMinuteProgramme(t *testing.T) {
	cell := Cell{Minutes: 0, Count: 1}
	if cell.Status() != "partial" || cell.Percent() != "<0.1%" {
		t.Error("short real programme displayed as placeholder")
	}
}

func TestRender(t *testing.T) {
	page := Page{
		Updated: "2026-01-01 12:35",
		Days: []string{
			"2025-12-26", "2025-12-27", "2025-12-28", "2025-12-29",
			"2025-12-30", "2025-12-31", "2026-01-01", "2026-01-02",
		},
		Rows: []Row{{
			ID:   "test-1",
			Name: "<script>alert(1)</script>",
			Cells: []Cell{
				{}, {}, {}, {}, {}, {},
				{Minutes: 1440, Count: 19, Source: "A&B"},
				{Minutes: 720, Count: 8, Source: `"><img src=x>`},
			},
		}},
	}
	var out strings.Builder
	if err := Render(&out, page); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	for _, want := range []string{
		`href="/epg.xml"`, `href="/epg.json"`, page.Updated, "test-1", "&lt;script&gt;",
		`href="/epg.xml.gz"`, `data-channel="test-1"`, `value="2026-01-01" selected`,
		`aria-controls="timeline"`, `id="timeline"`, `src="/assets/dashboard.mjs"`,
		`aria-controls="search"`, `id="search"`, `id="same-title"`, `id="back-search"`,
		`data-status="all" aria-pressed="true"`, `data-status="past"`, `href="/assets/search.css"`,
		`datetime="2025-12-26">12/26`, "周五", "今天", "明天",
		`datetime="2026-01-02">01/02`, "A&amp;B", "19 个节目", "覆盖 720 分钟",
		"100%", "50%", "无真实节目",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "<img") {
		t.Error("unsafe channel or source markup in rendered page")
	}
	if strings.Count(body, "<time ") != 8 || strings.Count(body, ">0%</button>") != 6 {
		t.Error("expected eight dates, including six placeholder days")
	}
}

func TestInitialState(t *testing.T) {
	var out strings.Builder
	if err := Render(&out, Page{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "等待首次采集") || !strings.Contains(out.String(), "暂无频道") {
		t.Fatal("missing initial state")
	}
}
