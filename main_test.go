package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	lines := make(map[string]config.Channel)
	schedules := make(map[string]bool)
	for i, ch := range cfg.Channels {
		if ch.Group != "上海IPTV" {
			continue
		}
		if i != len(lines) {
			t.Fatalf("Shanghai lineup interrupted before %s", ch.ID)
		}
		lines[ch.ID] = ch
		schedules[ch.ScheduleID()] = true
	}
	if len(lines) != 113 || len(schedules) != 102 {
		t.Fatalf("Shanghai: %d entries, %d schedules", len(lines), len(schedules))
	}
	for _, id := range strings.Fields("东方卫视 欢笑剧场 CCTV16 北京卫视 广东卫视 湖南卫视 江苏卫视 山东卫视 深圳卫视 四川卫视 浙江卫视") {
		if lines[id].ScheduleID() != id || lines[id+"4K"].ScheduleID() != id {
			t.Errorf("incorrect simulcast for %s", id)
		}
	}
	if lines["CCTV4K"].ScheduleID() != "CCTV4K" || lines["CGTN"].ScheduleID() != "CGTN英语" {
		t.Fatal("lost the independent CCTV4K channel or existing CGTN history")
	}
	for _, want := range []config.Channel{
		{ID: "生活时尚", Name: "智力体育", Feeds: []config.Feed{
			{Source: "erw", ID: "智力体育"},
			{Source: "guangyu", ID: "生活时尚"},
		}},
		{ID: "欢笑剧场", Name: "多彩文体", Feeds: []config.Feed{
			{Source: "erw", ID: "多彩文体"},
			{Source: "zsdc", ID: "欢笑剧场"},
			{Source: "guangyu", ID: "欢笑剧场"},
		}},
		{ID: "欢笑剧场4K", Name: "多彩文体「4K」", Schedule: "欢笑剧场"},
	} {
		got := lines[want.ID]
		if got.Name != want.Name || got.ScheduleID() != want.ScheduleID() {
			t.Errorf("%s: got name %q and schedule %q, want %q and %q", want.ID, got.Name, got.ScheduleID(), want.Name, want.ScheduleID())
		}
		if !slices.Equal(got.Feeds, want.Feeds) {
			t.Errorf("%s: got feeds %+v, want %+v", want.ID, got.Feeds, want.Feeds)
		}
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

func TestConfigPrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	autoPath := filepath.Join("data", "channels.yaml")
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(path, id string) {
		t.Helper()
		cfg, err := loadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Channels) != 1 || cfg.Channels[0].ID != id {
			t.Fatalf("path %q: got %d channels, want only %q", path, len(cfg.Channels), id)
		}
	}

	write("channels.yaml", "channels: [{id: cwd, name: Test}]")
	cfg, err := loadConfig("")
	if err != nil || len(cfg.Channels) < 113 || cfg.Channels[0].ID != "上海新闻综合" {
		t.Fatalf("expected embedded lineup, ignoring root channels.yaml: %v", err)
	}
	if _, err := loadConfig(autoPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("explicit missing config silently ignored: %v", err)
	}
	if err := os.Mkdir("data", 0o700); err != nil {
		t.Fatal(err)
	}
	write(autoPath, "channels: [{id: data, name: Test}]")
	check("", "data")
	check("channels.yaml", "cwd")
	other := filepath.Join(t.TempDir(), "自定义 频道.yaml")
	write(other, "channels: [{id: explicit, name: Test}]")
	check(other, "explicit")
	if _, err := loadConfig("missing.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("explicit path silently ignored: %v", err)
	}
	write(other, "channels: []")
	if _, err := loadConfig(other); err == nil || !strings.Contains(err.Error(), other) {
		t.Fatalf("expected invalid explicit file error, got %v", err)
	}
	write(autoPath, "bad: [")
	if _, err := loadConfig(""); err == nil || !strings.Contains(err.Error(), autoPath) {
		t.Fatalf("expected invalid data config error, got %v", err)
	}
	check("channels.yaml", "cwd")
}

func TestOptions(t *testing.T) {
	db := filepath.Join("data", "epg.db")
	for _, tt := range []struct {
		args []string
		want options
	}{
		{nil, options{listen: ":8899", db: db}},
		{[]string{"--config", "a.yaml", "--listen=:1234", "--db", "a.db", "--once"},
			options{config: "a.yaml", listen: ":1234", db: "a.db", once: true}},
		{[]string{"-c=a.yaml", "-l", ":1234", "-d", "a.db", "-o"},
			options{config: "a.yaml", listen: ":1234", db: "a.db", once: true}},
		{[]string{"-c", "a.yaml", "--listen", ":1234", "-d=a.db", "--offline", "--once=false"},
			options{config: "a.yaml", listen: ":1234", db: "a.db", offline: true}},
		{[]string{"--offline"}, options{listen: ":8899", db: db, offline: true}},
		{[]string{"-n"}, options{listen: ":8899", db: db, offline: true}},
		{[]string{"--print-config"}, options{listen: ":8899", db: db, printConfig: true}},
		{[]string{"-p"}, options{listen: ":8899", db: db, printConfig: true}},
		{[]string{"--version"}, options{listen: ":8899", db: db, version: true}},
		{[]string{"-v"}, options{listen: ":8899", db: db, version: true}},
	} {
		got, err := parseOptions(tt.args)
		if err != nil || got != tt.want {
			t.Errorf("%q: got %+v, %v, want %+v", tt.args, got, err, tt.want)
		}
	}
	for _, help := range []string{"-h", "--help"} {
		if got, err := parseOptions([]string{help}); err != nil || !got.help {
			t.Errorf("%s: got %v", help, err)
		}
	}
	for _, args := range [][]string{
		{"-n", "--once"}, {"--offline", "-o"}, {"--config"}, {"--config="},
		{"-c", " "}, {"--db", "--once"}, {"-o=bad"}, {"--unknown"}, {"unexpected"},
		{"-config", "a.yaml"}, {"-listen=:8899"}, {"-db", "test.db"}, {"-print-config"},
		{"-offline"}, {"-once"}, {"-help"}, {"-version"}, {"--v"},
		{"--c", "a.yaml"}, {"--l=:8899"}, {"--d", "test.db"}, {"--p"}, {"--o"}, {"--n"}, {"--h"},
	} {
		if _, err := parseOptions(args); err == nil {
			t.Errorf("expected error for %q", args)
		}
	}
}
