package collect

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"epg-go/internal/model"
)

func TestFetchCCTV(t *testing.T) {
	// Local midnight is Unix 1797609600, the following one is 1797696000.
	day := time.Date(2026, 12, 19, 0, 0, 0, 0, model.Zone)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || q.Get("d") != "20261219" || q.Get("serviceId") != "tvcctv" ||
			q.Get("c") != "cctv1,cctv2,cctv3" || q.Get("lang") != "zh" {
			t.Errorf("unexpected request: %v %v", r.Method, r.URL)
		}
		io.WriteString(w, `{"data":{
			"cctv1":{"list":[
				{"title":"昨日","startTime":1797608700,"endTime":1797609600},
				{"title":" 连播 ","startTime":1797608700,"endTime":1797610500},
				{"title":"无效","startTime":1797610500,"endTime":"not a number"},
				{"title":"逆序","startTime":1797610800,"endTime":1797610500},
				{"title":"  ","startTime":1797610500,"endTime":1797610800},
				{"title":"明日","startTime":1797696000,"endTime":1797697800}
			]},
			"cctv2":{"list":[{"title":"晚间","startTime":1797694200,"endTime":1797697800}]},
			"cctv3":{"list":"unavailable"},
			"cctv4":{"list":[{"title":"未选择","startTime":1797610500,"endTime":1797610800}]}
		}}`)
	}))
	defer srv.Close()
	ids := map[string]string{"cctv2": "finance", "cctv1": "main", "cctv3": "variety"}
	got, err := fetchCCTV(t.Context(), srv.Client(), srv.URL+"?lang=zh", ids, day)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || len(got["main"]) != 1 || len(got["finance"]) != 1 {
		t.Fatalf("unexpected channels: %+v", got)
	}
	morning, night := got["main"][0], got["finance"][0]
	if morning.Title != "连播" || morning.Start != day.Add(-15*time.Minute) || morning.Stop != day.Add(15*time.Minute) {
		t.Errorf("wrong first programme: %+v", morning)
	}
	if night.Title != "晚间" || night.Start != day.Add(23*time.Hour+30*time.Minute) || night.Stop != day.Add(24*time.Hour+30*time.Minute) {
		t.Errorf("wrong last programme: %+v", night)
	}
}

func TestFetchCCTVErrors(t *testing.T) {
	day := time.Date(2026, 12, 19, 0, 0, 0, 0, model.Zone)
	for _, tc := range []struct{ name, body, want string }{
		{"provider error", `{"errcode":"1001","msg":"params error"}`, "1001"},
		{"empty", `{"data":{"cctv1":{"list":[]}}}`, "2026-12-19"},
		{"wrong day", `{"data":{"cctv1":{"list":[{"title":"旧节目","startTime":1,"endTime":10}]}}}`, "2026-12-19"},
		{"truncated", `{"data":{"cctv1":{"list":[{"title":"节目","startTime":1797610500,"endTime":1797610800}]}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			got, err := fetchCCTV(t.Context(), srv.Client(), srv.URL, map[string]string{"cctv1": "main"}, day)
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %+v, err %v, want error containing %q", got, err, tc.want)
			}
		})
	}
}
