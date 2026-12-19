// Package config validates source-specific names before any network requests.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Sources  map[string]Source
	Channels []Channel
}

type Source struct {
	Type string
	URL  string
}

type Channel struct {
	ID       string
	Name     string
	Group    string
	Schedule string
	Feeds    []Feed
}

// ScheduleID identifies the stored listings, even for a simulcast with its own ID.
func (ch Channel) ScheduleID() string {
	if ch.Schedule != "" {
		return ch.Schedule
	}
	return ch.ID
}

// Feeds are ordered from most to least preferred for each channel.
type Feed struct {
	Source string
	ID     string
}

var cctvID = regexp.MustCompile("^[a-zA-Z0-9_]+$")

func Parse(data []byte) (*Config, error) {
	var cfg Config
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("channels YAML: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("expected a single YAML document")
	}
	if len(cfg.Channels) == 0 {
		return nil, errors.New("no channels configured")
	}
	for name, src := range cfg.Sources {
		u, err := url.Parse(src.URL)
		if !valid(name) || err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, fmt.Errorf("invalid source name or URL for %q", name)
		}
		if src.Type != "cctv" && src.Type != "xmltv" {
			return nil, fmt.Errorf("unknown type %q for source %q", src.Type, name)
		}
	}
	channels := make(map[string]Channel)
	used := make(map[Feed]string)
	for _, ch := range cfg.Channels {
		if _, exists := channels[ch.ID]; !valid(ch.ID) || !valid(ch.Name) || exists {
			return nil, fmt.Errorf("invalid or duplicate channel %q (%s)", ch.ID, ch.Name)
		}
		if ch.Group != "" && !valid(ch.Group) {
			return nil, fmt.Errorf("%s: invalid group %q", ch.ID, ch.Group)
		}
		if ch.Schedule != "" && ch.Feeds != nil {
			return nil, fmt.Errorf("%s: schedule and feeds cannot be used together", ch.ID)
		}
		channels[ch.ID] = ch
		seen := make(map[string]bool)
		for _, feed := range ch.Feeds {
			src, ok := cfg.Sources[feed.Source]
			if !ok || !valid(feed.ID) || (src.Type == "cctv" && !cctvID.MatchString(feed.ID)) {
				return nil, fmt.Errorf("%s: invalid mapping %q / %q", ch.ID, feed.Source, feed.ID)
			}
			if seen[feed.Source] {
				return nil, fmt.Errorf("%s: duplicate source %q", ch.ID, feed.Source)
			}
			if other, found := used[feed]; found {
				return nil, fmt.Errorf("%s and %s both use %s / %s", ch.ID, other, feed.Source, feed.ID)
			}
			seen[feed.Source], used[feed] = true, ch.ID
		}
	}
	// Resolve after indexing so a simulcast can precede its original channel.
	for _, ch := range cfg.Channels {
		if ch.Schedule == "" {
			continue
		}
		if target, ok := channels[ch.Schedule]; !ok || target.Schedule != "" {
			return nil, fmt.Errorf("%s: schedule %q must reference a channel without a schedule alias", ch.ID, ch.Schedule)
		}
	}
	return &cfg, nil
}

func valid(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\r\n\x00")
}

func (cfg *Config) Mapping(source string) map[string]string {
	mapping := make(map[string]string)
	for _, ch := range cfg.Channels {
		for _, feed := range ch.Feeds {
			if feed.Source == source {
				mapping[feed.ID] = ch.ID
			}
		}
	}
	return mapping
}

// Lower numbers are more reliable. Retired sources sort last.
func (cfg *Config) Priority(channel, source string) int {
	for _, ch := range cfg.Channels {
		if ch.ID == channel {
			for i, feed := range ch.Feeds {
				if feed.Source == source {
					return i
				}
			}
			break
		}
	}
	return len(cfg.Sources) + 1
}
