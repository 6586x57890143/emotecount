package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	ec "github.com/6586x57890143/emotecount"
)

func TestResumeSavedConfigAndRejectOverrides(t *testing.T) {
	dir := t.TempDir()
	saved := ec.Config{Channel: "example", Since: time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC), Timezone: "Europe/Berlin", SevenTV: false, SevenTVSet: "saved-set", VOD: "saved-vod"}
	b, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	defaults := ec.Config{Timezone: "UTC", SevenTV: true}
	got, resumed, err := resumeConfig(dir, defaults, nil)
	if err != nil || !resumed || got != saved {
		t.Fatal(got, resumed, err)
	}
	s, err := ec.Open(dir, got)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	for _, flag := range []string{"channel", "timezone", "seven-tv", "seven-tv-set", "vod"} {
		override := ec.Config{Channel: "different", Timezone: "UTC", SevenTV: true, SevenTVSet: "other", VOD: "other"}
		got, _, err = resumeConfig(dir, override, map[string]bool{flag: true})
		if err != nil {
			t.Fatal(err)
		}
		if s, err = ec.Open(dir, got); err == nil {
			s.Close()
			t.Fatalf("accepted incompatible --%s", flag)
		}
	}
}

func TestResumeNewAndCorruptDirectory(t *testing.T) {
	dir := t.TempDir()
	if _, resumed, err := resumeConfig(dir, ec.Config{}, nil); err != nil || resumed {
		t.Fatal(resumed, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resumeConfig(dir, ec.Config{}, nil); err == nil {
		t.Fatal("ignored corrupt saved config")
	}
}
