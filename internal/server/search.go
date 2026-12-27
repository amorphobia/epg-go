package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"epg-go/internal/model"
	"epg-go/internal/store"
)

type searchChannel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

type searchItem struct {
	Title    string          `json:"title"`
	Start    time.Time       `json:"start"`
	Stop     time.Time       `json:"stop"`
	Status   string          `json:"status"`
	Source   string          `json:"source"`
	Channels []searchChannel `json:"channels"`
}

type searchPage struct {
	AsOf       time.Time    `json:"as_of"`
	Items      []searchItem `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

// Keep pagination stateless. Only this process can issue offsets, and a
// cursor is tied to its original filters and clock, even across midnight.
var cursorKey = []byte(rand.Text())

func searchCursor(query url.Values, asOf time.Time, offset int) string {
	pos := strconv.FormatInt(asOf.Unix(), 10) + "." + strconv.Itoa(offset) + "."
	mac := hmac.New(sha256.New, cursorKey)
	mac.Write([]byte(pos + query.Encode()))
	return pos + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func parseSearch(query url.Values, now time.Time) (store.SearchFilter, error) {
	f := store.SearchFilter{Now: now.In(model.Zone).Truncate(time.Second), Status: "all", Limit: 30}
	for _, values := range query {
		if len(values) != 1 || !utf8.ValidString(values[0]) || strings.ContainsRune(values[0], 0) {
			return f, errors.New("搜索参数重复或无效")
		}
	}
	maxRunes := 64
	if query.Has("exact") {
		switch query.Get("exact") {
		case "1":
			f.Exact, maxRunes = true, 512
		case "0":
		default:
			return f, errors.New("exact 仅支持 0 或 1")
		}
	}
	q := strings.TrimSpace(query.Get("q"))
	if q == "" || utf8.RuneCountInString(q) > maxRunes {
		return f, fmt.Errorf("请指定 1 到 %d 个字符的节目名 q", maxRunes)
	}
	if f.Exact {
		f.Terms = []string{strings.ToLower(q)}
	} else {
		f.Terms = strings.Fields(strings.ToLower(q))
	}
	if query.Has("ch") && strings.TrimSpace(query.Get("ch")) == "" {
		return f, errors.New("频道 ch 不能为空")
	}
	if query.Has("status") {
		f.Status = query.Get("status")
		switch f.Status {
		case "all", "live", "upcoming", "past":
		default:
			return f, errors.New("status 仅支持 all、live、upcoming 和 past")
		}
	}
	if query.Has("limit") {
		limit, err := strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return f, errors.New("limit 必须为 1 到 100 的整数")
		}
		f.Limit = limit
	}
	if query.Has("cursor") {
		token := query.Get("cursor")
		query.Del("cursor")
		seconds, rest, _ := strings.Cut(token, ".")
		position, _, _ := strings.Cut(rest, ".")
		stamp, timeErr := strconv.ParseInt(seconds, 10, 64)
		offset, offsetErr := strconv.Atoi(position)
		asOf := time.Unix(stamp, 0).In(model.Zone)
		if timeErr != nil || offsetErr != nil || offset < 1 || asOf.After(f.Now) ||
			!hmac.Equal([]byte(token), []byte(searchCursor(query, asOf, offset))) {
			return f, errors.New("翻页游标无效或搜索条件已改变，请重新搜索")
		}
		f.Now, f.Offset = asOf, offset
	}
	today := model.Midnight(f.Now)
	if !query.Has("from") && !query.Has("to") {
		f.From = today.AddDate(0, 0, -model.PastShown)
		f.Until = f.From.AddDate(0, 0, model.DaysShown)
		return f, nil
	}
	from, to := query.Get("from"), query.Get("to")
	if !query.Has("from") {
		from = to
	}
	if !query.Has("to") {
		to = from
	}
	start, startErr := time.ParseInLocation("20060102", from, model.Zone)
	end, endErr := time.ParseInLocation("20060102", to, model.Zone)
	if startErr != nil || endErr != nil || end.Before(start) || start.Before(today.AddDate(0, 0, -model.History)) ||
		end.After(today.AddDate(0, 0, model.Future)) {
		return f, errors.New("请按 YYYYMMDD 指定有效起止日期，范围为过去 30 天到未来 7 天")
	}
	f.From, f.Until = start, end.AddDate(0, 0, 1)
	return f, nil
}

func (h *handler) search(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "搜索参数无效", http.StatusBadRequest)
		return
	}
	f, err := parseSearch(query, h.now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	channels := h.selectChannels(w, query, query.Get("ch"))
	if len(channels) == 0 {
		return
	}
	f.IDs = scheduleIDs(channels)
	lines := make(map[string][]searchChannel, len(f.IDs))
	for _, ch := range channels {
		id := ch.ScheduleID()
		lines[id] = append(lines[id], searchChannel{ch.ID, ch.Name, ch.Group})
	}
	// Look ahead one row to avoid a second scan for the total count.
	f.Limit++
	hits, err := h.db.Search(r.Context(), f)
	if err != nil {
		if r.Context().Err() == nil {
			readError(w, err)
		}
		return
	}
	page := searchPage{AsOf: f.Now, Items: make([]searchItem, 0, len(hits))}
	if len(hits) == f.Limit {
		hits = hits[:len(hits)-1]
		next := searchCursor(query, f.Now, f.Offset+len(hits))
		page.NextCursor = &next
	}
	for _, p := range hits {
		status := "live"
		if p.Start.After(f.Now) {
			status = "upcoming"
		} else if !p.Stop.After(f.Now) {
			status = "past"
		}
		page.Items = append(page.Items, searchItem{
			Title: p.Title, Start: p.Start.In(model.Zone), Stop: p.Stop.In(model.Zone),
			Status: status, Source: p.Source, Channels: lines[p.Channel],
		})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := json.NewEncoder(w).Encode(page); err != nil {
		log.Printf("节目搜索输出失败：%v", err)
	}
}
