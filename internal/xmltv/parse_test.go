package xmltv

import (
	"strings"
	"testing"
	"time"
)

var beijing = time.FixedZone("UTC+8", 8*60*60)
var day = time.Date(2026, 5, 2, 0, 0, 0, 0, beijing)

func TestParseMappingAndTimes(t *testing.T) {
	const feed = `<?xml version="1.0" encoding="UTF-8"?>
	<!DOCTYPE tv SYSTEM "xmltv.dtd">
	<tv>
		<channel id="42"><display-name>HD</display-name><display-name> 综合 </display-name></channel>
		<channel id="news"><display-name>综合</display-name></channel>
		<channel id="other"><display-name>综合高清</display-name></channel>
		<programme channel="42" start="20260501154500 +0000" stop="20260502001500 +08:00">
			<title> </title><title lang="zh"> 剧场 &amp; 访谈 </title><title>Drama</title>
			<desc><![CDATA[ <直播> ]]></desc><desc>Live</desc>
		</programme>
		<programme channel="news" start="2026050212" stop="202605021230"><title>午间新闻</title></programme>
		<programme channel="other" start="2026050212" stop="202605021230"><title>未选择</title></programme>
		<programme channel="radio" start="202605021200-0400" stop="202605021615Z"><title>音乐</title></programme>
	</tv>`
	mapping := map[string]string{"综合": "c1", "news": "c2", "radio": "c3"}
	got, err := Parse(strings.NewReader("\uFEFF"+feed), mapping, beijing, day, day.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(mapping) != 3 || len(got) != 2 || len(got["c1"]) != 1 || len(got["c2"]) != 1 {
		t.Fatalf("unexpected mapping or results: %v, %v", mapping, got)
	}
	show := got["c1"][0]
	if show.Title != "剧场 & 访谈" || show.Description != "<直播>" || !show.Start.Equal(day.Add(-15*time.Minute)) || !show.Stop.Equal(day.Add(15*time.Minute)) {
		t.Errorf("overnight programme: %+v", show)
	}
	news := got["c2"][0]
	if news.Title != "午间新闻" || !news.Start.Equal(day.Add(12*time.Hour)) || news.Stop.Sub(news.Start) != 30*time.Minute {
		t.Errorf("missing offset: %+v", news)
	}
}

func TestParseSelectsOneChannelPerMapping(t *testing.T) {
	const aliases = `
		<channel id="Z"><display-name>X</display-name></channel>
		<channel id="B"><display-name>X</display-name></channel>
		<channel id="A"><display-name>X</display-name></channel>
		<programme channel="Z" start="202605020930" stop="202605021030"><title>Z</title></programme>
		<programme channel="B" start="2026050209" stop="2026050210"><title>B</title></programme>
		<programme channel="A" start="2026050209" stop="2026050210"><title> </title></programme>
	`
	for _, tc := range []struct{ name, channel, programme, want string }{
		{"exact ID overrides earlier alias", `<channel id="X"><display-name>综合</display-name></channel>`,
			`<programme channel="X" start="202605020915" stop="202605021015"><title>X</title></programme>`, "X"},
		{"exact ID without metadata", "",
			`<programme channel="X" start="2026050212" stop="2026050213"><title>X</title></programme>`, "X"},
		{"exact ID outside window", `<channel id="X"><display-name>X</display-name></channel>`,
			`<programme channel="X" start="2026050301" stop="2026050302"><title>X</title></programme>`, "B"},
		{"first usable alias by ID", "", "", "B"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			feed := "<tv>" + tc.channel + aliases + tc.programme + "</tv>"
			got, err := Parse(strings.NewReader(feed), map[string]string{"X": "one"}, beijing, day, day.Add(24*time.Hour))
			if err != nil || len(got) != 1 || len(got["one"]) != 1 || got["one"][0].Title != tc.want {
				t.Fatalf("got %+v, error %v, want only %s", got, err, tc.want)
			}
		})
	}
}

func TestParseInferStopWithinChannel(t *testing.T) {
	const feed = `<tv>
		<programme channel="a" start="202605030030"><title>次日</title></programme>
		<programme channel="a" start="202605011900" stop="202605020000"><title>刚好结束</title></programme>
		<programme channel="a" start="202605022330"><title>夜间</title></programme>
		<programme channel="b" start="202605022345"><title>无结束时间</title></programme>
		<programme channel="b" start="202605020000" stop="202605020100"><title>清晨</title></programme>
		<programme channel="c" start="202605020001"><title>间隔过长</title></programme>
		<programme channel="c" start="202605030002"><title>次日</title></programme>
	</tv>`
	got, err := Parse(strings.NewReader(feed), map[string]string{"a": "1", "b": "1", "c": "2"}, beijing, day, day.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got["1"]) != 2 {
		t.Fatalf("unexpected results: %v", got)
	}
	for _, p := range got["1"] {
		if (p.Title != "夜间" && p.Title != "清晨") || p.Stop.Sub(p.Start) != time.Hour {
			t.Errorf("wrong inference: %+v", p)
		}
	}
}

func TestParseSkipBadRecords(t *testing.T) {
	const feed = `<tv>
		<programme channel="1" start="bad" stop="2026050210"><title>坏时间</title></programme>
		<programme channel="1" start="2026050208" stop="oops"><title>坏结束时间</title></programme>
		<programme channel="1" start="2026050209" stop="2026050209"><title>空时段</title></programme>
		<programme channel="1" start="2026050210" stop="2026050209"><title>反向时段</title></programme>
		<programme channel="1" start="2026050210" stop="2026050211"><title> </title></programme>
		<programme channel="1" start="2026050211" stop="2026050212"><title>实况</title></programme>
	</tv>`
	got, err := Parse(strings.NewReader(feed), map[string]string{"1": "one"}, beijing, day, day.Add(24*time.Hour))
	if err != nil || len(got["one"]) != 1 || got["one"][0].Title != "实况" {
		t.Fatalf("results %v, error %v", got, err)
	}
}

func TestParseRejectsMalformedFeed(t *testing.T) {
	const valid = `<tv><programme channel="1" start="2026050201" stop="2026050202"><title>早间</title></programme>`
	for _, feed := range []string{"", "<html>error</html>", "<tv/><tv/>", valid, valid + "<programme>", valid + "</tv>error"} {
		got, err := Parse(strings.NewReader(feed), map[string]string{"1": "one"}, beijing, day, day.Add(24*time.Hour))
		if err == nil || got != nil {
			t.Fatalf("accepted malformed %q, got %v", feed, got)
		}
	}
}

func TestParseTime(t *testing.T) {
	for _, value := range []string{"20260502000000 +0800", "202605011600Z", "2026050116 UTC", "2026050117 BST", "202605011230 -03:30"} {
		if got := parseTime(value, beijing); !got.Equal(day) {
			t.Errorf("parseTime(%q) = %v, want %v", value, got, day)
		}
	}
	for _, value := range []string{"202605", "2026050209 +0060", "2026050209 +2400", "2026050209 XYZ", "202605022500", "202602300100"} {
		if got := parseTime(value, beijing); !got.IsZero() {
			t.Errorf("accepted %q as %v", value, got)
		}
	}
}
