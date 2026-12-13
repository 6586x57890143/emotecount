package emotecount

import (
	"strings"
	"testing"
	"time"
)

func TestOccurrenceHashesPreserveRepeatedEmotes(t *testing.T) {
	e := []Occurrence{{Emote{"kick", "1", "name"}, 2}, {Emote{"7tv", "1", "name"}, 1}}
	rows, err := occurrenceRows("message", e)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Hash] || len(r.Hash) != 64 {
			t.Fatal("reused occurrence hash")
		}
		seen[r.Hash] = true
	}
	again, _ := occurrenceRows("message", e)
	other, _ := occurrenceRows("another-message", e)
	if again[0].Hash != rows[0].Hash || other[0].Hash == rows[0].Hash {
		t.Fatal("unstable or message-independent hash")
	}
	r := Record{Message: message("a", "x", "2026-10-29T00:21:00Z"), Emotes: e, Hashes: []string{"tampered"}}
	if _, err = recordHashes(r); err == nil {
		t.Fatal("accepted incorrect persisted occurrence keys")
	}
}
func TestQuotesAreRealAndRotateEveryFifteenSeconds(t *testing.T) {
	m := message("one", "this is an actual chat message with enough words to make a worthwhile quote", "2026-10-29T00:21:00Z")
	q, ok := quoteFrom(m)
	if !ok || q.Text != m.Content || q.Username != "tester" {
		t.Fatal(q, ok)
	}
	m.ID = "two"
	m.Content = "another fairly long chat message with a different opinion and plenty of actual content"
	q2, ok := quoteFrom(m)
	if !ok {
		t.Fatal("rejected substantive quote")
	}
	r := Report{ChatQuotes: []ChatQuote{q, q2}}
	d := Dashboard{}
	now := time.Now()
	d.rotateQuote(r, now)
	first := d.quoteID
	d.rotateQuote(r, now.Add(14*time.Second))
	if first != d.quoteID {
		t.Fatal("rotated too soon")
	}
	d.rotateQuote(r, now.Add(15*time.Second))
	if first == d.quoteID {
		t.Fatal("did not rotate after fifteen seconds")
	}
	for _, text := range []string{"short", strings.Repeat("a", 80) + " https://example.test", strings.Repeat("a", 50) + " [emote:1:Name]"} {
		m.Content = text
		if _, ok := quoteFrom(m); ok {
			t.Fatal("bad quote selected", text)
		}
	}
	for _, line := range wrapQuote(strings.Repeat("long chat words with some substance ", 8), 74) {
		if ansiWidth(line) > 74 {
			t.Fatal("quote line overflows")
		}
	}
}
