package main

import (
	"os"
	"path/filepath"
	"testing"

	"epg-go/internal/config"
)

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
