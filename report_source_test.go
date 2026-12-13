package emotecount

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadLatestReportFinalAndInterruptedWrites(t *testing.T) {
	dir := t.TempDir()
	running := Report{Config: testConfig(), Status: "running", GeneratedAt: time.Now().UTC()}
	final := running
	final.Status, final.Messages, final.GeneratedAt = "final", 42, running.GeneratedAt.Add(time.Second)
	if err := writeJSON(filepath.Join(dir, "live.json"), running); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dir, "summary.json"), final); err != nil {
		t.Fatal(err)
	}
	latest := ReadLatestReport(dir, Report{})
	if latest.Status != "final" || latest.Messages != 42 {
		t.Fatal(latest)
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ReadLatestReport(dir, latest); got.Status != "final" {
		t.Fatal("regressed to stale live snapshot", got)
	}
	if got := ReadLatestReport(dir, Report{}); got.Status != "running" {
		t.Fatal("no fallback for invalid summary", got)
	}
}
