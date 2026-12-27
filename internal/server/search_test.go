package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"epg-go/internal/config"
	"epg-go/internal/model"
	"epg-go/internal/store"
)

func searchFixture(t *testing.T) (http.Handler, *time.Time) {
	t.Helper()
	// It is January 1 in Beijing. One programme ends exactly as another starts.
	now := time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC)
	today := model.Midnight(now)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{Channels: []config.Channel{{ID: "tv", Name: "体育"}}}
	shows := []model.Programme{{Title: "NBA 篮球集锦", Start: today, Stop: now}}
	for day := -7; day <= 2; day++ {
		start := now.AddDate(0, 0, day)
		shows = append(shows, model.Programme{Title: "NBA 篮球", Start: start, Stop: start.Add(time.Hour)})
	}
	g := make(model.Guide)
	g.Add("source", map[string][]model.Programme{"tv": shows, "unlisted": shows},
		today.AddDate(0, 0, -7), today.AddDate(0, 0, 3), cfg.Priority)
	if err := db.Save(t.Context(), now, g, cfg.Priority); err != nil {
		t.Fatal(err)
	}
	return (&handler{cfg.Channels, db, func() time.Time { return now }}).routes(), &now
}

func getSearch(t *testing.T, h http.Handler, params string) searchPage {
	t.Helper()
	w := request(h, "/api/search?"+params)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%s: got %d %s", params, w.Code, w.Body)
	}
	var page searchPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.Items == nil {
		t.Fatalf("%s: bad JSON response %s: %v", params, w.Body, err)
	}
	return page
}

func TestSearchEightDays(t *testing.T) {
	h, now := searchFixture(t)
	page := getSearch(t, h, "q=篮球+nBa")
	if !page.AsOf.Equal(*now) || page.AsOf.Format(time.RFC3339) != "2027-01-01T01:00:00+08:00" ||
		len(page.Items) != 9 || page.NextCursor != nil {
		t.Fatalf("unexpected search window: %+v", page)
	}
	for i, delta := range []int{0, 1, 0, -1, -2, -3, -4, -5, -6} {
		item := page.Items[i]
		want := "past"
		if i == 0 {
			want = "live"
		} else if i == 1 {
			want = "upcoming"
		}
		if !model.Midnight(item.Start).Equal(model.Midnight(*now).AddDate(0, 0, delta)) ||
			item.Status != want || len(item.Channels) != 1 || item.Channels[0].ID != "tv" || item.Source != "source" {
			t.Fatalf("unexpected result %d: %+v", i, item)
		}
	}
	if !page.Items[2].Stop.Equal(*now) || !page.Items[0].Start.Equal(*now) {
		t.Fatal("wrong status at adjacent programme boundary")
	}
	for query, count := range map[string]int{
		"q=nba&status=live": 1, "q=nba&status=upcoming": 1, "q=nba&status=past": 7,
		"q=nba&from=20261225&to=20270103": 11, "q=nba&from=20261225": 1, "q=nba&to=20270103": 1,
		"q=nba+篮球&exact=1": 8, "q=nba&exact=1": 0, "q=nba+足球": 0, "q=精彩节目": 0,
	} {
		if got := getSearch(t, h, query); len(got.Items) != count {
			t.Errorf("%s: got %d matches, want %d", query, len(got.Items), count)
		}
	}
}

func TestSearchSimulcast(t *testing.T) {
	h := fixture(t,
		config.Channel{ID: "alias", Name: "科教超高清", Group: "上海IPTV", Schedule: "tv+"},
		config.Channel{ID: "alias2", Name: "科教8K", Group: "上海IPTV", Schedule: "tv+"},
	)
	for filter, want := range map[string][]string{
		"": {"tv+", "alias", "alias2"}, "&group=上海IPTV": {"alias", "alias2"},
		"&ch=alias": {"alias"}, "&ch=tv%2B": {"tv+"},
	} {
		page := getSearch(t, h, "q=节目"+filter)
		if len(page.Items) != 1 || len(page.Items[0].Channels) != len(want) || page.Items[0].Title != "节目 <&>" {
			t.Fatalf("simulcasts or placeholders duplicated: %+v", page)
		}
		for i, ch := range page.Items[0].Channels {
			if ch.ID != want[i] || ch.Name == "" || (ch.ID != "tv+" && ch.Group != "上海IPTV") {
				t.Errorf("filter %q: unexpected channel %+v", filter, ch)
			}
		}
	}
}

func TestSearchPagination(t *testing.T) {
	h, now := searchFixture(t)
	all := getSearch(t, h, "q=nba")
	page := getSearch(t, h, "q=nba&limit=3")
	if len(page.Items) != 3 || page.NextCursor == nil {
		t.Fatalf("missing first page: %+v", page)
	}
	token := url.QueryEscape(*page.NextCursor)
	for _, q := range []string{"q=other&limit=3", "q=nba&limit=3&status=live", "q=nba&limit=3&ch=tv"} {
		if w := request(h, "/api/search?"+q+"&cursor="+token); w.Code != http.StatusBadRequest {
			t.Errorf("accepted changed query %q", q)
		}
	}
	*now = now.Add(24 * time.Hour)
	for offset := 0; offset < len(all.Items); offset += 3 {
		if offset != 0 {
			page = getSearch(t, h, "limit=3&q=nba&cursor="+url.QueryEscape(*page.NextCursor))
		}
		if !page.AsOf.Equal(all.AsOf) || len(page.Items) != 3 || (page.NextCursor == nil) != (offset == 6) {
			t.Fatalf("pagination changed after midnight: %+v", page)
		}
		for i, item := range page.Items {
			if expected := all.Items[offset+i]; !item.Start.Equal(expected.Start) || item.Status != expected.Status {
				t.Errorf("offset %d: got %+v, want %+v", offset+i, item, expected)
			}
		}
	}
}

func TestSearchValidation(t *testing.T) {
	h := fixture(t)
	for _, q := range []string{
		"", "q=", "q=+", "q=a&q=b", "q=%FF", "q=%00", "q=" + strings.Repeat("字", 65),
		"q=" + strings.Repeat("字", 513) + "&exact=1", "q=a&exact=2",
		"q=a&from=", "q=a&to=2027-01-01", "q=a&from=20270101&to=20261231",
		"q=a&from=20261201", "q=a&to=20270109", "q=a&ch=", "q=a&group=x&group=x",
		"q=a&status=", "q=a&status=unknown", "q=a&limit=0", "q=a&limit=101", "q=a&limit=3.5",
		"q=a&cursor=", "q=a&cursor=1.1.bogus",
	} {
		if w := request(h, "/api/search?"+q); w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for %q, got %d", q, w.Code)
		}
	}
	for _, q := range []string{"group=未知", "ch=unknown"} {
		if w := request(h, "/api/search?q=a&"+q); w.Code != http.StatusNotFound {
			t.Errorf("expected 404 for %q, got %d", q, w.Code)
		}
	}
	getSearch(t, h, "q="+strings.Repeat("字", 64)+"&from=20261202&to=20270108&limit=100")
	getSearch(t, h, "q="+strings.Repeat("字", 512)+"&exact=1")
}
