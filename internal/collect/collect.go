// Package collect refreshes public listings independently of HTTP readers.
package collect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"time"

	"epg-go/internal/config"
	"epg-go/internal/model"
	"epg-go/internal/store"
	"epg-go/internal/xmltv"
)

const interval = 5 * time.Hour

type Collector struct {
	cfg    *config.Config
	db     *store.Store
	client *http.Client
	delay  time.Duration
}

func New(cfg *config.Config, db *store.Store) *Collector {
	// The standard transport uses http.ProxyFromEnvironment for both XMLTV
	// and CCTV downloads, including NO_PROXY and loopback exclusions.
	client := &http.Client{Transport: http.DefaultTransport, Timeout: 45 * time.Second}
	return &Collector{cfg: cfg, db: db, client: client, delay: 250 * time.Millisecond}
}

// Run refreshes at startup and every five hours, never overlapping a run.
func (c *Collector) Run(ctx context.Context) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		if err := c.Refresh(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Printf("采集失败，保留已存节目：%v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Refresh publishes bulk feeds first so the guide remains available while
// day-by-day history is being fetched. Save compares each incoming day with
// the existing one, using the same preference rule as Guide.Add.
func (c *Collector) Refresh(ctx context.Context, now time.Time) error {
	today := model.Midnight(now)
	from, until := today.AddDate(0, 0, -model.History), today.AddDate(0, 0, model.Future+1)
	if err := c.db.Save(ctx, now, nil, c.cfg.Priority); err != nil {
		return err
	}
	attempted, received := false, false
	names := slices.Sorted(maps.Keys(c.cfg.Sources))
	for _, kind := range []string{"xmltv", "cctv"} {
		for _, name := range names {
			source := c.cfg.Sources[name]
			mapping := c.cfg.Mapping(name)
			if source.Type != kind || len(mapping) == 0 {
				continue
			}
			attempted = true
			var raw map[string][]model.Programme
			var err error
			switch kind {
			case "xmltv":
				// A national multi-day feed can exceed 110 MiB before parsing.
				err = download(ctx, c.client, source.URL, 192<<20, func(r io.Reader) error {
					var parseErr error
					raw, parseErr = xmltv.Parse(r, mapping, model.Zone, from, until)
					return parseErr
				})
			case "cctv":
				raw, err = c.fetchCalendar(ctx, source.URL, mapping, today)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				log.Printf("%s 获取失败：%v", name, err)
				continue
			}
			g := make(model.Guide)
			g.Add(name, raw, from, until, c.cfg.Priority)
			if len(g) == 0 {
				log.Printf("%s 未返回匹配的节目", name)
				continue
			}
			if err := c.db.Save(ctx, now, g, c.cfg.Priority); err != nil {
				return fmt.Errorf("save %s: %w", name, err)
			}
			received = true
			log.Printf("%s 获取到 %d 份频道日节目单", name, len(g))
		}
	}
	// Maintenance is independent of source availability. Its failure must not
	// undo published listings or obscure a failed collection.
	if err := c.db.FinishRefresh(ctx, now, received); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Printf("数据库维护失败：%v", err)
	}
	if attempted && !received {
		return errors.New("所有来源均未返回可用节目")
	}
	return nil
}

func (c *Collector) fetchCalendar(ctx context.Context, endpoint string, mapping map[string]string, today time.Time) (map[string][]model.Programme, error) {
	existing, err := c.db.Archived(ctx, today.AddDate(0, 0, -model.History), today.AddDate(0, 0, -model.PastShown))
	if err != nil {
		return nil, err
	}
	out := make(map[string][]model.Programme)
	first := true
	// The built-in 48 channel mapping fits in a single request per date.
	for ids := range slices.Chunk(slices.Sorted(maps.Keys(mapping)), 48) {
		batch := make(map[string]string, len(ids))
		for _, id := range ids {
			batch[id] = mapping[id]
		}
		// A provider can reject all forecast dates while serving history,
		// or vice versa. Apply failure backoff separately in each direction.
		for _, days := range requestDays(today, batch, existing) {
			failures := 0
			for _, day := range days {
				if !first && c.delay > 0 {
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(c.delay):
					}
				}
				first = false
				raw, err := fetchCCTV(ctx, c.client, endpoint, batch, day)
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if err != nil {
					if errors.Is(err, errNoListings) {
						continue
					}
					log.Printf("央视网 %s 查询失败：%v", day.Format(time.DateOnly), err)
					failures++
					if failures >= 3 {
						break
					}
					continue
				}
				failures = 0
				for id, ps := range raw {
					out[id] = append(out[id], ps...)
				}
			}
		}
	}
	return out, nil
}

// Request today first, then forecasts and history, nearest dates first.
func requestDays(today time.Time, batch map[string]string, existing map[model.Key]bool) [][]time.Time {
	var upcoming, past []time.Time
	for i := 0; i <= model.Future; i++ {
		upcoming = append(upcoming, today.AddDate(0, 0, i))
	}
	for i := 1; i <= model.History; i++ {
		day := today.AddDate(0, 0, -i)
		for _, id := range batch {
			if i <= model.PastShown || !existing[model.Key{Channel: id, Date: day}] {
				past = append(past, day)
				break
			}
		}
	}
	return [][]time.Time{upcoming, past}
}
