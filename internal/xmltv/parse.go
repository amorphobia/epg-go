// Package xmltv reads XMLTV listings from a decompressed stream.
package xmltv

import (
	"encoding/xml"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"epg-go/internal/model"
)

// Parse returns programmes overlapping [from, until), without clipping them.
// Exact channel IDs take precedence over display names. Missing offsets use
// loc. A malformed document invalidates the entire download.
func Parse(r io.Reader, mapping map[string]string, loc *time.Location, from, until time.Time) (map[string][]model.Programme, error) {
	d := xml.NewDecoder(r)
	ids := maps.Clone(mapping)
	byChannel := make(map[string][]model.Programme)
	var opened, closed bool
	for {
		token, err := d.Token()
		if err == io.EOF {
			if !closed {
				return nil, errors.New("xmltv: missing or incomplete tv element")
			}
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.CharData:
			if strings.TrimSpace(strings.TrimPrefix(string(t), "\uFEFF")) != "" {
				return nil, errors.New("xmltv: unexpected text outside a listing")
			}
		case xml.EndElement:
			closed = true
		case xml.StartElement:
			if closed || (!opened && t.Name.Local != "tv") {
				return nil, errors.New("xmltv: expected a single tv root element")
			}
			if !opened {
				opened = true
				continue
			}
			switch t.Name.Local {
			case "channel":
				var ch struct {
					ID    string   `xml:"id,attr"`
					Names []string `xml:"display-name"`
				}
				err = d.DecodeElement(&ch, &t)
				if ch.ID != "" && ids[ch.ID] == "" {
					for _, name := range ch.Names {
						if id := mapping[strings.TrimSpace(name)]; id != "" {
							ids[ch.ID] = id
							break
						}
					}
				}
			case "programme":
				id, p, readErr := readProgramme(d, t, ids, loc, from, until)
				err = readErr
				if id != "" {
					byChannel[id] = append(byChannel[id], p)
				}
			default:
				err = d.Skip()
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return selectWindow(byChannel, ids, from, until), nil
}

const maxDuration = 24 * time.Hour

func readProgramme(d *xml.Decoder, t xml.StartElement, ids map[string]string, loc *time.Location, from, until time.Time) (string, model.Programme, error) {
	var id, start, stop string
	for _, attr := range t.Attr {
		switch attr.Name.Local {
		case "channel":
			id = attr.Value
		case "start":
			start = attr.Value
		case "stop":
			stop = attr.Value
		}
	}
	var p model.Programme
	if id == "" || ids[id] == "" {
		return "", p, d.Skip()
	}
	// Keep one extra day on either side for overnight shows and stop inference.
	p.Start = parseTime(start, loc)
	if p.Start.IsZero() || p.Start.Before(from.Add(-maxDuration)) || !p.Start.Before(until.Add(maxDuration)) {
		return "", p, d.Skip()
	}
	if stop != "" {
		p.Stop = parseTime(stop, loc)
		if !p.Stop.After(p.Start) || p.Stop.Sub(p.Start) > maxDuration {
			return "", p, d.Skip()
		}
	}
	var content struct {
		Titles []string `xml:"title"`
		Descs  []string `xml:"desc"`
	}
	if err := d.DecodeElement(&content, &t); err != nil {
		return "", p, err
	}
	p.Title = firstText(content.Titles)
	p.Description = firstText(content.Descs)
	return id, p, nil
}

func firstText(values []string) string {
	for _, value := range values {
		if v := strings.TrimSpace(value); v != "" {
			return v
		}
	}
	return ""
}

func selectWindow(byChannel map[string][]model.Programme, ids map[string]string, from, until time.Time) map[string][]model.Programme {
	out := make(map[string][]model.Programme)
	// Infer stop times before merging aliases. Different upstream channels
	// must never supply an end time for each other's listings.
	for _, id := range slices.Sorted(maps.Keys(byChannel)) {
		list := byChannel[id]
		slices.SortStableFunc(list, func(a, b model.Programme) int { return a.Start.Compare(b.Start) })
		for i, p := range list {
			if p.Stop.IsZero() && i+1 < len(list) {
				p.Stop = list[i+1].Start
			}
			if p.Title == "" || !p.Stop.After(p.Start) || p.Stop.Sub(p.Start) > maxDuration {
				continue
			}
			if p.Start.Before(until) && p.Stop.After(from) {
				local := ids[id]
				out[local] = append(out[local], p)
			}
		}
	}
	return out
}

func parseTime(value string, loc *time.Location) time.Time {
	value = strings.TrimSpace(value)
	n := len(value) - len(strings.TrimLeft(value, "0123456789"))
	if n != 10 && n != 12 && n != 14 {
		return time.Time{}
	}
	layout := "20060102150405"[:n]
	zone := strings.TrimSpace(value[n:])
	value = value[:n]
	switch zone {
	case "":
	case "Z", "GMT", "UTC":
		loc = time.UTC
	case "BST":
		loc = time.FixedZone("BST", 3600)
	default:
		if len(zone) == 6 && zone[3] == ':' {
			zone = zone[:3] + zone[4:]
		}
		if len(zone) != 5 || zone[1:3] >= "24" || zone[3:] >= "60" {
			return time.Time{}
		}
		layout += "-0700"
		value += zone
	}
	t, _ := time.ParseInLocation(layout, value, loc)
	return t
}
