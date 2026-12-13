package emotecount

import "encoding/json"

func (m *Message) UnmarshalJSON(b []byte) error {
	type plain Message
	var p plain
	if e := json.Unmarshal(b, &p); e != nil {
		return e
	}
	var wire struct {
		Sender struct {
			Identity struct {
				Color string `json:"color"`
			} `json:"identity"`
		} `json:"sender"`
	}
	if e := json.Unmarshal(b, &wire); e != nil {
		return e
	}
	*m = Message(p)
	if wire.Sender.Identity.Color != "" {
		m.SenderColor = wire.Sender.Identity.Color
	}
	return nil
}
