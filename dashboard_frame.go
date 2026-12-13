package emotecount

import (
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/width"
)

// UnifrakturMaguntia is distributed under the SIL Open Font License, included
// alongside the embedded font in assets/OFL.txt.
//
//go:embed assets/UnifrakturMaguntia-Book.ttf
var gothicFont []byte
var bannerOnce sync.Once
var bannerLines []string
var smallBannerLines []string

func gothicBanner() []string {
	bannerOnce.Do(func() {
		ttf, e := opentype.Parse(gothicFont)
		if e != nil {
			bannerLines = []string{"𝖈𝖔𝖚𝖓𝖙𝖆𝖗𝖉"}
			return
		}
		face, e := opentype.NewFace(ttf, &opentype.FaceOptions{Size: 96, DPI: 72, Hinting: font.HintingNone})
		if e != nil {
			return
		}
		defer face.Close()
		bounds, _ := font.BoundString(face, "countard")
		rect := image.Rect(0, 0, (bounds.Max.X-bounds.Min.X).Ceil()+6, (bounds.Max.Y-bounds.Min.Y).Ceil()+4)
		im := image.NewRGBA(rect)
		d := font.Drawer{Dst: im, Src: image.NewUniform(color.White), Face: face, Dot: fixed.P(3-bounds.Min.X.Floor(), 2-bounds.Min.Y.Floor())}
		d.DrawString("countard")
		for y := 0; y < rect.Dy(); y++ {
			for x := 0; x < rect.Dx(); x++ {
				a := im.RGBAAt(x, y).A
				ratio := float64(x) / float64(rect.Dx())
				c := color.RGBA{uint8(170 + 65*ratio), uint8(214 - 45*ratio), 245, a}
				c.R = uint8(uint32(c.R) * uint32(a) / 255)
				c.G = uint8(uint32(c.G) * uint32(a) / 255)
				c.B = uint8(uint32(c.B) * uint32(a) / 255)
				im.SetRGBA(x, y, c)
			}
		}
		bannerLines = strings.Split(strings.TrimSuffix(StencilImage(im, 68, 8), "\n"), "\n")
		smallBannerLines = strings.Split(strings.TrimSuffix(StencilImage(im, 68, 4), "\n"), "\n")
	})
	return bannerLines
}

// WordmarkLines returns the bundled terminal wordmark for command menus.
func WordmarkLines() []string { return append([]string(nil), gothicBanner()...) }

