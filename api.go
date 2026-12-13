package emotecount

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

type API struct {
	HTTP                                *http.Client
	KickBase, SevenTVBase, RealtimeBase string
}

func NewAPI() *API {
	return &API{HTTP: &http.Client{Timeout: 20 * time.Second}, KickBase: "https://kick.com", SevenTVBase: "https://7tv.io/v3", RealtimeBase: "https://web.kick.com/api/v1/realtime"}
}

// ResolveConfig defaults to Kick's exact start_time, never process startup.
func (a *API) ResolveConfig(ctx context.Context, cfg Config) (Config, error) {
	if !cfg.Since.IsZero() {
		return cfg, nil
	}
	slug, e := ChannelSlug(cfg.Channel)
	if e != nil {
		return cfg, e
	}
	cfg.Channel = slug
	var target *Live
	if cfg.VOD != "" {
		videos, e := a.Videos(ctx, slug)
		if e != nil {
			return cfg, e
		}
		for _, v := range videos {
			if v.Video.UUID == vodUUID(cfg.VOD) {
				copy := v
				target = &copy
				break
			}
		}
	} else {
		c, e := a.Channel(ctx, slug)
		if e != nil {
			return cfg, e
		}
		target = c.Livestream
	}
	if target == nil {
		return cfg, errors.New("no matching stream is live; use --wait or provide a valid --vod")
	}
	if target.StartTime == "" {
		return cfg, errors.New("Kick has not supplied an exact start_time yet")
	}
	cfg.Since, e = parseTime(target.StartTime)
	if cfg.Timezone == "" {
		cfg.Timezone = "UTC"
	}
	return cfg, e
}
func (a *API) request(ctx context.Context, method, u string, body any, dst any) error {
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		reader = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, u, reader)
	if e != nil {
		return e
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://kick.com")
	req.Header.Set("Referer", "https://kick.com/")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	r, e := a.HTTP.Do(req)
	if e != nil {
		return e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("%s %s: HTTP %d", method, u, r.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, dst); e != nil {
		return fmt.Errorf("invalid JSON from %s: %w", u, e)
	}
	return nil
}

type Channel struct {
	ID       int64  `json:"id"`
	UserID   int64  `json:"user_id"`
	Slug     string `json:"slug"`
	Chatroom struct {
		ID int64 `json:"id"`
	} `json:"chatroom"`
	Livestream *Live `json:"livestream"`
}
type Live struct {
	ID        int64  `json:"id"`
	ChannelID int64  `json:"channel_id"`
	IsLive    bool   `json:"is_live"`
	StartTime string `json:"start_time"`
	CreatedAt string `json:"created_at"`
	EndedAt   string `json:"ended_at"`
	EndTime   string `json:"end_time"`
	Duration  int64  `json:"duration"`
	Video     struct {
		UUID string `json:"uuid"`
	} `json:"video"`
}

func (l Live) stream() (Stream, error) {
	v := l.StartTime
	if v == "" {
		v = l.CreatedAt
	}
	start, e := parseTime(v)
	if e != nil {
		return Stream{}, e
	}
	s := Stream{ID: l.ID, StartedAt: start, VideoUUID: l.Video.UUID}
	end := l.EndedAt
	if end == "" {
		end = l.EndTime
	}
	if end != "" {
		s.EndedAt, e = parseTime(end)
		s.EndSource = "api_end_timestamp"
	} else if !l.IsLive && l.Duration > 0 {
		s.EndedAt = start.Add(time.Duration(l.Duration) * time.Millisecond)
		s.EndSource = "api_duration_ms"
	}
	if !s.EndedAt.IsZero() && s.EndedAt.Before(start) {
		return s, errors.New("API stream end precedes its start")
	}
	return s, e
}
func (a *API) Channel(ctx context.Context, slug string) (Channel, error) {
	var c Channel
	e := a.request(ctx, "GET", a.KickBase+"/api/v2/channels/"+url.PathEscape(slug), nil, &c)
	if e == nil && (c.ID == 0 || c.Chatroom.ID == 0 || c.UserID == 0) {
		e = errors.New("Kick channel response is missing IDs")
	}
	return c, e
}
func (a *API) Videos(ctx context.Context, slug string) ([]Live, error) {
	var v []Live
	e := a.request(ctx, "GET", a.KickBase+"/api/v2/channels/"+url.PathEscape(slug)+"/videos", nil, &v)
	return v, e
}

type historyPage struct {
	Status struct {
		Error bool `json:"error"`
	} `json:"status"`
	Data struct {
		Messages []Message       `json:"messages"`
		Cursor   json.RawMessage `json:"cursor"`
	} `json:"data"`
}

func (p historyPage) cursor() string {
	var s string
	if json.Unmarshal(p.Data.Cursor, &s) == nil {
		return s
	}
	s = string(p.Data.Cursor)
	if s == "null" {
		return ""
	}
	return s
}
func (a *API) messages(ctx context.Context, id int64, cursor string) (historyPage, error) {
	var p historyPage
	u := fmt.Sprintf("%s/api/v2/channels/%d/messages", a.KickBase, id)
	if cursor != "" {
		u += "?cursor=" + url.QueryEscape(cursor)
	}
	e := a.request(ctx, "GET", u, nil, &p)
	if e == nil && (p.Status.Error || p.Data.Messages == nil) {
		e = errors.New("invalid chat history response")
	}
	return p, e
}

type emoteSet struct {
	ID     string `json:"id"`
	Emotes []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"emotes"`
}

func (a *API) catalog(ctx context.Context, cfg Config, userID int64) (Catalog, string, error) {
	c := Catalog{}
	if !cfg.SevenTV {
		return c, "native-only", nil
	}
	var global, channel emoteSet
	if e := a.request(ctx, "GET", a.SevenTVBase+"/emote-sets/global", nil, &global); e != nil {
		return nil, "", e
	}
	if cfg.SevenTVSet != "" {
		if e := a.request(ctx, "GET", a.SevenTVBase+"/emote-sets/"+url.PathEscape(cfg.SevenTVSet), nil, &channel); e != nil {
			return nil, "", e
		}
	} else {
		var u struct {
			EmoteSet emoteSet `json:"emote_set"`
		}
		if e := a.request(ctx, "GET", fmt.Sprintf("%s/users/kick/%d", a.SevenTVBase, userID), nil, &u); e != nil {
			return nil, "", e
		}
		channel = u.EmoteSet
	}
	if channel.ID == "" || global.ID == "" {
		return nil, "", errors.New("7TV response has no emote set; supply --seven-tv-set")
	}
	for _, s := range []emoteSet{global, channel} {
		for _, e := range s.Emotes {
			if e.ID != "" && e.Name != "" {
				c[e.Name] = Emote{"7tv", e.ID, e.Name}
			}
		}
	}
	b, _ := json.Marshal(c)
	hash := sha256.Sum256(b)
	return c, hex.EncodeToString(hash[:8]), nil
}
func slugFromURL(s string) (string, error) {
	u, e := url.Parse(s)
	if e != nil {
		return "", e
	}
	if u.Hostname() != "kick.com" && u.Hostname() != "www.kick.com" {
		return "", errors.New("expected a kick.com URL")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 3 && parts[0] == "popout" {
		return parts[1], nil
	}
	if len(parts) > 0 {
		return parts[0], nil
	}
	return "", errors.New("missing channel")
}
func vodUUID(v string) string {
	if strings.Contains(v, "://") {
		u, e := url.Parse(v)
		if e != nil {
			return ""
		}
		return path.Base(u.Path)
	}
	return v
}
