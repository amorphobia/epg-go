package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"epg-go/internal/config"
	"epg-go/internal/model"
	"epg-go/internal/store"
)

func fixture(t *testing.T, extra ...config.Channel) http.Handler {
	t.Helper()
	now := time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC)
	today := model.Midnight(now)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{Channels: []config.Channel{{ID: "tv+", Name: "科教 & 体育"}, {ID: "none", Name: "空白台"}}}
	cfg.Channels = append(cfg.Channels, extra...)
	g := make(model.Guide)
	g.Add("本地<1>", map[string][]model.Programme{"tv+": {{
		Title: "节目 <&>", Description: "描述 & 说明", Start: today, Stop: today.Add(12 * time.Hour),
	}}}, today, today.AddDate(0, 0, 1), cfg.Priority)
	if err := db.Save(t.Context(), now, g, cfg.Priority); err != nil {
		t.Fatal(err)
	}
	return (&handler{cfg.Channels, db, func() time.Time { return now }}).routes()
}

func TestSimulcastAndGroup(t *testing.T) {
	h := fixture(t,
		config.Channel{ID: "tv4k", Name: "科教超高清", Group: "上海IPTV", Schedule: "tv+"},
		config.Channel{ID: "other", Name: "其他频道", Group: "上海"},
		config.Channel{ID: "tv8k", Name: "科教8K", Group: "上海IPTV", Schedule: "tv+"},
	)
	xmlExport := request(h, "/epg/20270101.xml?group=上海IPTV")
	var tv struct {
		Channels   []channel      `xml:"channel"`
		Programmes []xmlProgramme `xml:"programme"`
	}
	if err := xml.Unmarshal(xmlExport.Body.Bytes(), &tv); err != nil {
		t.Fatal(err)
	}
	if len(tv.Channels) != 2 || len(tv.Programmes) != 2 || tv.Channels[0].Name != "科教超高清" {
		t.Fatalf("unexpected group XMLTV: %+v", tv)
	}
	for i, id := range []string{"tv4k", "tv8k"} {
		if tv.Channels[i].ID != id || tv.Programmes[i].Channel != id || tv.Programmes[i].Title != "节目 <&>" {
			t.Fatalf("wrong simulcast in XMLTV: %+v", tv)
		}
	}
	compressed := request(h, "/epg.xml.gz?date=2027-01-01&group=上海IPTV")
	z, err := gzip.NewReader(compressed.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if got, err := io.ReadAll(z); err != nil || !bytes.Equal(got, xmlExport.Body.Bytes()) {
		t.Fatalf("group gzip does not match daily XMLTV: %v", err)
	}
	for _, path := range []string{
		"/epg.json?date=2027-01-01&group=上海IPTV&channel=tv4k",
		"/api/epg?ch=tv4k&date=20270101",
		"/api/epg?ch=tv4k&date=20270101&group=上海IPTV",
	} {
		var doc guide
		if err := json.Unmarshal(request(h, path).Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Channels) != 1 || doc.Channels[0].ID != "tv4k" || doc.Channels[0].Name != "科教超高清" || len(doc.Channels[0].Days) != 1 {
			t.Fatalf("%s lost alias identity: %+v", path, doc)
		}
		d := doc.Channels[0].Days[0]
		if d.Placeholder || d.Source != "本地<1>" || len(d.Programmes) != 1 || d.Programmes[0].Title != "节目 <&>" {
			t.Fatalf("%s lost original schedule: %+v", path, d)
		}
	}
	page := request(h, "/?group=上海IPTV").Body.String()
	if strings.Count(page, ">50%</button>") != 2 || !strings.Contains(page, "科教超高清") ||
		strings.Contains(page, "空白台") || strings.Contains(page, "其他频道") || strings.Contains(page, "科教 &amp; 体育") {
		t.Fatal("group dashboard does not show just the two simulcasts with 50% coverage")
	}
	first := strings.Index(page, `<option value="上海IPTV" selected`)
	if first < 0 || first >= strings.Index(page, `<option value="上海"`) || strings.Count(page, `<option value="上海IPTV"`) != 1 {
		t.Fatal("dashboard should list each group once in configuration order and select the requested group")
	}
	for _, path := range []string{"/epg.xml", "/epg.xml.gz", "/epg.json"} {
		_, rest, _ := strings.Cut(page, `href="`+path+"?group=")
		encoded, _, _ := strings.Cut(rest, `"`)
		if group, err := url.QueryUnescape(encoded); err != nil || group != "上海IPTV" {
			t.Errorf("group selection missing from %s download", path)
		}
	}
	if all := request(h, "/").Body.String(); strings.Count(all, ">50%</button>") != 3 || !strings.Contains(all, "空白台") {
		t.Fatal("unfiltered dashboard must retain original, simulcasts and ungrouped channels")
	}
	for path, status := range map[string]int{
		"/?group=未知": 404, "/epg.xml?group=上海IP": 404, "/epg.json?group=上海&channel=tv4k": 404,
		"/api/epg?group=上海IPTV&ch=tv%2B&date=20270101": 404,
		"/?group=上海&group=上海IPTV":                      400, "/epg.xml.gz?group=上海&group=上海IPTV": 400,
	} {
		if w := request(h, path); w.Code != status {
			t.Errorf("%s: got %d want %d", path, w.Code, status)
		}
	}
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

func TestDashboardAssets(t *testing.T) {
	h := fixture(t)
	for _, name := range []string{"dashboard.css", "timeline.css", "search.css", "dashboard.mjs", "timeline.mjs", "schedule.mjs", "search.mjs"} {
		w := request(h, "/assets/"+name)
		mime := "text/javascript"
		if strings.HasSuffix(name, ".css") {
			mime = "text/css"
		}
		if w.Code != http.StatusOK || w.Body.Len() == 0 || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) {
			t.Errorf("asset %s: %d %v", name, w.Code, w.Header())
		}
	}
	for _, name := range []string{"missing.css", "timeline.html", "schedule.test.mjs", "epg.db"} {
		if w := request(h, "/assets/"+name); w.Code != http.StatusNotFound {
			t.Errorf("unexpected asset %s: %d", name, w.Code)
		}
	}
}

func TestCompressedXMLTVMatchesPlainExport(t *testing.T) {
	h := fixture(t)
	w := request(h, "/epg.xml.gz")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/gzip" || w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("expected gzip file, got %d %v", w.Code, w.Header())
	}
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	plain, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain, request(h, "/epg.xml").Body.Bytes()) {
		t.Fatal("gzip does not contain the complete eight-day XMLTV")
	}
}

