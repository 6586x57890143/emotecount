package emotecount

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Runner struct {
	API           *API
	Poll          time.Duration
	ExportEvery   time.Duration
	Log           *slog.Logger
	DisableSocket bool
	MetadataEvery time.Duration
	EndGrace      time.Duration
	historyAnchor string
}

func NewRunner() *Runner {
	return &Runner{API: NewAPI(), Poll: 2 * time.Second, ExportEvery: 30 * time.Second, Log: NewLogger(os.Stderr), MetadataEvery: 15 * time.Second, EndGrace: 15 * time.Second}
}

// Run resumes the durable journal, backfills history and watches the same numeric
// stream ID until the API supplies its end. It never uses a changed VOD URL or a
// temporary offline response as the end timestamp.
func (r *Runner) Run(ctx context.Context, s *Session) (err error) {
	r.historyAnchor = "" // A restart rechecks history; journal entries alone prove no coverage.
	if r.Poll < time.Second {
		return errors.New("poll interval must be at least 1s")
	}
	if r.ExportEvery < time.Second {
		return errors.New("export interval must be at least 1s")
	}
	if r.MetadataEvery <= 0 || r.EndGrace < 0 {
		return errors.New("invalid metadata polling or end grace interval")
	}
	defer func() {
		status := "stopped"
		if !s.Snapshot(status).Stream.EndedAt.IsZero() && err == nil {
			status = "final"
		}
		if exportErr := s.Export(status); exportErr != nil {
			err = errors.Join(err, exportErr)
		}
	}()
	c, e := r.API.Channel(ctx, s.config.Channel)
	if e != nil {
		return e
	}
	target := s.Snapshot("").Stream
	if target.ID == 0 {
		if s.config.VOD != "" {
			vs, e := r.API.Videos(ctx, s.config.Channel)
			if e != nil {
				return e
			}
			for _, v := range vs {
				if v.Video.UUID == vodUUID(s.config.VOD) {
					target, e = v.stream()
					if e != nil {
						return e
					}
					break
				}
			}
			if target.ID == 0 {
				return errors.New("requested VOD is absent from Kick's channel API; omit --vod to select the current stream")
			}
		}
		if target.ID == 0 {
			if c.Livestream == nil {
				return errors.New("channel is offline; use --wait in the CLI or specify --vod")
			}
			target, e = c.Livestream.stream()
			if e != nil {
				return e
			}
		}
	}
	s.mu.Lock()
	s.stream = target
	s.mu.Unlock()
	catalog, version, e := r.API.catalog(ctx, s.config, c.UserID)
	if e != nil {
		return fmt.Errorf("load emotes: %w", e)
	}
	if e = writeJSON(filepath.Join(s.dir, "catalog-"+version+".json"), catalog); e != nil {
		return e
	}
	if s.config.SevenTV {
		s.Warn("7TV counts use exact case-sensitive channel/global aliases, refreshed every minute; personal emotes are excluded. Historical aliases and changes between refreshes cannot be verified.")
	}
	s.Warn("Counts cover observed messages. Kick history may omit deleted messages and is not a guarantee of complete delivery.")
	r.Log.Info("tracking Kick chat", "channel", s.config.Channel, "stream", target.ID, "since", s.config.Since, "7tv_aliases", len(catalog))
	if e = s.Export("running"); e != nil {
		return e
	}
	// The socket records promptly, including messages deleted before the next API
	// poll. History polling repairs outages; all paths share the durable ID dedupe.
	feedCtx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	var catalogMu sync.RWMutex
	workerErrors := make(chan error, 4)
	feed := make(chan Message, 4096)
	socketErrors := make(chan error, 16)
	if !r.DisableSocket {
		workers.Go(func() { defer close(feed); r.socketLoop(feedCtx, c.Chatroom.ID, feed, socketErrors) })
		workers.Go(func() {
			for m := range feed {
				if m.ChatroomID != 0 && m.ChatroomID != c.Chatroom.ID {
					workerErrors <- errors.New("socket delivered a message from another chatroom")
					return
				}
				catalogMu.RLock()
				cat, v := catalog, version
				catalogMu.RUnlock()
				if e := s.Accept(m, "websocket", v, cat); e != nil {
					workerErrors <- e
					return
				}
			}
		})
	}
	history := time.NewTimer(0)
	defer history.Stop()
	workers.Go(func() {
		ticker := time.NewTicker(r.ExportEvery)
		defer ticker.Stop()
		for {
			select {
			case <-feedCtx.Done():
				return
			case <-ticker.C:
				if e := s.Export("running"); e != nil {
					r.Log.Warn("export retry; capture continues", "error", e)
					continue
				}
				p := s.Snapshot("running")
				r.Log.Info("count", "messages", p.Messages, "chatters", len(p.Chatters), "emotes", p.Emotes)
			}
		}
	})
	workers.Go(func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-feedCtx.Done():
				return
			case <-ticker.C:
				if e := writeJSON(filepath.Join(s.dir, "live.json"), s.Snapshot("running")); e != nil {
					r.Log.Warn("live snapshot retry; capture continues", "error", e)
				}
			}
		}
	})
	metadata := time.NewTicker(r.MetadataEvery)
	defer metadata.Stop()
	catalogTick := time.NewTicker(time.Minute)
	defer catalogTick.Stop()
	initial := true
	endSeen := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e := <-workerErrors:
			return e
		case e := <-socketErrors:
			s.Warn("A realtime connection was interrupted; history recovery was attempted. Messages deleted during the interruption cannot be verified.")
			r.Log.Warn("chat socket", "error", e)
		case <-history.C:
			if e = r.backfill(ctx, s, c.ID, catalog, version, initial); e != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				s.Warn("A history fetch failed; a subsequent poll retries from the latest messages.")
				r.Log.Warn("history retry", "error", e)
			} else {
				initial = false
				if !s.Snapshot("").Stream.EndedAt.IsZero() {
					if endSeen.IsZero() {
						endSeen = time.Now()
					}
					if time.Since(endSeen) >= r.EndGrace {
						return nil
					}
				}
			}
			history.Reset(r.Poll)
		case <-catalogTick.C:
			next, v, e := r.API.catalog(ctx, s.config, c.UserID)
			if e != nil {
				s.Warn("A 7TV catalog refresh failed; the last saved catalog was used.")
				r.Log.Warn("7TV refresh", "error", e)
			} else {
				if e = writeJSON(filepath.Join(s.dir, "catalog-"+v+".json"), next); e != nil {
					return e
				}
				catalogMu.Lock()
				catalog, version = next, v
				catalogMu.Unlock()
			}
		case <-metadata.C:
			vs, e := r.API.Videos(ctx, s.config.Channel)
			if e != nil {
				r.Log.Warn("stream metadata retry", "error", e)
				continue
			}
			for _, v := range vs {
				if v.ID == target.ID {
					next, e := v.stream()
					if e != nil {
						r.Log.Warn("stream metadata", "error", e)
						break
					}
					s.mu.Lock()
					s.stream = next
					s.mu.Unlock()
					if !next.EndedAt.IsZero() {
						r.Log.Info("API reports stream end", "end", next.EndedAt, "source", next.EndSource)
					}
					break
				}
			}
		}
	}
}

