package emotecount

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func (s *Session) Export(status string) error {
	s.exportMu.Lock()
	defer s.exportMu.Unlock()
	r := s.Snapshot(status)
	files, e := ReportFiles(r)
	if e != nil {
		return e
	}
	bundle, e := ZIP(files)
	if e != nil {
		return e
	}
	// The ZIP is one coherent snapshot, replaced in one atomic rename. Loose
	// files are convenient views, each replaced atomically; summary is last.
	if e = atomicWrite(filepath.Join(s.dir, "export.zip"), bundle); e != nil {
		return e
	}
	for _, name := range []string{"emotes.csv", "chatters.csv", "emotes.png", "summary.json"} {
		if e = atomicWrite(filepath.Join(s.dir, name), files[name]); e != nil {
			return e
		}
	}
	return nil
}
func ReportFiles(r Report) (map[string][]byte, error) {
	c, e := CSV(r)
	if e != nil {
		return nil, e
	}
	p, e := PNG(r)
	if e != nil {
		return nil, e
	}
	chat, e := ChattersCSV(r)
	if e != nil {
		return nil, e
	}
	b, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return nil, e
	}
	return map[string][]byte{"emotes.csv": c, "emotes.png": p, "chatters.csv": chat, "summary.json": b}, nil
}
func ZIP(files map[string][]byte) ([]byte, error) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range []string{"emotes.csv", "chatters.csv", "emotes.png", "summary.json"} {
		f, e := w.Create(name)
		if e != nil {
			return nil, e
		}
		if _, e = f.Write(files[name]); e != nil {
			return nil, e
		}
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
func ChattersCSV(r Report) ([]byte, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if e := w.Write([]string{"user_id", "username", "messages", "emote_occurrences"}); e != nil {
		return nil, e
	}
	for _, c := range r.Chatters {
		if e := w.Write([]string{strconv.FormatInt(c.ID, 10), csvSafe(c.Username), strconv.FormatInt(c.Messages, 10), strconv.FormatInt(c.Emotes, 10)}); e != nil {
			return nil, e
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}
func CSV(r Report) ([]byte, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if e := w.Write([]string{"provider", "emote_id", "emote_name", "occurrences", "messages", "channel", "since", "stream_id", "stream_start", "stream_end", "end_source", "status", "coverage"}); e != nil {
		return nil, e
	}
	for _, v := range r.Rows {
		row := []string{v.Provider, v.ID, csvSafe(v.Name), strconv.FormatInt(v.Count, 10), strconv.FormatInt(v.Messages, 10), r.Config.Channel, r.Config.Since.Format("2006-01-02T15:04:05Z07:00"), strconv.FormatInt(r.Stream.ID, 10), r.Stream.StartedAt.Format("2006-01-02T15:04:05Z07:00"), "", r.Stream.EndSource, r.Status, r.Coverage}
		if !r.Stream.EndedAt.IsZero() {
			row[9] = r.Stream.EndedAt.Format("2006-01-02T15:04:05Z07:00")
		}
		if e := w.Write(row); e != nil {
			return nil, e
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}
func csvSafe(v string) string {
	if len(v) > 0 && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// PNG is deliberately offline and deterministic: it needs no image CDN, browser,
// chart server or account. CSV contains all rows; the image shows the top 30.
func PNG(r Report) ([]byte, error) {
	n := min(30, len(r.Rows))
	w, h := 1100, 200+max(1, n)*32+65
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{17, 23, 32, 255}
	fg := color.RGBA{224, 232, 242, 255}
	muted := color.RGBA{158, 174, 192, 255}
	accent := color.RGBA{83, 231, 150, 255}
	draw.Draw(im, im.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	text := func(x, y int, s string, c color.Color) {
		d := font.Drawer{Dst: im, Src: image.NewUniform(c), Face: basicfont.Face7x13, Dot: fixed.P(x, y)}
		d.DrawString(s)
	}
	text(28, 33, "KICK + 7TV EMOTE COUNTS / "+strings.ToUpper(r.Config.Channel), fg)
	loc, err := time.LoadLocation(r.Config.Timezone)
	if err != nil {
		return nil, err
	}
	text(28, 59, "From "+r.Config.Since.In(loc).Format("2006-01-02 15:04:05 MST")+" | status: "+r.Status, muted)
	end := "awaiting API stream end"
	if !r.Stream.EndedAt.IsZero() {
		end = r.Stream.EndedAt.In(loc).Format("2006-01-02 15:04:05 MST") + " (" + r.Stream.EndSource + ")"
	}
	text(28, 82, "Stream end: "+end, muted)
	text(28, 109, fmt.Sprintf("%d emote occurrences | %d messages | stream %d", r.Emotes, r.Messages, r.Stream.ID), fg)
	text(28, 134, "OBSERVED COUNTS - completeness unverified; see summary.json warnings", muted)
	text(28, 159, "EMOTE / PROVIDER                                              OCCURRENCES", muted)
	for i, v := range r.Rows[:n] {
		y := 190 + i*32
		name := v.Name
		if len([]rune(name)) > 39 {
			name = string([]rune(name)[:36]) + "..."
		}
		text(28, y, name+" ["+v.Provider+"]", fg)
		width := 0
		if r.Rows[0].Count > 0 {
			width = int(float64(v.Count) / float64(r.Rows[0].Count) * 530)
		}
		draw.Draw(im, image.Rect(400, y-13, 400+width, y+3), &image.Uniform{accent}, image.Point{}, draw.Src)
		text(955, y, strconv.FormatInt(v.Count, 10), fg)
	}
	if n == 0 {
		text(28, 193, "No emote occurrences in the selected interval.", fg)
	}
	text(28, h-37, "Top 30 shown. Full ranking: emotes.csv. Raw messages and resolved IDs: messages.jsonl.", muted)
	text(28, h-17, "7TV: exact channel/global aliases; personal emotes excluded. Deleted history may be missing.", muted)
	var b bytes.Buffer
	e := png.Encode(&b, im)
	return b.Bytes(), e
}
