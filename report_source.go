package emotecount

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// ReadLatestReport keeps the last valid snapshot across missing or partially
// replaced files and selects finalized exports over older live snapshots.
func ReadLatestReport(dir string, latest Report) Report {
	for _, name := range []string{"live.json", "summary.json"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var report Report
		if json.Unmarshal(b, &report) == nil && report.Config.Channel != "" &&
			(latest.Config.Channel == "" || report.GeneratedAt.After(latest.GeneratedAt)) {
			latest = report
		}
	}
	return latest
}
