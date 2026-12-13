package emotecount

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunnerTracksNumericStreamAcrossVODChange(t *testing.T) {
	s := testSession(t)
	s.config.SevenTV = false
	var metadata atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/channels/examplechannel":
			io.WriteString(w, `{"id":42,"user_id":7,"slug":"examplechannel","chatroom":{"id":99},"livestream":{"id":123,"is_live":true,"start_time":"2026-10-29 00:20:00"}}`)
		case "/api/v2/channels/examplechannel/videos":
			metadata.Add(1)
			io.WriteString(w, `[{"id":999,"is_live":true,"start_time":"2026-10-29 00:25:00","video":{"uuid":"new-stream"}},{"id":123,"is_live":false,"start_time":"2026-10-29 00:20:00","duration":60000,"video":{"uuid":"changed-vod"}}]`)
		case "/api/v2/channels/42/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"messages": []Message{message("a", "[emote:1:A][emote:1:A]", "2026-10-29T00:20:00Z"), message("b", "[emote:1:A]", "2026-10-29T00:21:01Z")}, "cursor": nil}})
		default:
			t.Error("unexpected", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	r := NewRunner()
	r.API.KickBase = server.URL
	r.DisableSocket = true
	r.Poll = time.Second
	r.MetadataEvery = 10 * time.Millisecond
	r.EndGrace = 0
	r.ExportEvery = time.Second
	r.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if e := r.Run(ctx, s); e != nil {
		t.Fatal(e)
	}
	report := s.Snapshot("final")
	if report.Stream.ID != 123 || report.Stream.VideoUUID != "changed-vod" || report.Stream.EndSource != "api_duration_ms" || report.Emotes != 2 || report.Messages != 1 || metadata.Load() == 0 {
		t.Fatal(report)
	}
	if e := s.Export("final"); e != nil {
		t.Fatal(e)
	}
}
func TestRunnerCancellationExportsPartial(t *testing.T) {
	s := testSession(t)
	s.config.SevenTV = false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "messages") {
			io.WriteString(w, `{"data":{"messages":[],"cursor":null}}`)
			return
		}
		io.WriteString(w, `{"id":42,"user_id":7,"chatroom":{"id":99},"livestream":{"id":123,"is_live":true,"start_time":"2026-10-29 00:20:00"}}`)
	}))
	defer server.Close()
	r := NewRunner()
	r.API.KickBase = server.URL
	r.DisableSocket = true
	r.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if e := r.Run(ctx, s); e != context.DeadlineExceeded {
		t.Fatal(e)
	}
}

func TestHistoryRecoveryIgnoresRealtimeAndFailedPageOverlap(t *testing.T) {
	s := testSession(t)
	r := NewRunner()
	recent := message("recent", "[emote:1:A]", "2026-10-29T00:23:00Z")
	base := message("base", "", "2026-10-29T00:21:00Z")
	missing := message("missing", "[emote:1:A]", "2026-10-29T00:22:00Z")
	var stage, pages atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		pages.Add(1)
		messages := []Message{base, message("boundary", "", "2026-10-29T00:19:00Z")}
		var cursor any
		if stage.Load() > 0 {
			messages, cursor = []Message{recent}, "older"
			if req.URL.Query().Get("cursor") == "older" {
				if stage.Load() == 1 {
					w.WriteHeader(503)
					return
				}
				messages, cursor = []Message{missing, base}, nil
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"messages": messages, "cursor": cursor}})
	}))
	defer server.Close()
	r.API.KickBase = server.URL
	if err := r.backfill(context.Background(), s, 42, nil, "v", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Accept(recent, "websocket", "v", nil); err != nil {
		t.Fatal(err)
	}
	stage.Store(1)
	if err := r.backfill(context.Background(), s, 42, nil, "v", false); err == nil {
		t.Fatal("did not fetch the older page past a realtime message")
	}
	if r.historyAnchor != "base" {
		t.Fatal("failed pass advanced checkpoint", r.historyAnchor)
	}
	stage.Store(2)
	pages.Store(0)
	if err := r.backfill(context.Background(), s, 42, nil, "v", false); err != nil {
		t.Fatal(err)
	}
	if !s.has("missing") || pages.Load() != 2 {
		t.Fatalf("gap remains: pages=%d, report=%+v", pages.Load(), s.Snapshot(""))
	}
	pages.Store(0)
	if err := r.backfill(context.Background(), s, 42, nil, "v", false); err != nil {
		t.Fatal(err)
	}
	if pages.Load() != 1 {
		t.Fatalf("completed pass did not establish efficient overlap: %d pages", pages.Load())
	}
}
