package emotecount

import (
	"strings"
	"time"
)

type ChatQuote struct {
	MessageID string    `json:"message_id"`
	Username  string    `json:"username"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

func quoteFrom(m Message) (ChatQuote, bool) {
	text := strings.TrimSpace(m.Content)
	if nativeToken.MatchString(text) || strings.Contains(text, "http://") || strings.Contains(text, "https://") || len([]rune(text)) < 40 || len([]rune(text)) > 170 || len(strings.Fields(text)) < 7 {
		return ChatQuote{}, false
	}
	if safeTerminal(text, 200) != text {
		return ChatQuote{}, false
	}
	at, e := parseTime(m.CreatedAt)
	if e != nil {
		return ChatQuote{}, false
	}
	return ChatQuote{m.ID, m.Sender.Username, text, at}, true
}
func (d *Dashboard) rotateQuote(r Report, now time.Time) {
	if now.Before(d.nextQuote) {
		return
	}
	choices := make([]ChatQuote, 0, len(r.ChatQuotes))
	for _, q := range r.ChatQuotes {
		if q.MessageID != d.quoteID {
			choices = append(choices, q)
		}
	}
	if len(choices) == 0 {
		return
	}
	q := choices[int(randomBytes(1)[0])%len(choices)]
	d.quoteID = q.MessageID
	d.Tagline = "\"" + q.Text + "\""
	if q.Username != "" {
		d.Tagline += " — " + safeTerminal(q.Username, 25)
	}
	d.nextQuote = now.Add(15 * time.Second)
}
func wrapQuote(text string, width int) []string {
	if text == "" {
		return []string{"waiting for a chat quote with a little substance…"}
	}
	words := strings.Fields(text)
	lines := []string{}
	line := ""
	for _, word := range words {
		word = safeTerminal(word, width)
		if ansiWidth(line)+1+ansiWidth(word) > width && line != "" {
			lines = append(lines, line)
			line = ""
			if len(lines) == 2 {
				lines[1] = safeTerminal(lines[1], width-1) + "…"
				return lines
			}
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