func (r *Runner) backfill(ctx context.Context, s *Session, channelID int64, catalog Catalog, version string, initial bool) error {
	cursor := ""
	cursors := map[string]bool{}
	anchor := r.historyAnchor
	if initial {
		anchor = ""
	}
	nextAnchor := ""
	complete := func() error {
		if nextAnchor != "" {
			r.historyAnchor = nextAnchor
		}
		return nil
	}
	for page := 0; page < 100000; page++ {
		p, e := r.API.messages(ctx, channelID, cursor)
		if e != nil {
			return e
		}
		if len(p.Data.Messages) == 0 {
			if initial && !s.Snapshot("").HistoryBoundaryReached {
				s.Warn("The history API ended before a message at or before the requested start was found; beginning coverage is unverified.")
			}
			return complete()
		}
		overlap, boundary := false, false
		for _, m := range p.Data.Messages {
			if m.ChatID != 0 && m.ChatID != channelID {
				return errors.New("history delivered a message from another channel")
			}
			if nextAnchor == "" {
				nextAnchor = m.ID
			}
			// Only a completed history pass establishes a safe overlap. Socket
			// messages and partially fetched pages can sit above an older gap.
			if anchor != "" && m.ID == anchor {
				overlap = true
			}
			t, e := parseTime(m.CreatedAt)
			if e != nil {
				return e
			}
			if !t.After(s.config.Since) {
				boundary = true
			}
			if e = s.Accept(m, "history", version, catalog); e != nil {
				return e
			}
		}
		if boundary {
			s.mu.Lock()
			s.boundary = true
			s.mu.Unlock()
			return complete()
		}
		if overlap && !initial {
			return complete()
		}
		next := p.cursor()
		if next == "" {
			s.Warn("History pagination stopped without reaching the requested start or saved messages.")
			return complete()
		}
		if cursors[next] || next == cursor {
			return errors.New("Kick history cursor repeated before reaching the saved boundary")
		}
		cursors[next] = true
		cursor = next
		// Respect the API while catching up; never advance a time cursor past
		// messages sharing a timestamp. Kick's opaque cursor is preserved exactly.
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return errors.New("history page limit exceeded")
}