func (d *Dashboard) Frame(r Report) string {
	const reset = "\x1b[0m"
	const mint = "\x1b[38;2;83;231;181m"
	const dim = "\x1b[38;2;136;155;176m"
	const ink = "\x1b[38;2;229;237;247m"
	const lilac = "\x1b[38;2;187;151;255m"
	const steel = "\x1b[38;2;164;178;210m"
	const inner = 76
	const leftWidth = 47
	const margin = "  "
	if (d.Width > 0 && d.Width < 80) || (d.Height > 0 && d.Height < 37) {
		return "\x1b[38;2;187;151;255mcountard\x1b[0m\r\n\r\nresize to at least 80 columns × 37 rows for the full dashboard.\r\ncollection continues in the background.\r\n"
	}
	compact := d.Height > 0 && d.Height < 49
	var b strings.Builder
	line := func(s string) { b.WriteString(s + reset + "\x1b[K\r\n") }
	boxContent := func(s string) { line(margin + dim + "│" + padANSI(s, inner) + dim + "│") }
	box := func(s string) { boxContent("  " + s) }
	metrics := func(parts ...string) {
		var row strings.Builder
		for i, part := range parts {
			width := inner*(i+1)/len(parts) - inner*i/len(parts)
			row.WriteString(padANSI(centerText(part, width), width))
		}
		boxContent(row.String())
	}
	rule := func(l, r string) {
		shade := steel
		if l == "└" {
			shade = dim
		}
		line(margin + shade + l + strings.Repeat("─", 8) + dim + strings.Repeat("─", inner-16) + shade + strings.Repeat("─", 8) + r)
	}
	banner := gothicBanner()
	if compact {
		banner = smallBannerLines
	}
	if d.Height > 0 && d.Height < 40 {
		banner = []string{steel + "countard"}
	}
	for row, s := range banner {
		line(margin + centerText(shimmerBanner(s, row, time.Now().UnixMilli()), inner+2))
	}
	tag := d.Tagline
	if tag == "" {
		tag = ""
	}
	quoteLines := wrapQuote(tag, 74)
	for i := range 2 {
		q := ""
		if i < len(quoteLines) {
			q = quoteLines[i]
		}
		line(margin + dim + centerText(q, inner+2))
	}
	if !compact {
		line("")
	}
	rule("┌", "┐")
	state := "● live"
	stateColor := mint
	if r.Status == "final" {
		state = "◆ ended"
		stateColor = "\x1b[38;2;255;214;112m"
	} else if r.Status == "stopped" {
		state = "◇ saved"
		stateColor = lilac
	}
	box(padANSI(stateColor+state+dim+" / "+ink+safeTerminal(r.Config.Channel, 24), inner-4-ansiWidth("kick + 7tv")) + dim + "kick + 7tv")
	started := "resolving stream start"
	if !r.Stream.StartedAt.IsZero() {
		started = "stream began " + r.Stream.StartedAt.UTC().Format("02 Jan 2006 · 15:04:05 UTC")
	}
	box(dim + started)
	rule("├", "┤")
	metrics(mint+number(r.Emotes), lilac+number(int64(len(r.Chatters))), ink+number(r.Messages))
	metrics(dim+"emote occurrences", dim+"unique chatters", dim+"chat messages")
	rule("└", "┘")
	if !compact {
		line("")
	}
	phase := time.Now().UnixMilli() / 125
	line(margin + padANSI(ink+"most spammed", 35) + fireBar(10, phase) + "     " + padLeftANSI(ink+"leading emote", 28))
	d.mu.Lock()
	picture := d.picture
	d.mu.Unlock()
	imageLines := strings.Split(strings.TrimSuffix(picture, "\n"), "\n")
	for i := range max(10, len(imageLines)) {
		left := ""
		if i < min(10, len(r.Rows)) {
			v := r.Rows[i]
			blocks := max(1, int(float64(v.Count)/float64(max(int64(1), r.Rows[0].Count))*10))
			bar := mint + strings.Repeat("━", blocks) + dim + strings.Repeat("─", 10-blocks)
			if i == 0 {
				bar = holoBar(10, phase)
			}
			name := safeTerminal(v.Name, 23)
			left = dim + fmt.Sprintf("%2d ", i+1) + padANSI(ink+name, 23) + " " + padLeftANSI(mint+number(v.Count), 7) + " " + bar
		}
		right := ""
		if i < len(imageLines) {
			right = imageLines[i]
		}
		if i == 0 && picture == "" {
			right = dim + "loading emote image…"
		}
		line(margin + padANSI(left, leftWidth) + "   " + padLeftANSI(right, 28))
	}
	if len(r.Rows) > 0 {
		line(margin + strings.Repeat(" ", leftWidth+3) + dim + padLeftANSI(safeTerminal(r.Rows[0].Name, 26), 28))
	}
	if !compact {
		line("")
	}
	line(margin + padANSI(ink+"chatter leaderboard", 57) + " " + padLeftANSI(dim+"emotes", 9) + " " + padLeftANSI(dim+"messages", 10))
	for i, c := range r.Chatters[:min(10, len(r.Chatters))] {
		name := c.Username
		if name == "" {
			name = strconv.FormatInt(c.ID, 10)
		}
		label := dim + fmt.Sprintf("%2d  ", i+1) + ink + safeTerminal(name, 35)
		emoteTotal := lilac + number(c.Emotes)
		if i == 0 {
			emoteTotal = sparklingGold(number(c.Emotes), phase)
		}
		line(margin + padANSI(label, 57) + " " + padLeftANSI(emoteTotal, 9) + " " + padLeftANSI(dim+number(c.Messages), 10))
	}
	if !compact {
		line("")
	}
	history := "↑ backfill"
	if r.HistoryBoundaryReached {
		history = "history loaded"
	}
	hashes := "hashes —"
	if r.Emotes > 0 {
		hashes = mint + "✓ hashes" + dim
		if r.HashVerifiedEmotes != r.Emotes {
			hashes = "! hashes " + number(r.HashVerifiedEmotes) + "/" + number(r.Emotes)
		}
	}
	separator := " " + lilac + "◈" + dim + " "
	line(margin + dim + centerText(strings.Join([]string{
		"◷ " + r.GeneratedAt.UTC().Format("15:04:05 UTC"),
		fmt.Sprintf("%.2f e/msg", float64(r.Emotes)/float64(max(int64(1), r.Messages))),
		hashes, "disk", history,
	}, separator), inner+2))
	return b.String()
}

