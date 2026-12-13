package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ec "github.com/6586x57890143/emotecount"
)

func TestCommandValidation(t *testing.T) {
	for _, args := range [][]string{{"unknown"}, {"watch"}, {"watch", "--channel", "../bad"}, {"watch", "--channel", "example", "extra"}, {"dashboard"}, {"export"}, {"status"}} {
		if err := runArgs(context.Background(), args); err == nil {
			t.Fatalf("accepted invalid args: %v", args)
		}
	}
}

func TestExportCommandAndResumeBeforeNetwork(t *testing.T) {
	dir := t.TempDir()
	cfg := ec.Config{Channel: "example", Since: time.Now().UTC().Add(-time.Hour), Timezone: "UTC"}
	s, err := ec.Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Accept(ec.Message{ID: "one", Content: "[emote:1:Hi]", CreatedAt: cfg.Since.Format(time.RFC3339Nano)}, "history", "native-only", nil); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err = runArgs(context.Background(), []string{"export", "--out", dir}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"summary.json", "emotes.csv", "chatters.csv", "emotes.png", "export.zip"} {
		if _, err = os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report ec.Report
	if err = json.Unmarshal(b, &report); err != nil || report.Emotes != 1 || report.Status != "stopped" {
		t.Fatal(report, err)
	}
	// Lock the saved session. Resume must reach the local lock before trying to
	// resolve a live stream, even with --wait and no --channel or --since.
	s, err = ec.Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = runArgs(context.Background(), []string{"watch", "--out", dir, "--wait", "--plain"})
	if err == nil || !strings.Contains(err.Error(), "already being recorded") {
		t.Fatal("resume did not use local session first", err)
	}
}
