// Package emotecount records Kick chat and produces reproducible emote counts.
package emotecount

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

type Config struct {
	Namespace  string    `json:"namespace,omitempty"`
	Channel    string    `json:"channel"`
	Since      time.Time `json:"since"`
	Timezone   string    `json:"timezone"`
	SevenTV    bool      `json:"seven_tv"`
	SevenTVSet string    `json:"seven_tv_set,omitempty"`
	VOD        string    `json:"vod,omitempty"`
}

// ParseSince resolves a clock time on today's calendar date in the selected zone.
// An explicit RFC3339 time or YYYY-MM-DD HH:MM is preferable for unattended jobs.
func ParseSince(value, zone string, now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	if len(value) == 5 {
		value = now.In(loc).Format("2006-01-02") + " " + value
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", value, loc)
	if err != nil {
		return t, fmt.Errorf("since: use HH:MM, YYYY-MM-DD HH:MM, or RFC3339: %w", err)
	}
	return t, nil
}

func ChannelSlug(value string) (string, error) {
	s := strings.Trim(strings.TrimSpace(value), "/")
	if strings.Contains(s, "://") {
		var err error
		s, err = slugFromURL(s)
		if err != nil {
			return "", err
		}
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`).MatchString(s) {
		return "", errors.New("invalid Kick channel name")
	}
	return strings.ToLower(s), nil
}

type Message struct {
	ID          string `json:"id"`
	Content     string `json:"content"`
	CreatedAt   string `json:"created_at"`
	Type        string `json:"type,omitempty"`
	ChatID      int64  `json:"chat_id,omitempty"`
	ChatroomID  int64  `json:"chatroom_id,omitempty"`
	UserID      int64  `json:"user_id,omitempty"`
	Sender      Sender `json:"sender,omitzero"`
	SenderColor string `json:"sender_color,omitempty"`
}

type Sender struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}
type Chatter struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Messages int64  `json:"messages"`
	Emotes   int64  `json:"emotes"`
}

type Emote struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Name     string `json:"name"`
}
type Occurrence struct {
	Emote
	Count int64 `json:"count"`
}

// Catalog maps exact, case-sensitive 7TV aliases to their IDs. Native Kick tokens
// take precedence. Repeated tokens count repeatedly; reply metadata is excluded.
type Catalog map[string]Emote

var nativeToken = regexp.MustCompile(`\[emote:([0-9]+):([^\[\]\r\n]+)\]`)

func Count(content string, catalog Catalog) []Occurrence {
	counts := map[string]*Occurrence{}
	add := func(e Emote) {
		key := e.Provider + ":" + e.ID
		if counts[key] == nil {
			counts[key] = &Occurrence{Emote: e}
		}
		counts[key].Count++
	}
	plain := nativeToken.ReplaceAllStringFunc(content, func(s string) string {
		m := nativeToken.FindStringSubmatch(s)
		add(Emote{"kick", m[1], m[2]})
		return " "
	})
	for _, token := range strings.Fields(plain) {
		if e, ok := catalog[token]; ok {
			add(e)
		}
	}
	out := make([]Occurrence, 0, len(counts))
	for _, v := range counts {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].ID < out[j].ID
	})
	return out
}

type Record struct {
	Message        Message      `json:"message"`
	CapturedAt     time.Time    `json:"captured_at"`
	Source         string       `json:"source"`
	CatalogVersion string       `json:"catalog_version,omitempty"`
	Emotes         []Occurrence `json:"emotes"`
	Hashes         []string     `json:"occurrence_hashes,omitempty"`
}

type Stream struct {
	ID        int64     `json:"id"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	EndSource string    `json:"end_source,omitempty"`
	VideoUUID string    `json:"video_uuid,omitempty"`
}
type Row struct {
	Emote
	Count    int64 `json:"count"`
	Messages int64 `json:"messages"`
}
type Report struct {
	Config                 Config           `json:"config"`
	Stream                 Stream           `json:"stream"`
	Status                 string           `json:"status"`
	GeneratedAt            time.Time        `json:"generated_at"`
	Messages               int64            `json:"messages"`
	Emotes                 int64            `json:"emotes"`
	Rows                   []Row            `json:"rows"`
	Chatters               []Chatter        `json:"chatters"`
	UnknownAuthors         int64            `json:"unknown_authors"`
	HistoryBoundaryReached bool             `json:"history_boundary_reached"`
	Coverage               string           `json:"coverage"`
	Warnings               []string         `json:"warnings"`
	HashVerifiedEmotes     int64            `json:"hash_verified_emotes"`
	Persistence            string           `json:"persistence"`
	ChatQuotes             []ChatQuote      `json:"chat_quotes,omitempty"`
	ChatterColors          map[int64]string `json:"chatter_colors,omitempty"`
}

type Session struct {
	mu        sync.Mutex
	exportMu  sync.Mutex
	dir       string
	config    Config
	stream    Stream
	file      *os.File
	lock      *os.File
	seen      map[string]Record
	hashIndex map[string]struct{}
	warnings  []string
	boundary  bool
}

// Open locks a session directory across processes. Every accepted message is
// synced to the journal before it enters the in-memory counts.
func Open(dir string, cfg Config) (*Session, error) {
	if cfg.Since.IsZero() {
		return nil, errors.New("since is required")
	}
	if _, err := time.LoadLocation(cfg.Timezone); err != nil {
		return nil, err
	}
	channel, err := ChannelSlug(cfg.Channel)
	if err != nil {
		return nil, err
	}
	cfg.Channel = channel
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "session.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("session is already being recorded: %w", err)
	}
	_ = json.NewEncoder(lock).Encode(map[string]any{"pid": os.Getpid(), "at": time.Now()})
	ok := false
	defer func() {
		if !ok {
			_ = lock.Close()
		}
	}()
	p := filepath.Join(dir, "config.json")
	if b, e := os.ReadFile(p); e == nil {
		var saved Config
		if err = json.Unmarshal(b, &saved); err != nil {
			return nil, err
		}
		if saved.Namespace != cfg.Namespace || saved.Channel != cfg.Channel || !saved.Since.Equal(cfg.Since) || saved.Timezone != cfg.Timezone || saved.SevenTV != cfg.SevenTV || saved.SevenTVSet != cfg.SevenTVSet || saved.VOD != cfg.VOD {
			return nil, errors.New("session configuration differs; choose a new --out directory")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return nil, e
	} else if err = writeJSON(p, cfg); err != nil {
		return nil, err
	}
	s := &Session{dir: dir, config: cfg, seen: map[string]Record{}, lock: lock}
	if b, e := os.ReadFile(filepath.Join(dir, "summary.json")); e == nil {
		var old Report
		if err = json.Unmarshal(b, &old); err != nil {
			return nil, err
		}
		s.stream = old.Stream
		s.warnings = old.Warnings
		s.boundary = old.HistoryBoundaryReached
	}
	f, err := os.OpenFile(filepath.Join(dir, "messages.jsonl"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !ok {
			_ = f.Close()
		}
	}()
	reader := bufio.NewReader(f)
	var offset int64
	for {
		line, e := reader.ReadBytes('\n')
		if e == io.EOF {
			if len(line) > 0 {
				if err = f.Truncate(offset); err != nil {
					return nil, err
				}
				s.warn("Recovered a truncated journal tail after an interrupted write; history backfill will be attempted.")
			}
			break
		}
		if e != nil {
			return nil, e
		}
		var r Record
		if err = json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("corrupt journal at byte %d: %w", offset, err)
		}
		if err = validateMessage(r.Message); err != nil {
			return nil, err
		}
		if old, exists := s.seen[r.Message.ID]; exists && old.Message.Content != r.Message.Content {
			return nil, errors.New("conflicting message in journal")
		}
		s.seen[r.Message.ID] = r
		offset += int64(len(line))
	}
	if _, err = f.Seek(0, io.SeekEnd); err != nil {
		return nil, err
	}
	legacy := []string{}
	for id, r := range s.seen {
		if len(r.Emotes) > 0 && len(r.Hashes) == 0 {
			legacy = append(legacy, id)
		}
	}
	if err = s.rebuildHashIndex(); err != nil {
		return nil, err
	}
	for _, id := range legacy {
		if err = json.NewEncoder(f).Encode(s.seen[id]); err != nil {
			return nil, err
		}
	}
	if len(legacy) > 0 {
		if err = f.Sync(); err != nil {
			return nil, err
		}
	}
	s.file = f
	ok = true
	return s, nil
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil {
		return nil
	}
	var err error
	if s.file != nil {
		err = s.file.Close()
	}
	s.file = nil
	err = errors.Join(err, s.lock.Close())
	s.lock = nil
	return err
}
func validateMessage(m Message) error {
	if m.ID == "" {
		return errors.New("chat message has no ID")
	}
	_, e := parseTime(m.CreatedAt)
	return e
}
func parseTime(v string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05"} {
		if t, e := time.Parse(layout, v); e == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid API timestamp %q", v)
}
func (s *Session) Accept(m Message, source, version string, catalog Catalog) error {
	if err := validateMessage(m); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var r Record
	old, exists := s.seen[m.ID]
	if exists {
		if old.Message.Content != m.Content {
			return fmt.Errorf("conflicting content for message %s", m.ID)
		}
		r = old
		if m.SenderColor != "" {
			r.Message.SenderColor = m.SenderColor
		}
		if m.Sender.ID != 0 {
			r.Message.Sender = m.Sender
		}
		if m.UserID != 0 {
			r.Message.UserID = m.UserID
		}
		ot, _ := parseTime(old.Message.CreatedAt)
		nt, _ := parseTime(m.CreatedAt)
		if !ot.Equal(nt) {
			s.warn("Kick history and realtime timestamps differ for some message IDs. Realtime timestamps take precedence where available; boundary timing is unverified.")
		}
		if source == "websocket" {
			r.Message.CreatedAt = m.CreatedAt
			r.Source = source
		}
		if r.Message == old.Message && r.Source == old.Source {
			return nil
		}
	} else {
		r = Record{Message: m, CapturedAt: time.Now().UTC(), Source: source, CatalogVersion: version, Emotes: Count(m.Content, catalog)}
		var err error
		r.Hashes, err = recordHashes(r)
		if err != nil {
			return err
		}
		for _, key := range r.Hashes {
			if _, found := s.hashIndex[key]; found {
				return errors.New("occurrence identity collision")
			}
		}
	}
	if m.Type != "" && m.Type != "message" && m.Type != "reply" {
		return nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err = s.file.Write(append(b, '\n')); err != nil {
		return err
	}
	if err = s.file.Sync(); err != nil {
		return err
	}
	s.seen[m.ID] = r
	for _, key := range r.Hashes {
		s.hashIndex[key] = struct{}{}
	}
	return nil
}
func (s *Session) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.seen[id]
	return ok
}
func (s *Session) Warn(v string) { s.mu.Lock(); defer s.mu.Unlock(); s.warn(v) }
func (s *Session) warn(v string) {
	for _, w := range s.warnings {
		if w == v {
			return
		}
	}
	s.warnings = append(s.warnings, v)
}
func (s *Session) Snapshot(status string) Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := Report{Config: s.config, Stream: s.stream, Status: status, GeneratedAt: time.Now().UTC(), HistoryBoundaryReached: s.boundary, Coverage: "observed messages; completeness unverified", Warnings: append([]string{}, s.warnings...)}
	r.ChatterColors = map[int64]string{}
	colorTimes := map[int64]time.Time{}
	r.Persistence = "journal"
	rows := map[string]*Row{}
	chatters := map[int64]*Chatter{}
	for _, v := range s.seen {
		t, _ := parseTime(v.Message.CreatedAt)
		if t.Before(s.config.Since) || (!s.stream.EndedAt.IsZero() && t.After(s.stream.EndedAt)) {
			continue
		}
		r.Messages++
		for _, hash := range v.Hashes {
			if _, ok := s.hashIndex[hash]; ok {
				r.HashVerifiedEmotes++
			}
		}
		if quote, ok := quoteFrom(v.Message); ok {
			r.ChatQuotes = append(r.ChatQuotes, quote)
		}
		id := v.Message.Sender.ID
		if id == 0 {
			id = v.Message.UserID
		}
		var chatter *Chatter
		if id != 0 {
			if chatters[id] == nil {
				chatters[id] = &Chatter{ID: id, Username: v.Message.Sender.Username}
			}
			chatter = chatters[id]
			chatter.Messages++
			if v.Message.SenderColor != "" && (colorTimes[id].IsZero() || t.After(colorTimes[id])) {
				r.ChatterColors[id] = v.Message.SenderColor
				colorTimes[id] = t
			}
		} else {
			r.UnknownAuthors++
		}
		for _, e := range v.Emotes {
			k := e.Provider + ":" + e.ID
			if rows[k] == nil {
				rows[k] = &Row{Emote: e.Emote}
			}
			rows[k].Count += e.Count
			rows[k].Messages++
			r.Emotes += e.Count
			if chatter != nil {
				chatter.Emotes += e.Count
			}
		}
	}
	for _, row := range rows {
		r.Rows = append(r.Rows, *row)
	}
	for _, c := range chatters {
		r.Chatters = append(r.Chatters, *c)
	}
	sort.Slice(r.Chatters, func(i, j int) bool {
		if r.Chatters[i].Emotes != r.Chatters[j].Emotes {
			return r.Chatters[i].Emotes > r.Chatters[j].Emotes
		}
		return r.Chatters[i].ID < r.Chatters[j].ID
	})
	sort.Slice(r.Rows, func(i, j int) bool {
		if r.Rows[i].Count != r.Rows[j].Count {
			return r.Rows[i].Count > r.Rows[j].Count
		}
		if r.Rows[i].Provider != r.Rows[j].Provider {
			return r.Rows[i].Provider < r.Rows[j].Provider
		}
		return r.Rows[i].ID < r.Rows[j].ID
	})
	sort.Slice(r.ChatQuotes, func(i, j int) bool { return r.ChatQuotes[i].CreatedAt.After(r.ChatQuotes[j].CreatedAt) })
	if len(r.ChatQuotes) > 32 {
		r.ChatQuotes = r.ChatQuotes[:32]
	}
	return r
}
func writeJSON(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return atomicWrite(path, append(b, '\n'))
}
func atomicWrite(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".export-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if e = f.Chmod(0600); e != nil {
		f.Close()
		return e
	}
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return replaceFile(name, path)
}
