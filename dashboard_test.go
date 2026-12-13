package emotecount

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDashboardClosedBordersAndAlignedColumns(t *testing.T) {
	d := Dashboard{Tagline: "an actual chat quotation with a little substance to it"}
	r := Report{Config: testConfig(), Stream: Stream{ID: 1, StartedAt: time.Date(2026, 10, 29, 0, 21, 46, 0, time.UTC)}, GeneratedAt: time.Now(), Chatters: []Chatter{{7, "alice", 5, 9}}, Rows: []Row{{Emote{"kick", "1", "test"}, 9, 5}}}
	frame := d.Frame(r)
	for _, line := range strings.Split(frame, "\r\n") {
		plain := stripANSI(line)
		if strings.Contains(plain, "image-bottom-must-survive") || strings.Contains(plain, "chatter10") {
			if ansiWidth(plain) != 80 {
				t.Fatalf("right edge does not align with box: %q", plain)
			}
		}
		if strings.HasPrefix(plain, "  │") || strings.HasPrefix(plain, "  ┌") || strings.HasPrefix(plain, "  ├") || strings.HasPrefix(plain, "  └") {
			if got := len([]rune(plain)); got != 80 {
				t.Fatalf("box width %d: %q", got, plain)
			}
			last := []rune(plain)[79]
			if !strings.ContainsRune("│┐┤┘", last) {
				t.Fatalf("missing right border: %q", plain)
			}
		}
	}
	if !strings.Contains(frame, "00:21:46 UTC") || strings.Contains(frame, "live chat telemetry") {
		t.Fatal("incorrect time or branding")
	}
	if len(gothicBanner()) == 0 {
		t.Fatal("no gothic banner")
	}
}

func TestDashboardFooterCenteredUnderContent(t *testing.T) {
	for _, columns := range []int{80, 100, 160} {
		for _, height := range []int{37, 40, 60} {
			for _, storage := range []string{"journal"} {
				for _, loaded := range []bool{false, true} {
					d := Dashboard{Width: columns, Height: height}
					r := Report{Config: testConfig(), GeneratedAt: time.Now(), Persistence: storage, HistoryBoundaryReached: loaded, Emotes: 12, HashVerifiedEmotes: 12, Messages: 6}
					frame := terminalCSI.ReplaceAllString(d.Frame(r), "")
					lines := strings.Split(strings.TrimSuffix(frame, "\r\n"), "\r\n")
					footer := lines[len(lines)-1]
					text := strings.TrimLeft(footer, " ")
					left := len(footer) - len(text) - 2 // Dashboard begins after its two-column margin.
					right := 78 - left - ansiWidth(text)
					if !strings.Contains(text, "UTC") || left < 0 || right < left || right-left > 1 {
						t.Fatalf("footer off center at %dx%d, storage=%s, loaded=%t: left=%d right=%d %q", columns, height, storage, loaded, left, right, footer)
					}
				}
			}
		}
	}
}
func TestFullStreamIsDefault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"id":42,"user_id":7,"chatroom":{"id":99},"livestream":{"id":123,"is_live":true,"start_time":"2026-10-29 00:21:46","created_at":"2026-10-29 00:21:49"}}`)
	}))
	defer server.Close()
	api := NewAPI()
	api.KickBase = server.URL
	cfg, e := api.ResolveConfig(context.Background(), Config{Channel: "examplechannel"})
	if e != nil || cfg.Since.Format(time.RFC3339) != "2026-10-29T00:21:46Z" || cfg.Timezone != "UTC" {
		t.Fatal(cfg, e)
	}
	cfg.Since = cfg.Since.Add(time.Minute)
	again, e := api.ResolveConfig(context.Background(), cfg)
	if e != nil || !again.Since.Equal(cfg.Since) {
		t.Fatal("explicit override changed", again, e)
	}
}

func TestDashboardPreservesImageAndTenChatters(t *testing.T) {
	d := Dashboard{Width: 100, Height: 40, Tagline: "an actual chat quotation with a little substance to it"}
	r := Report{Config: testConfig(), GeneratedAt: time.Now()}
	for i := range 10 {
		r.Chatters = append(r.Chatters, Chatter{ID: int64(i + 1), Username: fmt.Sprintf("chatter%02d", i+1), Emotes: int64(100 - i)})
	}
	d.picture = strings.Repeat("image-row\n", 9) + "image-bottom-must-survive\n"
	r.Rows = []Row{{Emote{"kick", "1", "test"}, 10, 1}}
	frame := d.Frame(r)
	if !strings.Contains(frame, "image-bottom-must-survive") || !strings.Contains(frame, "chatter10") {
		t.Fatal("image or tenth chatter cropped")
	}
	if lines := strings.Count(frame, "\r\n"); lines >= 40 {
		t.Fatalf("compact dashboard overflows: %d", lines)
	}
	var kickColumn int
	for _, line := range strings.Split(frame, "\r\n") {
		plain := stripANSI(line)
		if i := strings.Index(plain, "kick + 7tv"); i >= 0 {
			kickColumn = len([]rune(plain[:i]))
		}
	}
	if kickColumn+ansiWidth("kick + 7tv") != 77 {
		t.Fatalf("platform label not aligned with right inset: %d", kickColumn)
	}
	for _, s := range gothicBanner() {
		if strings.Contains(s, "\x1b[48;") {
			t.Fatal("banner paints terminal background")
		}
	}
	if fireBar(10, 1) == fireBar(10, 2) || ansiWidth(fireBar(10, 1)) != 10 {
		t.Fatal("fire animation is static or changes bar width")
	}
	if strings.Count(stripANSI(holoBar(10, 1)), "▀") != 10 {
		t.Fatal("holographic bar does not touch the flames above")
	}
}

func TestDashboardRetriesFailedPreview(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	d := Dashboard{Images: true, Client: &http.Client{Transport: previewTransport{pngData.Bytes()}}}
	r := Report{Rows: []Row{{Emote: Emote{Provider: "kick", ID: "1"}}}}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			d.mu.Lock()
			loading := d.loading
			d.mu.Unlock()
			if !loading {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("preview download did not finish")
	}
	// First request fails; the same leader must retry after a bounded cooldown.
	d.Client.Transport = previewTransport{nil}
	d.loadPicture(context.Background(), r)
	wait()
	d.mu.Lock()
	if d.picture != "" || d.pictureRetry.IsZero() {
		t.Fatal("failed preview was cached as successful")
	}
	d.pictureRetry = time.Now().Add(-time.Second)
	d.mu.Unlock()
	d.Client.Transport = previewTransport{pngData.Bytes()}
	d.loadPicture(context.Background(), r)
	wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.picture == "" {
		t.Fatal("same leader did not retry after failure")
	}
}

type previewTransport struct{ image []byte }

func (p previewTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	status := http.StatusOK
	if p.image == nil {
		status = http.StatusServiceUnavailable
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(p.image)), Header: make(http.Header), Request: req}, nil
}
