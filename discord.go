package emotecount

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"time"
)

// SendWebhook uploads a report only when explicitly called by the CLI or a host.
// It disables all mentions. The secret webhook URL is never included in errors.
func SendWebhook(ctx context.Context, endpoint string, r Report) error {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || (u.Host != "discord.com" && u.Host != "canary.discord.com" && u.Host != "ptb.discord.com") {
		return errors.New("expected an HTTPS Discord webhook URL")
	}
	csvBytes, e := CSV(r)
	if e != nil {
		return e
	}
	pngBytes, e := PNG(r)
	if e != nil {
		return e
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	data, _ := json.Marshal(map[string]any{"content": fmt.Sprintf("%s: %d emote occurrences in %d observed messages. Status: %s. Completeness unverified; 7TV channel/global aliases, personal emotes excluded.", r.Config.Channel, r.Emotes, r.Messages, r.Status), "allowed_mentions": map[string]any{"parse": []string{}}})
	if e = w.WriteField("payload_json", string(data)); e != nil {
		return e
	}
	for i, f := range []struct {
		name string
		data []byte
	}{{"emotes.csv", csvBytes}, {"emotes.png", pngBytes}} {
		part, e := w.CreateFormFile(fmt.Sprintf("files[%d]", i), f.name)
		if e != nil {
			return e
		}
		if _, e = part.Write(f.data); e != nil {
			return e
		}
	}
	if e = w.Close(); e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint, &b)
	if e != nil {
		return errors.New("invalid webhook request")
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return errors.New("Discord webhook request failed; delivery is uncertain")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Discord webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}