func TestSingleDayXMLTV(t *testing.T) {
	h := fixture(t)
	w := request(h, "/epg/20270101.xml")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/xml") {
		t.Fatalf("got %d %v", w.Code, w.Header())
	}
	if !bytes.Equal(w.Body.Bytes(), request(h, "/epg.xml?date=2027-01-01").Body.Bytes()) {
		t.Fatal("daily path and date query disagree")
	}
	var tv struct {
		Channels   []channel      `xml:"channel"`
		Programmes []xmlProgramme `xml:"programme"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &tv); err != nil {
		t.Fatal(err)
	}
	if len(tv.Channels) != 2 || len(tv.Programmes) != 25 ||
		tv.Programmes[0].Title != "节目 <&>" || tv.Programmes[24].Stop != "20270102000000 +0800" {
		t.Fatal("expected the real programme and 24 hourly placeholders up to Beijing midnight")
	}
}

func TestChannelDateAPI(t *testing.T) {
	h := fixture(t)
	for _, tc := range []struct {
		parameter, id string
		count         int
		placeholder   bool
	}{
		{"tv%2B", "tv+", 1, false},
		{"none", "none", 24, true},
	} {
		w := request(h, "/api/epg?ch="+tc.parameter+"&date=20270101")
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("got %d %v", w.Code, w.Header())
		}
		legacy := request(h, "/epg.json?channel="+tc.parameter+"&date=2027-01-01")
		if !bytes.Equal(w.Body.Bytes(), legacy.Body.Bytes()) {
			t.Fatal("channel API and filtered JSON export disagree")
		}
		var doc guide
		if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Channels) != 1 || doc.Channels[0].ID != tc.id || len(doc.Channels[0].Days) != 1 {
			t.Fatalf("expected just %s for one day", tc.id)
		}
		d := doc.Channels[0].Days[0]
		if d.Date != "2027-01-01" || d.Placeholder != tc.placeholder || len(d.Programmes) != tc.count {
			t.Fatalf("unexpected day for %s: %+v", tc.id, d)
		}
	}
}

func TestDailyExportValidation(t *testing.T) {
	h := fixture(t)
	// The fixture clock is still December 31 in UTC but already January 1 in Beijing.
	for date, status := range map[string]int{
		"20261202": 200, "20270108": 200, "20261201": 400, "20270109": 400,
		"": 400, "2027011": 400, "2027-01-01": 400, "20261232": 400, "20270101x": 400,
	} {
		for _, path := range []string{"/epg/" + date + ".xml", "/api/epg?ch=none&date=" + date} {
			if w := request(h, path); w.Code != status {
				t.Errorf("%s: got %d want %d", path, w.Code, status)
			}
		}
	}
	for path, status := range map[string]int{
		"/epg/20270101": 404, "/epg/20270101.json": 404, "/epg/20270101.xml.gz": 404,
		"/api/epg": 400, "/api/epg?ch=none": 400, "/api/epg?date=20270101": 400,
		"/api/epg?ch=&date=20270101": 400, "/api/epg?ch=unknown&date=20270101": 404,
		"/api/epg?ch=none&ch=tv%2B&date=20270101": 400, "/api/epg?ch=none&date=20270101&date=20270102": 400,
	} {
		if w := request(h, path); w.Code != status {
			t.Errorf("%s: got %d want %d", path, w.Code, status)
		}
	}
}
