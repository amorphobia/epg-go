package collect

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"epg-go/internal/config"
	"epg-go/internal/model"
	"epg-go/internal/store"
)

func TestRefreshTimeIsSeparateFromProgrammeChanges(t *testing.T) {
	ctx := t.Context()
	today := model.Midnight(time.Now())
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `<tv><programme channel="ch" start="%s000000" stop="%s010000"><title>节目</title></programme></tv>`,
			today.Format("20060102"), today.Format("20060102"))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(&config.Config{
		Sources:  map[string]config.Source{"xml": {Type: "xmltv", URL: srv.URL}},
		Channels: []config.Channel{{ID: "tv", Feeds: []config.Feed{{Source: "xml", ID: "ch"}}}},
	}, db)
	for i := range 3 {
		fail.Store(i == 2)
		now := today.Add(time.Duration(i) * interval)
		if err := c.Refresh(ctx, now); (err != nil) != fail.Load() {
			t.Fatalf("refresh %d: %v", i, err)
		}
		stats, err := store.Inspect(ctx, path)
		if err != nil || !stats.LastSuccess.Equal(today.Add(time.Duration(min(i, 1))*interval)) {
			t.Fatalf("refresh %d: last success %v, %v", i, stats.LastSuccess, err)
		}
		_, changed, err := db.Coverage(ctx, today, today.AddDate(0, 0, 1))
		if err != nil || !changed.Equal(today) {
			t.Fatalf("refresh %d: content changed at %v, %v", i, changed, err)
		}
	}
}

func TestRefresh(t *testing.T) {
	ctx := t.Context()
	day := model.Midnight(time.Now())
	var mode, requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode.Load() == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/xml" {
			z := gzip.NewWriter(w)
			defer z.Close()
			fmt.Fprintf(z, `<tv><channel id="ch"><display-name>综合</display-name></channel>
			    <programme channel="ch" start="%s" stop="%s"><title>备份</title></programme></tv>`,
				day.Format("20060102150405"), day.AddDate(0, 0, 1).Format("20060102150405"))
			return
		}
		requests.Add(1)
		date, err := time.ParseInLocation("20060102", r.URL.Query().Get("d"), model.Zone)
		if err != nil {
			t.Error(err)
			return
		}
		if date.After(day) && date.Before(day.AddDate(0, 0, 6)) {
			io.WriteString(w, `{"data":{}}`)
			return
		}
		fmt.Fprintf(w, `{"data":{"cctv1":{"list":[{"title":"版本%d","startTime":%d,"endTime":%d}]}}}`,
			mode.Load(), date.Unix(), date.AddDate(0, 0, 1).Unix())
	}))
	defer srv.Close()
	cfg := &config.Config{
		Sources:  map[string]config.Source{"a": {Type: "cctv", URL: srv.URL}, "b": {Type: "xmltv", URL: srv.URL + "/xml"}},
		Channels: []config.Channel{{ID: "tv", Name: "综合", Feeds: []config.Feed{{Source: "a", ID: "cctv1"}, {Source: "b", ID: "综合"}}}},
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(cfg, db)
	c.delay = 0
	read := func(offset int) model.Day {
		t.Helper()
		date := day.AddDate(0, 0, offset)
		g, _, err := db.Read(ctx, date, date.AddDate(0, 0, 1))
		if err != nil {
			t.Fatal(err)
		}
		return g[model.Key{Channel: "tv", Date: date}]
	}
	if err := c.Refresh(ctx, day); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 38 || read(-30).Source != "a" || read(7).Source != "a" || read(0).Source != "a" || len(read(0).Programmes) != 1 {
		t.Fatalf("initial backfill or priority failed (%d dates)", requests.Load())
	}
	mode.Store(1)
	requests.Store(0)
	if err := c.Refresh(ctx, day.Add(interval)); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 14 || read(-2).Programmes[0].Title != "版本1" || read(-20).Programmes[0].Title != "版本0" {
		t.Fatal("should refresh recent dates and skip completed archive")
	}
	mode.Store(2)
	if err := c.Refresh(ctx, day.Add(2*interval)); err == nil || read(0).Programmes[0].Title != "版本1" {
		t.Fatal("upstream failure must keep last known data")
	}
}

func TestHistoryUnavailableDoesNotBlockToday(t *testing.T) {
	today := model.Midnight(time.Now())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("d") != today.Format("20060102") {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"data":{"cctv1":{"list":[{"title":"今天","startTime":%d,"endTime":%d}]}}}`, today.Unix(), today.Add(time.Hour).Unix())
	}))
	defer srv.Close()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(&config.Config{}, db)
	c.delay = 0
	raw, err := c.fetchCalendar(t.Context(), srv.URL, map[string]string{"cctv1": "tv"}, today)
	if err != nil || len(raw["tv"]) != 1 {
		t.Fatalf("no current programmes: %v", err)
	}
}

func TestDownloadRejectsIncompleteFeed(t *testing.T) {
	for _, code := range []string{"limit", "truncated", "status"} {
		t.Run(code, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch code {
				case "limit":
					io.WriteString(w, "0123456789")
				case "truncated":
					io.WriteString(w, "\x1f\x8b\x08\x00")
				case "status":
					w.WriteHeader(403)
				}
			}))
			defer srv.Close()
			err := download(t.Context(), srv.Client(), srv.URL, 9, func(r io.Reader) error { return nil })
			if err == nil {
				t.Fatal("accepted invalid feed")
			}
		})
	}
}

func TestStopDuringRefresh(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() }))
	defer srv.Close()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := &config.Config{
		Sources:  map[string]config.Source{"a": {Type: "cctv", URL: srv.URL}},
		Channels: []config.Channel{{ID: "tv", Feeds: []config.Feed{{Source: "a", ID: "cctv1"}}}},
	}
	c := New(cfg, db)
	c.Run(ctx)
}