func sparklingGold(value string, phase int64) string {
	palette := [][3]int{{255, 222, 125}, {255, 246, 190}, {255, 199, 64}, {255, 235, 155}}
	var out strings.Builder
	for i, r := range value {
		c := palette[(i+int(phase/3))%len(palette)]
		fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm%c", c[0], c[1], c[2], r)
	}
	return out.String()
}

func holoBar(width int, phase int64) string {
	var b strings.Builder
	palette := [][3]int{{100, 245, 218}, {122, 219, 255}, {183, 164, 255}, {244, 178, 237}, {202, 252, 255}}
	for x := range width {
		c := palette[(x+int(phase/2))%len(palette)]
		if (x+int(phase))%(width+5) == 0 {
			c = [3]int{255, 255, 255}
		}
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm▀", c[0], c[1], c[2])
	}
	return b.String()
}

var sgr = regexp.MustCompile("\x1b\\[([0-9;]*)m")

func shimmerBanner(line string, row int, millis int64) string {
	beam := float64(millis%12000)/12000*100 - 18 + float64(row)*.7
	column, last := 0, 0
	var out strings.Builder
	for _, m := range sgr.FindAllStringSubmatchIndex(line, -1) {
		out.WriteString(line[last:m[0]])
		column += ansiWidth(line[last:m[0]])
		code := line[m[0]:m[1]]
		parts := strings.Split(line[m[2]:m[3]], ";")
		if len(parts) == 5 && parts[0] == "38" && parts[1] == "2" {
			v := [3]int{}
			ok := true
			for i := range 3 {
				n, e := strconv.Atoi(parts[i+2])
				if e != nil {
					ok = false
				}
				v[i] = n
			}
			if ok {
				strength := math.Max(0, 1-math.Abs(float64(column)-beam)/9) * .18
				for i := range 3 {
					v[i] += int(float64(255-v[i]) * strength)
				}
				code = fmt.Sprintf("\x1b[38;2;%d;%d;%dm", v[0], v[1], v[2])
			}
		}
		out.WriteString(code)
		last = m[1]
	}
	out.WriteString(line[last:])
	return out.String()
}
func fireBar(width int, phase int64) string {
	var b strings.Builder
	levels := []rune("▃▄▅▆▇█")
	for x := range width {
		v := uint64(phase + int64(x*17))
		v ^= v << 13
		v ^= v >> 7
		v ^= v << 17
		level := int(v % uint64(len(levels)))
		green := 70 + level*27
		fmt.Fprintf(&b, "\x1b[38;2;255;%d;%dm%c", green, 8+level*4, levels[level])
	}
	return b.String()
}

// StencilImage draws foreground-only half blocks and spaces: transparent font
// pixels retain the terminal's actual background, including custom themes.
func StencilImage(im image.Image, width, height int) string {
	bounds := im.Bounds()
	if bounds.Empty() || width < 1 || height < 1 {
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
	sample := func(x, y int) (uint32, uint32, uint32, bool) {
		r, g, b, a := im.At(bounds.Min.X+x*bounds.Dx()/w, bounds.Min.Y+y*bounds.Dy()/h).RGBA()
		if a < 16000 {
			return 0, 0, 0, false
		}
		return r * 65535 / a / 257, g * 65535 / a / 257, b * 65535 / a / 257, true
	}
	var out strings.Builder
	for y := 0; y < h; y += 2 {
		for x := 0; x < w; x++ {
			r, g, b, top := sample(x, y)
			r2, g2, b2, bottom := sample(x, min(y+1, h-1))
			switch {
			case top && bottom:
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm█", (r+r2)/2, (g+g2)/2, (b+b2)/2)
			case top:
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm▀", r, g, b)
			case bottom:
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm▄", r2, g2, b2)
			default:
				out.WriteByte(' ')
			}
		}
		out.WriteString("\x1b[0m\n")
	}
	return out.String()
}
func ansiWidth(s string) int {
	n := 0
	for _, r := range stripANSI(s) {
		n += runeCells(r)
	}
	return n
}
func runeCells(r rune) int {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return 0
	}
	k := width.LookupRune(r).Kind()
	if k == width.EastAsianWide || k == width.EastAsianFullwidth {
		return 2
	}
	return 1
}
func stripANSI(s string) string {
	var b strings.Builder
	escape := false
	for _, r := range s {
		if r == 27 {
			escape = true
			continue
		}
		if escape {
			if r == 'm' {
				escape = false
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
func padLeftANSI(s string, n int) string { return strings.Repeat(" ", max(0, n-ansiWidth(s))) + s }
func centerText(s string, n int) string  { return strings.Repeat(" ", max(0, (n-ansiWidth(s))/2)) + s }
