// Package server exposes read-only views of the saved guide.
package server

import (
	"compress/gzip"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"epg-go/internal/config"
	"epg-go/internal/dashboard"
	"epg-go/internal/model"
	"epg-go/internal/store"
)

type handler struct {
	channels []config.Channel
	db       *store.Store
	now      func() time.Time
}

func New(cfg *config.Config, db *store.Store) http.Handler {
	return (&handler{cfg.Channels, db, time.Now}).routes()
}

func (h *handler) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.coverage)
	mux.HandleFunc("GET /assets/{file}", dashboard.ServeAsset)
	mux.HandleFunc("GET /epg.json", h.export)
	mux.HandleFunc("GET /epg.xml", h.export)
	mux.HandleFunc("GET /epg.xml.gz", h.export)
	mux.HandleFunc("GET /epg/{file}", h.export)
	mux.HandleFunc("GET /api/epg", h.export)
	mux.HandleFunc("GET /api/search", h.search)
	return mux
}

func (h *handler) selectChannels(w http.ResponseWriter, query url.Values, id string) []config.Channel {
	if len(query["group"]) > 1 {
		http.Error(w, "请只指定一个频道分组 group", http.StatusBadRequest)
		return nil
	}
	group := query.Get("group")
	if group == "" && id == "" {
		return h.channels
	}
	var selected []config.Channel
	for _, ch := range h.channels {
		if (group == "" || group == ch.Group) && (id == "" || id == ch.ID) {
			selected = append(selected, ch)
		}
	}
	if len(selected) == 0 {
		message := "未知频道分组"
		if id != "" {
			message = "未知频道 ID"
		}
		http.Error(w, message, http.StatusNotFound)
	}
	return selected
}

// Filter public channels before resolving their shared schedules. A simulcast
// can refer to a channel outside the requested group.
func scheduleIDs(channels []config.Channel) []string {
	seen := make(map[string]bool)
	var ids []string
	for _, ch := range channels {
		id := ch.ScheduleID()
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return ids
}

func (h *handler) coverage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	channels := h.selectChannels(w, query, "")
	if len(channels) == 0 {
		return
	}
	from := model.Midnight(h.now()).AddDate(0, 0, -model.PastShown)
	g, last, err := h.db.Coverage(r.Context(), from, from.AddDate(0, 0, model.DaysShown), scheduleIDs(channels)...)
	if err != nil {
		readError(w, err)
		return
	}
	page := dashboard.Page{SelectedGroup: query.Get("group")}
	seen := make(map[string]bool)
	for _, ch := range h.channels {
		if ch.Group != "" && !seen[ch.Group] {
			page.Groups = append(page.Groups, ch.Group)
			seen[ch.Group] = true
		}
	}
	if !last.IsZero() {
		page.Updated = last.Format("2006-01-02 15:04:05 MST")
	}
	for i := range model.DaysShown {
		page.Days = append(page.Days, from.AddDate(0, 0, i).Format(time.DateOnly))
	}
	for _, ch := range channels {
		row := dashboard.Row{ID: ch.ID, Name: ch.Name}
		for i := range model.DaysShown {
			d := g[model.Key{Channel: ch.ScheduleID(), Date: from.AddDate(0, 0, i)}]
			row.Cells = append(row.Cells, dashboard.Cell{Source: d.Source, Minutes: d.Minutes, Count: d.Count})
		}
		page.Rows = append(page.Rows, row)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := dashboard.Render(w, page); err != nil {
		log.Printf("覆盖率页面输出失败：%v", err)
	}
}

func readError(w http.ResponseWriter, err error) {
	log.Printf("SQLite 读取失败：%v", err)
	http.Error(w, "节目单读取失败", http.StatusInternalServerError)
}

func (h *handler) export(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	id, date := query.Get("channel"), query.Get("date")
	layout := time.DateOnly
	switch {
	case r.URL.Path == "/api/epg":
		id = query.Get("ch")
		if len(query["ch"]) != 1 || strings.TrimSpace(id) == "" || len(query["date"]) != 1 {
			http.Error(w, "请指定一个频道 ch 和一个日期 date（YYYYMMDD）", http.StatusBadRequest)
			return
		}
		layout = "20060102"
	case r.PathValue("file") != "":
		var ok bool
		date, ok = strings.CutSuffix(r.PathValue("file"), ".xml")
		if !ok {
			http.NotFound(w, r)
			return
		}
		layout = "20060102"
	}

	today := model.Midnight(h.now())
	from, n := today.AddDate(0, 0, -model.PastShown), model.DaysShown
	if date != "" || layout != time.DateOnly {
		d, err := time.ParseInLocation(layout, date, model.Zone)
		if err != nil || d.Before(today.AddDate(0, 0, -model.History)) || d.After(today.AddDate(0, 0, model.Future)) {
			http.Error(w, "日期无效，范围为过去 30 天到未来 7 天", http.StatusBadRequest)
			return
		}
		from, n = d, 1
	}
	channels := h.selectChannels(w, query, id)
	if len(channels) == 0 {
		return
	}
	g, _, err := h.db.Read(r.Context(), from, from.AddDate(0, 0, n), scheduleIDs(channels)...)
	if err != nil {
		readError(w, err)
		return
	}
	doc := makeGuide(g, channels, from, n)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch r.URL.Path {
	case "/epg.json", "/api/epg":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		err = json.NewEncoder(w).Encode(doc)
	case "/epg.xml.gz":
		w.Header().Set("Content-Type", "application/gzip")
		z := gzip.NewWriter(w)
		err = writeXML(z, doc)
		if closeErr := z.Close(); err == nil {
			err = closeErr
		}
	default:
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		err = writeXML(w, doc)
	}
	if err != nil {
		log.Printf("节目单输出失败：%v", err)
	}
}
