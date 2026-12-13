package emotecount

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
)

type hashRow struct {
	Hash     string `json:"hash"`
	Provider string `json:"provider"`
	EmoteID  string `json:"emote_id"`
	Ordinal  int64  `json:"ordinal"`
}

// Each repeated occurrence has its own ordinal. IDs and ordinals are frozen in
// the journal; user text, names, timestamps and delivery attempts are not keys.
func occurrenceRows(messageID string, emotes []Occurrence) ([]hashRow, error) {
	rows := make([]hashRow, 0)
	for _, e := range emotes {
		if e.Count < 1 || e.Count > 1_000_000 {
			return nil, errors.New("invalid occurrence count")
		}
		for ordinal := int64(0); ordinal < e.Count; ordinal++ {
			sum := sha256.Sum256([]byte("countard-occurrence-v1\x00" + messageID + "\x00" + e.Provider + "\x00" + e.ID + "\x00" + strconv.FormatInt(ordinal, 10)))
			rows = append(rows, hashRow{hex.EncodeToString(sum[:]), e.Provider, e.ID, ordinal})
		}
	}
	return rows, nil
}
func recordHashes(r Record) ([]string, error) {
	rows, e := occurrenceRows(r.Message.ID, r.Emotes)
	if e != nil {
		return nil, e
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.Hash)
	}
	if len(r.Hashes) > 0 {
		if len(keys) != len(r.Hashes) {
			return nil, errors.New("journal occurrence hash count mismatch")
		}
		for i, key := range keys {
			if r.Hashes[i] != key {
				return nil, fmt.Errorf("journal occurrence hash mismatch for message %s", r.Message.ID)
			}
		}
	}
	return keys, nil
}
func (s *Session) rebuildHashIndex() error {
	s.hashIndex = map[string]struct{}{}
	for id, r := range s.seen {
		keys, e := recordHashes(r)
		if e != nil {
			return e
		}
		r.Hashes = keys
		s.seen[id] = r
		for _, key := range keys {
			if _, exists := s.hashIndex[key]; exists {
				return errors.New("duplicate occurrence identity in journal")
			}
			s.hashIndex[key] = struct{}{}
		}
	}
	return nil
}
