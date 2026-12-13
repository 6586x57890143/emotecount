package emotecount

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type descriptor struct {
	Provider    string `json:"provider"`
	Credentials struct {
		AppKey  string `json:"app_key"`
		Cluster string `json:"cluster"`
		URL     string `json:"url"`
	} `json:"credentials"`
}

func (r *Runner) socketLoop(ctx context.Context, room int64, out chan<- Message, errs chan<- error) {
	backoff := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		e := r.socket(ctx, room, out)
		if ctx.Err() != nil {
			return
		}
		select {
		case errs <- e:
		default:
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}
func (r *Runner) socket(ctx context.Context, room int64, out chan<- Message) error {
	randomID := randomBytes(16)
	randomID[6] = (randomID[6] & 15) | 64
	randomID[8] = (randomID[8] & 63) | 128
	id := fmt.Sprintf("%x-%x-%x-%x-%x", randomID[:4], randomID[4:6], randomID[6:8], randomID[8:10], randomID[10:])
	body := map[string]any{"client": map[string]string{"id": id, "type": "web"}, "capabilities": map[string]any{"accepted_providers": []map[string]string{{"provider": "centrifugo"}, {"provider": "pusher"}}}}
	var envelope struct {
		Data struct {
			Connections []descriptor `json:"connections"`
		} `json:"data"`
		descriptor
	}
	e := r.API.request(ctx, "POST", r.API.RealtimeBase+"/connection", body, &envelope)
	d := envelope.descriptor
	if d.Provider == "" {
		for _, connection := range envelope.Data.Connections {
			if connection.Provider == "centrifugo" || connection.Provider == "pusher" {
				d = connection
				break
			}
		}
	}
	if e != nil || d.Provider == "" {
		d.Provider = "pusher"
		d.Credentials.AppKey = "34bf7a0ff419a2a775b9"
		d.Credentials.Cluster = "us2"
	}
	endpoint := d.Credentials.URL
	if d.Provider == "pusher" {
		if d.Credentials.AppKey == "" || d.Credentials.Cluster == "" {
			return fmt.Errorf("invalid Pusher descriptor")
		}
		endpoint = fmt.Sprintf("wss://ws-%s.pusher.com/app/%s?protocol=7&client=emotecount&version=1.0&flash=false", d.Credentials.Cluster, d.Credentials.AppKey)
	}
	if !strings.HasPrefix(endpoint, "wss://") {
		return fmt.Errorf("unsupported realtime provider %q", d.Provider)
	}
	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second, Proxy: http.ProxyFromEnvironment}
	c, resp, e := dialer.DialContext(ctx, endpoint, http.Header{"Origin": []string{"https://kick.com"}, "User-Agent": []string{"Mozilla/5.0"}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if e != nil {
		return e
	}
	defer c.Close()
	c.SetReadLimit(8 << 20)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = c.Close()
		case <-done:
		}
	}()
	write := func(v any) error {
		if e := c.SetWriteDeadline(time.Now().Add(10 * time.Second)); e != nil {
			return e
		}
		return c.WriteJSON(v)
	}
	channel := fmt.Sprintf("chatrooms.%d.v2", room)
	if d.Provider == "pusher" {
		if e = write(map[string]any{"event": "pusher:subscribe", "data": map[string]string{"channel": channel}}); e != nil {
			return e
		}
	} else if d.Provider == "centrifugo" {
		var token struct {
			Token string `json:"token"`
			Data  struct {
				Token string `json:"token"`
			} `json:"data"`
		}
		if e = r.API.request(ctx, "POST", r.API.RealtimeBase+"/auth/connection", map[string]string{"client_id": id}, &token); e != nil {
			return e
		}
		if token.Token == "" {
			token.Token = token.Data.Token
		}
		if token.Token == "" {
			return fmt.Errorf("missing Centrifugo guest token")
		}
		if e = write(map[string]any{"id": 1, "connect": map[string]any{"token": token.Token, "name": "emotecount"}}); e != nil {
			return e
		}
	} else {
		return fmt.Errorf("unsupported realtime provider %q", d.Provider)
	}
	connected := time.Now()
	subscribed := false
	for {
		if time.Since(connected) > 35*time.Minute {
			return fmt.Errorf("scheduled realtime token renewal")
		}
		if e = c.SetReadDeadline(time.Now().Add(90 * time.Second)); e != nil {
			return e
		}
		_, b, e := c.ReadMessage()
		if e != nil {
			return e
		}
		for _, part := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(part) == "{}" {
				if e = write(map[string]any{}); e != nil {
					return e
				}
				continue
			}
			var frame struct {
				ID      int             `json:"id"`
				Event   string          `json:"event"`
				Channel string          `json:"channel"`
				Data    json.RawMessage `json:"data"`
				Error   json.RawMessage `json:"error"`
				Push    struct {
					Channel string `json:"channel"`
					Pub     struct {
						Data json.RawMessage `json:"data"`
					} `json:"pub"`
					Disconnect json.RawMessage `json:"disconnect"`
				} `json:"push"`
			}
			if e = json.Unmarshal([]byte(part), &frame); e != nil {
				return e
			}
			if len(frame.Error) > 0 && string(frame.Error) != "null" {
				return fmt.Errorf("realtime error: %s", frame.Error)
			}
			if len(frame.Push.Disconnect) > 0 {
				return fmt.Errorf("Centrifugo disconnected")
			}
			if d.Provider == "centrifugo" && frame.ID == 1 && !subscribed {
				if e = write(map[string]any{"id": 2, "subscribe": map[string]any{"channel": channel}}); e != nil {
					return e
				}
				subscribed = true
				continue
			}
			if len(frame.Push.Pub.Data) > 0 {
				if frame.Push.Channel != channel {
					continue
				}
				if e = json.Unmarshal(frame.Push.Pub.Data, &frame); e != nil {
					return e
				}
			}
			if frame.Event == "pusher:ping" {
				if e = write(map[string]any{"event": "pusher:pong", "data": map[string]any{}}); e != nil {
					return e
				}
				continue
			}
			if frame.Event == "pusher:error" {
				return fmt.Errorf("Pusher error: %s", frame.Data)
			}
			if frame.Event != `App\Events\ChatMessageEvent` {
				continue
			}
			if frame.Channel != "" && frame.Channel != channel {
				continue
			}
			payload := frame.Data
			var encoded string
			if json.Unmarshal(payload, &encoded) == nil {
				payload = []byte(encoded)
			}
			var msg Message
			if e = json.Unmarshal(payload, &msg); e != nil {
				return e
			}
			if e = validateMessage(msg); e != nil {
				return e
			}
			select {
			case out <- msg:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}
func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return b
}
