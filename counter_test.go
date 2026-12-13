package emotecount

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{Channel: "examplechannel", Since: time.Date(2026, 10, 29, 0, 20, 0, 0, time.UTC), Timezone: "Europe/Berlin", SevenTV: true}
}
func testSession(t *testing.T) *Session {
	t.Helper()
	s, e := Open(t.TempDir(), testConfig())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
func message(id, content, at string) Message {
	return Message{ID: id, Content: content, CreatedAt: at, Type: "message", ChatID: 42, Sender: Sender{ID: 7, Username: "tester"}}
}

func TestOccurrences(t *testing.T) {
	cat := Catalog{"OMEGALUL": {"7tv", "a", "OMEGALUL"}, "alias": {"7tv", "a", "alias"}, "Kappa": {"7tv", "b", "Kappa"}}
	got := Count("[emote:12:Kappa][emote:12:Kappa] OMEGALUL alias omegalul OMEGALUL! Kappa xKappa https://x/OMEGALUL", cat)
	want := []Occurrence{{Emote{"7tv", "a", "OMEGALUL"}, 2}, {Emote{"7tv", "b", "Kappa"}, 1}, {Emote{"kick", "12", "Kappa"}, 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if len(Count("[emote:not-id:name] plain 🙂", cat)) != 0 {
		t.Fatal("counted invalid native token or Unicode emoji")
	}
}
func TestLocalTimeAndChannel(t *testing.T) {
	now := time.Date(2026, 10, 29, 23, 45, 0, 0, time.UTC)
	got, e := ParseSince("01:20", "Europe/Berlin", now)
	if e != nil || got.Format(time.RFC3339) != "2026-10-30T01:20:00+01:00" {
		t.Fatal(got, e)
	}
	got, e = ParseSince("2026-07-10 01:20", "Europe/Berlin", now)
	if e != nil || got.UTC().Hour() != 23 {
		t.Fatal(got, e)
	}
	for _, s := range []string{"examplechannel", "https://kick.com/popout/examplechannel/chat", "https://kick.com/examplechannel/videos/uuid"} {
		if slug, e := ChannelSlug(s); e != nil || slug != "examplechannel" {
			t.Fatal(slug, e)
		}
	}
	for _, s := range []string{"", "../bad", "https://evil.test/examplechannel"} {
		if _, e := ChannelSlug(s); e == nil {
			t.Fatal("accepted", s)
		}
	}
	if _, e = ParseSince("25:99", "Europe/Berlin", now); e == nil {
		t.Fatal("accepted invalid time")
	}
}
func TestConcurrentDedupeAndResume(t *testing.T) {
	dir := t.TempDir()
	s, e := Open(dir, testConfig())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Open(dir, testConfig()); e == nil {
		t.Fatal("two local owners")
	}
	m := message("one", "[emote:12:Wow] [emote:12:Wow]", "2026-10-29T00:20:00Z")
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if e := s.Accept(m, "history", "v1", nil); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	r := s.Snapshot("running")
	if r.Emotes != 2 || r.Messages != 1 || len(r.Chatters) != 1 || r.Chatters[0].Emotes != 2 {
		t.Fatalf("recount: %+v", r)
	}
	if e = s.Export("running"); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = Open(dir, testConfig())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.Accept(m, "websocket", "new-catalog", Catalog{"Wow": {"7tv", "different", "Wow"}}); e != nil {
		t.Fatal(e)
	}
	if r = s.Snapshot("running"); r.Messages != 1 || r.Emotes != 2 {
		t.Fatalf("recount after restart: %+v", r)
	}
	changed := testConfig()
	changed.Channel = "other"
	if _, e = Open(t.TempDir(), Config{}); e == nil {
		t.Fatal("empty config")
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(dir, changed); e == nil {
		t.Fatal("reused session with changed config")
	}
}
func TestTimestampAndAuthorEnrichment(t *testing.T) {
	s := testSession(t)
	m := message("one", "[emote:12:Wow]", "2026-10-29T00:20:01Z")
	m.Sender = Sender{}
	if e := s.Accept(m, "history", "", nil); e != nil {
		t.Fatal(e)
	}
	m.CreatedAt = "2026-10-29T00:20:00+00:00"
	m.Sender = Sender{7, "alice"}
	if e := s.Accept(m, "websocket", "", nil); e != nil {
		t.Fatal(e)
	}
	m.CreatedAt = "2026-10-29T00:20:01Z"
	if e := s.Accept(m, "history", "", nil); e != nil {
		t.Fatal(e)
	}
	r := s.Snapshot("running")
	if r.Messages != 1 || r.UnknownAuthors != 0 || len(r.Chatters) != 1 || s.seen["one"].Message.CreatedAt != "2026-10-29T00:20:00+00:00" || len(r.Warnings) == 0 {
		t.Fatal(r)
	}
	m.Content = "changed"
	if s.Accept(m, "history", "", nil) == nil {
		t.Fatal("accepted conflicting content")
	}
}
func TestIntervalAndReply(t *testing.T) {
	s := testSession(t)
	s.stream = Stream{ID: 1, EndedAt: s.config.Since.Add(time.Minute)}
	for _, m := range []Message{message("before", "[emote:1:A]", "2026-10-29T00:19:59Z"), message("start", "[emote:1:A]", "2026-10-29T00:20:00Z"), message("end", "[emote:1:A]", "2026-10-29T00:21:00Z"), message("after", "[emote:1:A]", "2026-10-29T00:21:01Z")} {
		if e := s.Accept(m, "history", "", nil); e != nil {
			t.Fatal(e)
		}
	}
	raw := `{"id":"reply","type":"reply","content":"[emote:1:A]","created_at":"2026-10-29T00:20:30Z","metadata":"{\"original_message\":{\"content\":\"[emote:1:A][emote:1:A]\"}}"}`
	var m Message
	if e := json.Unmarshal([]byte(raw), &m); e != nil {
		t.Fatal(e)
	}
	if e := s.Accept(m, "history", "", nil); e != nil {
		t.Fatal(e)
	}
	r := s.Snapshot("running")
	if r.Emotes != 3 || r.Messages != 3 || r.UnknownAuthors != 1 {
		t.Fatal(r)
	}
}
func TestTruncatedJournal(t *testing.T) {
	dir := t.TempDir()
	s, e := Open(dir, testConfig())
	if e != nil {
		t.Fatal(e)
	}
	m := message("ok", "[emote:1:A]", "2026-10-29T00:20:10Z")
	if e = s.Accept(m, "history", "", nil); e != nil {
		t.Fatal(e)
	}
	s.Close()
	f, e := os.OpenFile(filepath.Join(dir, "messages.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	_, _ = f.WriteString(`{"message":`)
	f.Close()
	s, e = Open(dir, testConfig())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.Snapshot("stopped").Emotes != 1 {
		t.Fatal("recovery lost message")
	}
	if e = s.Accept(message("second", "[emote:1:A]", "2026-10-29T00:20:11Z"), "history", "", nil); e != nil {
		t.Fatal(e)
	}
}
func TestAtomicExports(t *testing.T) {
	s := testSession(t)
	if e := s.Accept(message("one", "[emote:1:=evil]", "2026-10-29T00:20:10Z"), "history", "", nil); e != nil {
		t.Fatal(e)
	}
	if e := s.Export("running"); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(s.dir, "export.zip"))
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		r, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		files[f.Name], e = io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
	}
	var report Report
	if e = json.Unmarshal(files["summary.json"], &report); e != nil {
		t.Fatal(e)
	}
	rows, e := csv.NewReader(bytes.NewReader(files["emotes.csv"])).ReadAll()
	if e != nil || rows[1][2] != "'=evil" || rows[1][3] != "1" || report.Emotes != 1 {
		t.Fatal(rows, e, report.Emotes)
	}
	if _, e = png.Decode(bytes.NewReader(files["emotes.png"])); e != nil {
		t.Fatal(e)
	}
	if len(files) != 4 {
		t.Fatal(files)
	}
	if e = s.Export("stopped"); e != nil {
		t.Fatal("atomic replacement failed", e)
	}
}
func TestStreamEnd(t *testing.T) {
	l := Live{ID: 123, StartTime: "2026-10-29 00:21:46", Duration: 7057000}
	s, e := l.stream()
	if e != nil || s.EndedAt.Sub(s.StartedAt) != 7057*time.Second || s.EndSource != "api_duration_ms" {
		t.Fatal(s, e)
	}
	l.IsLive = true
	s, e = l.stream()
	if e != nil || !s.EndedAt.IsZero() {
		t.Fatal(s, e)
	}
	l.EndedAt = "2026-10-29T01:00:00Z"
	s, e = l.stream()
	if e != nil || s.EndSource != "api_end_timestamp" {
		t.Fatal(s, e)
	}
	l.EndedAt = "2026-10-28T00:00:00Z"
	if _, e = l.stream(); e == nil {
		t.Fatal("accepted end before start")
	}
}
func TestHistoryOpaqueCursorAndOverlap(t *testing.T) {
	s := testSession(t)
	var cursors []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		cursor := q.URL.Query().Get("cursor")
		cursors = append(cursors, cursor)
		if q.Header.Get("Accept") != "application/json" {
			t.Error("missing accept")
		}
		var messages []Message
		next := "opaque/+=="
		if cursor == "" {
			messages = []Message{message("a", "[emote:1:A]", "2026-10-29T00:20:30Z"), message("b", "[emote:1:A]", "2026-10-29T00:20:30Z")}
		} else if cursor == next {
			messages = []Message{message("b", "[emote:1:A]", "2026-10-29T00:20:30Z"), message("c", "[emote:1:A]", "2026-10-29T00:20:00Z")}
			next = ""
		} else {
			t.Error("wrong cursor", cursor)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"messages": messages, "cursor": next}})
	}))
	defer server.Close()
	r := NewRunner()
	r.API.KickBase = server.URL
	if e := r.backfill(context.Background(), s, 42, nil, "", true); e != nil {
		t.Fatal(e)
	}
	if got := s.Snapshot("running"); got.Emotes != 3 || !got.HistoryBoundaryReached {
		t.Fatal(got)
	}
	if len(cursors) != 2 || cursors[1] != "opaque/+==" {
		t.Fatal(cursors)
	}
	if e := r.backfill(context.Background(), s, 42, nil, "", false); e != nil {
		t.Fatal(e)
	}
	if s.Snapshot("running").Emotes != 3 {
		t.Fatal("history replay recounted")
	}
}
func TestHistoryRejectsMalformedAndRepeatingCursor(t *testing.T) {
	for _, mode := range []string{"repeat", "invalid", "channel", "status"} {
		t.Run(mode, func(t *testing.T) {
			s := testSession(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				if mode == "status" {
					w.WriteHeader(503)
					return
				}
				m := message("a", "hello", "2026-10-29T00:20:30Z")
				if mode == "invalid" {
					m.ID = ""
				}
				if mode == "channel" {
					m.ChatID = 99
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"messages": []Message{m}, "cursor": "same"}})
			}))
			defer server.Close()
			r := NewRunner()
			r.API.KickBase = server.URL
			if e := r.backfill(context.Background(), s, 42, nil, "", true); e == nil {
				t.Fatal("accepted bad history")
			}
		})
	}
}
func TestCatalogUsesChannelAliases(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		set := `{"id":"global","emotes":[{"id":"g","name":"alias"},{"id":"g2","name":"global"}]}`
		if strings.Contains(q.URL.Path, "/users/") {
			set = `{"emote_set":{"id":"channel","emotes":[{"id":"c","name":"alias"}]}}`
		}
		fmt.Fprint(w, set)
	}))
	defer server.Close()
	api := NewAPI()
	api.SevenTVBase = server.URL
	c, v, e := api.catalog(context.Background(), testConfig(), 52812)
	if e != nil || c["alias"].ID != "c" || c["global"].ID != "g2" || v == "" {
		t.Fatal(c, v, e)
	}
}
func TestTerminalImageAndEscaping(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	im.Set(0, 0, color.RGBA{255, 0, 0, 255})
	im.Set(0, 1, color.RGBA{0, 0, 255, 255})
	s := BlockImage(im, 2, 1)
	if !strings.Contains(s, "38;2;255;0;0m") || !strings.Contains(s, "48;2;0;0;255m") {
		t.Fatal(s)
	}
	if got := safeTerminal("alice\x1b\r\n", 8); got != "alice" {
		t.Fatal(got)
	}
	d := Dashboard{}
	r := Report{Config: testConfig(), Chatters: []Chatter{{7, "alice\x1b", 3, 4}}, Rows: []Row{{Emote{"7tv", "a", "OMEGALUL"}, 4, 3}}, Emotes: 4, Messages: 3}
	frame := d.Frame(r)
	for _, want := range []string{"chatter leaderboard", "OMEGALUL", "alice", "hashes"} {
		if !strings.Contains(frame, want) {
			t.Fatal("missing", want)
		}
	}
}
