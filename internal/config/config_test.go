package config

import (
	"strings"
	"testing"
)

const sample = `
sources:
  primary: {type: cctv, url: https://example.org/list}
  archive: {type: xmltv, url: https://example.org/a.xml.gz}
channels:
  - id: CCTV9
    name: 纪录
    feeds:
      - {source: primary, id: cctvjilu}
      - {source: archive, id: CCTV-9}
  - {id: local, name: 本地}
`

func TestMapping(t *testing.T) {
	c, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mapping("primary")["cctvjilu"] != "CCTV9" || c.Mapping("archive")["CCTV-9"] != "CCTV9" ||
		c.Priority("CCTV9", "primary") >= c.Priority("CCTV9", "archive") {
		t.Fatal("lost channel alias or priority")
	}
}

func TestValidation(t *testing.T) {
	for _, pair := range [][2]string{
		{"id: local", "id: CCTV9"}, {"id: local", "typo: local"},
		{"source: archive", "source: other"}, {"source: archive", "source: primary"},
		{"cctvjilu", "cctv1,cctv2"}, {"https:", "file:"}, {"type: xmltv", "type: raw"},
		{"name: 本地", "name: 本地, feeds: [{source: archive, id: CCTV-9}]"},
		{"name: 本地}", "name: 本地}\n---\n{}"},
	} {
		if _, err := Parse([]byte(strings.Replace(sample, pair[0], pair[1], 1))); err == nil {
			t.Errorf("accepted replacement %v", pair)
		}
	}
}
