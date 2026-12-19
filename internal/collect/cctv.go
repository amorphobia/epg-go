package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"epg-go/internal/model"
)

var errNoListings = errors.New("CCTV: no valid programmes")

func fetchCCTV(ctx context.Context, client *http.Client, endpoint string, mapping map[string]string, day time.Time) (map[string][]model.Programme, error) {
	if len(mapping) == 0 {
		return nil, errors.New("CCTV: no channels requested")
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	ids := slices.Sorted(maps.Keys(mapping))
	query := u.Query()
	query.Set("c", strings.Join(ids, ","))
	query.Set("serviceId", "tvcctv")
	query.Set("d", day.Format("20060102"))
	u.RawQuery = query.Encode()

	var reply struct {
		Code json.Number                `json:"errcode"`
		Msg  string                     `json:"msg"`
		Data map[string]json.RawMessage `json:"data"`
	}
	err = download(ctx, client, u.String(), 8<<20, func(r io.Reader) error {
		b, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, &reply)
	})
	if err != nil {
		return nil, err
	}
	if reply.Code != "" && reply.Code != "0" {
		return nil, fmt.Errorf("CCTV: error %s: %.200q", reply.Code, reply.Msg)
	}

	until := day.AddDate(0, 0, 1)
	out := make(map[string][]model.Programme)
	// Decode each channel and programme independently. One bad record must
	// not discard a valid day for the rest of the batch.
	for _, id := range ids {
		var channel struct {
			List []json.RawMessage `json:"list"`
		}
		if json.Unmarshal(reply.Data[id], &channel) != nil {
			continue
		}
		for _, raw := range channel.List {
			var entry struct {
				Title string `json:"title"`
				Start int64  `json:"startTime"`
				End   int64  `json:"endTime"`
			}
			if json.Unmarshal(raw, &entry) != nil {
				continue
			}
			p := model.Programme{
				Title: strings.TrimSpace(entry.Title),
				Start: time.Unix(entry.Start, 0).In(day.Location()),
				Stop:  time.Unix(entry.End, 0).In(day.Location()),
			}
			if p.Title == "" || !p.Stop.After(p.Start) || p.Stop.Sub(p.Start) > 24*time.Hour {
				continue
			}
			if p.Start.Before(until) && p.Stop.After(day) {
				local := mapping[id]
				out[local] = append(out[local], p)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w for %s", errNoListings, day.Format(time.DateOnly))
	}
	return out, nil
}
