package server

import (
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"epg-go/internal/config"
	"epg-go/internal/model"
	"epg-go/internal/store"
)

func fixture(t *testing.T) http.Handler {
	t.Helper()
	now := time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC)
	today := model.Midnight(now)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{Channels: []config.Channel{{ID: "tv+", Name: "科教 & 体育"}, {ID: "none", Name: "空白台"}}}
	g := make(model.Guide)
	g.Add("本地<1>", map[string][]model.Programme{"tv+": {{
		Title: "节目 <&>", Description: "描述 & 说明", Start: today, Stop: today.Add(12 * time.Hour),
	}}}, today, today.AddDate(0, 0, 1), cfg.Priority)
	if err := db.Save(t.Context(), now, g, cfg.Priority); err != nil {
		t.Fatal(err)
	}
	return (&handler{cfg.Channels, db, func() time.Time { return now }}).routes()
}

func request(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestEightDays(t *testing.T) {
	h := fixture(t)
	w := request(h, "/epg.json")
	var doc guide
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Channels) != 2 || len(doc.Channels[0].Days) != 8 || doc.Channels[0].Days[0].Date != "2026-12-26" ||
		doc.Channels[1].Days[7].Date != "2027-01-02" {
		t.Fatal("incorrect eight-day window")
	}
	real := doc.Channels[0].Days[6]
	if real.Placeholder || len(real.Programmes) != 1 || real.Source != "本地<1>" || real.Programmes[0].Title != "节目 <&>" {
		t.Fatalf("partial day should contain only real programmes: %+v", real)
	}
	for _, d := range doc.Channels[1].Days {
		if !d.Placeholder || len(d.Programmes) != 24 || d.Source != "" {
			t.Fatal("expected 24 hourly placeholders")
		}
		for hour, p := range d.Programmes {
			if p.Title != "精彩节目" || p.Start.Hour() != hour || p.Start.Minute() != 0 || p.Stop.Sub(p.Start) != time.Hour {
				t.Fatalf("bad placeholder %+v", p)
			}
		}
	}
	page := request(h, "/").Body.String()
	if strings.Count(page, `class="empty"`)-1 != 15 || !strings.Contains(page, ">50%</button>") || !strings.Contains(page, "本地&lt;1&gt;") {
		t.Fatal("dashboard did not preserve the real 50% and 0% coverage after export")
	}
}

func TestXMLTV(t *testing.T) {
	h := fixture(t)
	for _, path := range []string{"/epg.xml", "/epg.xml.gz"} {
		w := request(h, path+"?channel=tv%2B&date=2027-01-01")
		var body io.Reader = w.Body
		if strings.HasSuffix(path, ".gz") {
			z, err := gzip.NewReader(body)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			body = z
		}
		var v struct {
			XMLName    xml.Name       `xml:"tv"`
			Channels   []channel      `xml:"channel"`
			Programmes []xmlProgramme `xml:"programme"`
		}
		if err := xml.NewDecoder(body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		if len(v.Channels) != 1 || v.Channels[0].Name != "科教 & 体育" || len(v.Programmes) != 1 {
			t.Fatal("channel filter or escaped name")
		}
		p := v.Programmes[0]
		if p.Start != "20270101000000 +0800" || p.Stop != "20270101120000 +0800" || p.Channel != "tv+" || p.Title != "节目 <&>" || p.Description != "描述 & 说明" {
			t.Fatalf("bad XMLTV: %+v", p)
		}
	}
}

func TestDateRangeAndErrors(t *testing.T) {
	h := fixture(t)
	for path, status := range map[string]int{
		"/unknown": 404, "/epg.xml?channel=unknown": 404, "/epg.json?date=bad": 400,
		"/epg.json?date=2026-12-01": 400, "/epg.json?date=2026-12-02": 200,
		"/epg.xml?date=2027-01-08": 200, "/epg.xml?date=2027-01-09": 400,
	} {
		if w := request(h, path); w.Code != status {
			t.Errorf("%s: got %d want %d", path, w.Code, status)
		}
	}
}
