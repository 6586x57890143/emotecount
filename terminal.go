package emotecount

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	_ "golang.org/x/image/webp"
)

// Dashboard renders to an alternate screen. The collector runs independently;
// image downloads cannot block capture, persistence or the UI refresh loop.
type Dashboard struct {
	Tagline       string
	quoteID       string
	nextQuote     time.Time
	Width, Height int
	mu            sync.Mutex
	picture       string
	pictureID     string
	pictureRetry  time.Time
	loading       bool
	Client        *http.Client
	Images        bool
}

func TerminalSupported() bool {
	st, e := os.Stdout.Stat()
	return e == nil && st.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb" && os.Getenv("NO_COLOR") == ""
}
func (d *Dashboard) Run(ctx context.Context, w io.Writer, s *Session) {
	d.RunSource(ctx, w, func() Report { return s.Snapshot("live") })
}
func (d *Dashboard) RunSource(ctx context.Context, w io.Writer, source func() Report) {
	enableTerminal()
	fmt.Fprint(w, "\x1b[?1049h\x1b[?25l")
	defer fmt.Fprint(w, "\x1b[0m\x1b[?25h\x1b[?1049l")
	t := time.NewTicker(125 * time.Millisecond)
	defer t.Stop()
	var r Report
	nextData := time.Time{}
	for {
		if time.Now().After(nextData) {
			r = source()
			d.loadPicture(ctx, r)
			nextData = time.Now().Add(time.Second)
		}
		d.Width, d.Height = terminalSize()
		d.rotateQuote(r, time.Now())
		fmt.Fprint(w, "\x1b[H", d.Frame(r), "\x1b[J")
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
func (d *Dashboard) loadPicture(ctx context.Context, r Report) {
	if !d.Images || len(r.Rows) == 0 {
		return
	}
	e := r.Rows[0].Emote
	k := e.Provider + ":" + e.ID
	d.mu.Lock()
	if d.loading || (d.pictureID == k && (d.picture != "" || time.Now().Before(d.pictureRetry))) {
		d.mu.Unlock()
		return
	}
	d.loading = true
	d.pictureID = k
	d.picture = ""
	d.mu.Unlock()
	go func() {
		picture := ""
		defer func() {
			d.mu.Lock()
			d.picture = picture
			d.loading = false
			d.pictureRetry = time.Now().Add(15 * time.Second)
			d.mu.Unlock()
		}()
		u := "https://files.kick.com/emotes/" + e.ID + "/fullsize"
		if e.Provider == "7tv" {
			u = "https://cdn.7tv.app/emote/" + e.ID + "/2x.webp"
		}
		client := d.Client
		if client == nil {
			client = &http.Client{Timeout: 8 * time.Second}
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return
		}
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return
		}
		b = firstWebPFrame(b)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width*cfg.Height > 4_000_000 {
			return
		}
		im, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return
		}
		picture = BlockImage(im, 24, 10)
	}()
}
func number(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
func safeTerminal(s string, n int) string {
	r := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s))
	if ansiWidth(string(r)) > n {
		cells := 0
		end := 0
		for end < len(r) && cells+runeCells(r[end]) <= max(0, n-1) {
			cells += runeCells(r[end])
			end++
		}
		r = append(r[:end], '…')
	}
	return string(r)
}
func padANSI(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-ansiWidth(s)))
}

// BlockImage uses two RGB samples per cell with Unicode upper-half blocks.
// Transparency is composited on the dashboard's dark background.
func BlockImage(im image.Image, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	bounds := im.Bounds()
	if bounds.Empty() {
		return ""
	}
	ratio := float64(bounds.Dx()) / float64(bounds.Dy())
	w, h := width, height*2
	if float64(w)/float64(h) > ratio {
		w = max(1, int(float64(h)*ratio))
	} else {
		h = max(2, int(float64(w)/ratio))
		if h%2 != 0 {
			h++
		}
	}
	var b strings.Builder
	rgb := func(x, y int) (uint32, uint32, uint32) {
		sx := bounds.Min.X + x*bounds.Dx()/w
		sy := bounds.Min.Y + y*bounds.Dy()/h
		r, g, bl, a := im.At(sx, sy).RGBA()
		return (r + 17*(65535-a)/255) / 257, (g + 23*(65535-a)/255) / 257, (bl + 32*(65535-a)/255) / 257
	}
	for y := 0; y < h; y += 2 {
		for x := 0; x < w; x++ {
			r, g, bl := rgb(x, y)
			r2, g2, b2 := rgb(x, min(y+1, h-1))
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", r, g, bl, r2, g2, b2)
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}
