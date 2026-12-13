package emotecount

import (
	"regexp"
	"strings"
	"testing"
)

var terminalCSI = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")

func TestMetricsUseEqualWidthCells(t *testing.T) {
	d := Dashboard{Width: 100, Height: 60}
	r := Report{Config: testConfig(), Emotes: 123, Messages: 4567, Chatters: []Chatter{{ID: 1}}}
	frame := terminalCSI.ReplaceAllString(d.Frame(r), "")
	lines := strings.Split(frame, "\r\n")
	for i, line := range lines {
		if !strings.Contains(line, "emote occurrences") {
			continue
		}
		labels := []string{"emote occurrences", "unique chatters", "chat messages"}
		values := []string{"123", "1", "4,567"}
		for col, label := range labels {
			start := 3 + 76*col/3
			width := 76*(col+1)/3 - 76*col/3
			for row, text := range []string{values[col], label} {
				content := []rune(lines[i-1+row])
				cell := strings.TrimSpace(string(content[start : start+width]))
				if cell != text {
					t.Fatalf("cell %d row %d: got %q want %q", col, row, cell, text)
				}
				if string(content[start:start+(width-ansiWidth(text))/2]) != strings.Repeat(" ", (width-ansiWidth(text))/2) {
					t.Fatal("cell is not centered")
				}
			}
		}
		return
	}
	t.Fatal("metrics missing")
}
