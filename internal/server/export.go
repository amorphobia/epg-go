package server

import (
	"encoding/xml"
	"io"
	"time"

	"epg-go/internal/config"
	"epg-go/internal/model"
)

type guide struct {
	Channels []channel `json:"channels"`
}

type channel struct {
	ID   string `json:"id" xml:"id,attr"`
	Name string `json:"name" xml:"display-name"`
	Days []day  `json:"days" xml:"-"`
}

type day struct {
	Date        string            `json:"date"`
	Source      string            `json:"source"`
	Placeholder bool              `json:"placeholder"`
	Programmes  []model.Programme `json:"programmes"`
}

func makeGuide(g model.Guide, channels []config.Channel, from time.Time, n int) guide {
	var doc guide
	for _, ch := range channels {
		c := channel{ID: ch.ID, Name: ch.Name}
		for i := range n {
			date := from.AddDate(0, 0, i)
			d := g[model.Key{Channel: ch.ScheduleID(), Date: date}]
			item := day{Date: date.Format(time.DateOnly), Source: d.Source, Programmes: d.Programmes}
			if len(d.Programmes) == 0 {
				item.Placeholder = true
				for hour := range 24 {
					t := date.Add(time.Duration(hour) * time.Hour)
					item.Programmes = append(item.Programmes, model.Programme{Start: t, Stop: t.Add(time.Hour), Title: "精彩节目"})
				}
			}
			c.Days = append(c.Days, item)
		}
		doc.Channels = append(doc.Channels, c)
	}
	return doc
}

type xmlProgramme struct {
	Channel     string `xml:"channel,attr"`
	Start       string `xml:"start,attr"`
	Stop        string `xml:"stop,attr"`
	Title       string `xml:"title"`
	Description string `xml:"desc,omitempty"`
}

// XMLTV requires all channel declarations before the first programme.
func writeXML(w io.Writer, doc guide) error {
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	tv := xml.StartElement{Name: xml.Name{Local: "tv"}, Attr: []xml.Attr{{Name: xml.Name{Local: "generator-info-name"}, Value: "epg-go"}}}
	if err := enc.EncodeToken(tv); err != nil {
		return err
	}
	for _, ch := range doc.Channels {
		if err := enc.EncodeElement(ch, xml.StartElement{Name: xml.Name{Local: "channel"}}); err != nil {
			return err
		}
	}
	const layout = "20060102150405 -0700"
	for _, ch := range doc.Channels {
		for _, d := range ch.Days {
			for _, p := range d.Programmes {
				v := xmlProgramme{ch.ID, p.Start.In(model.Zone).Format(layout), p.Stop.In(model.Zone).Format(layout), p.Title, p.Description}
				if err := enc.EncodeElement(v, xml.StartElement{Name: xml.Name{Local: "programme"}}); err != nil {
					return err
				}
			}
		}
	}
	if err := enc.EncodeToken(tv.End()); err != nil {
		return err
	}
	return enc.Close()
}
