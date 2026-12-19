package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"epg-go/internal/config"
)

// The Shanghai playlist repeats eleven tvg-ids for 4K lines. They need distinct
// export IDs, while the original tvg-ids must continue to resolve as before.
func TestShanghaiLineup(t *testing.T) {
	cfg, err := config.Parse(defaults)
	if err != nil {
		t.Fatal(err)
	}
	lines := make(map[string]string)
	schedules := make(map[string]bool)
	for i, ch := range cfg.Channels {
		if ch.Group != "上海IPTV" {
			continue
		}
		if i != len(lines) {
			t.Fatalf("Shanghai lineup interrupted before %s", ch.ID)
		}
		lines[ch.ID] = ch.ScheduleID()
		schedules[ch.ScheduleID()] = true
	}
	if len(lines) != 113 || len(schedules) != 102 {
		t.Fatalf("Shanghai: %d entries, %d schedules", len(lines), len(schedules))
	}
	for _, id := range strings.Fields("东方卫视 欢笑剧场 CCTV16 北京卫视 广东卫视 湖南卫视 江苏卫视 山东卫视 深圳卫视 四川卫视 浙江卫视") {
		if lines[id] != id || lines[id+"4K"] != id {
			t.Errorf("incorrect simulcast for %s", id)
		}
	}
	if lines["CCTV4K"] != "CCTV4K" || lines["CGTN"] != "CGTN英语" {
		t.Fatal("lost the independent CCTV4K channel or existing CGTN history")
	}
	for _, tt := range []struct{ source, upstream, id string }{
		{"erw", "上海新闻综合", "上海新闻综合"},
		{"guangyu", "上海综合", "上海新闻综合"},
		{"erw", "第一财经", "上海第一财经"},
		{"erw", "央视文化精品", "文化精品"},
		{"guangyu", "中国教育4", "CETV4"},
		{"zsdc", "CGTN英语", "CGTN英语"},
		{"cctv", "cctvjilu", "CCTV9"},
	} {
		if got := cfg.Mapping(tt.source)[tt.upstream]; got != tt.id {
			t.Errorf("%s/%s mapped to %q, want %q", tt.source, tt.upstream, got, tt.id)
		}
	}
}

func TestRegionalLineup(t *testing.T) {
	cfg, err := config.Parse(defaults)
	if err != nil {
		t.Fatal(err)
	}
	regions := make(map[string]int)
	for _, ch := range cfg.Channels {
		if ch.Group == "" {
			t.Errorf("%q missing a group", ch.ID)
		}
		if ch.Group != "上海IPTV" && len(ch.Feeds) == 0 {
			t.Errorf("%q missing a source", ch.ID)
		}
		regions[ch.Group]++
	}
	for _, region := range strings.Fields("北京 天津 河北 山西 内蒙古 辽宁 吉林 黑龙江 江苏 浙江 安徽 福建 江西 山东 河南 湖北 湖南 广东 广西 海南 重庆 四川 贵州 云南 西藏 陕西 甘肃 青海 宁夏 新疆 香港 澳门 台湾") {
		if regions[region] == 0 {
			t.Errorf("missing region %s", region)
		}
	}
	erw, guangyu := cfg.Mapping("erw"), cfg.Mapping("guangyu")
	for _, pair := range [][2]string{
		{"南京新闻综合", "南京综合"},
		{"第一财经", "第一财经"},
		{"吉林都市", "吉视都市"},
		{"钱江都市", "浙江钱江都市"},
	} {
		a, b := erw[pair[0]], guangyu[pair[1]]
		if a == "" || a != b {
			t.Errorf("%v must resolve to one channel, got %q and %q", pair, a, b)
		}
	}
}

func TestStandaloneConfig(t *testing.T) {
	if _, err := config.Parse(defaults); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	cfg, err := loadConfig("")
	if err != nil || len(cfg.Channels) == 0 {
		t.Fatalf("missing embedded channels: %v", err)
	}
	if _, err := loadConfig("missing.yaml"); !os.IsNotExist(err) {
		t.Fatalf("explicit path silently ignored: %v", err)
	}
	if err := os.WriteFile(filepath.Join(".", "channels.yaml"), []byte("channels: [{id: test, name: Test}]"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = loadConfig("")
	if err != nil || len(cfg.Channels) != 1 || cfg.Channels[0].ID != "test" {
		t.Fatalf("override: %v", err)
	}
}
