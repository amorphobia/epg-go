// Package server exposes read-only views of the saved guide.
package server

import (
	"compress/gzip"
	"encoding/json"
	"log"
	"net/http"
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
	mux.HandleFunc("GET /epg.json", h.export)
	mux.HandleFunc("GET /epg.xml", h.export)
	mux.HandleFunc("GET /epg.xml.gz", h.export)
	return mux
}

func (h *handler) coverage(w http.ResponseWriter, r *http.Request) {
	from := model.Midnight(h.now()).AddDate(0, 0, -model.PastShown)
	g, last, err := h.db.Read(r.Context(), from, from.AddDate(0, 0, model.DaysShown))
	if err != nil {
		readError(w, err)
		return
	}
	var page dashboard.Page
	if !last.IsZero() {
		page.Updated = last.Format("2006-01-02 15:04:05 MST")
	}
	for i := range model.DaysShown {
		page.Days = append(page.Days, from.AddDate(0, 0, i).Format(time.DateOnly))
	}
	for _, ch := range h.channels {
		row := dashboard.Row{ID: ch.ID, Name: ch.Name}
		for i := range model.DaysShown {
			d := g[model.Key{Channel: ch.ID, Date: from.AddDate(0, 0, i)}]
			row.Cells = append(row.Cells, dashboard.Cell{Source: d.Source, Minutes: int(d.Coverage() / time.Minute), Count: len(d.Programmes)})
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
	today := model.Midnight(h.now())
	from, n := today.AddDate(0, 0, -model.PastShown), model.DaysShown
	if date := r.URL.Query().Get("date"); date != "" {
		d, err := time.ParseInLocation(time.DateOnly, date, model.Zone)
		if err != nil || d.Before(today.AddDate(0, 0, -model.History)) || d.After(today.AddDate(0, 0, model.Future)) {
			http.Error(w, "日期应为 YYYY-MM-DD，范围为过去 30 天到未来 7 天", http.StatusBadRequest)
			return
		}
		from, n = d, 1
	}
	channels := h.channels
	if id := r.URL.Query().Get("channel"); id != "" {
		channels = nil
		for _, ch := range h.channels {
			if ch.ID == id {
				channels = []config.Channel{ch}
				break
			}
		}
		if len(channels) == 0 {
			http.Error(w, "未知频道 ID", http.StatusNotFound)
			return
		}
	}
	g, _, err := h.db.Read(r.Context(), from, from.AddDate(0, 0, n))
	if err != nil {
		readError(w, err)
		return
	}
	doc := makeGuide(g, channels, from, n)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch r.URL.Path {
	case "/epg.json":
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
