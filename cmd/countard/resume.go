package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	ec "github.com/6586x57890143/emotecount"
)

// An explicit session directory resumes its saved configuration before asking
// Kick about the current stream. Explicit overrides still pass through Open's
// configuration checks, so a directory cannot be reused for a different job.
func resumeConfig(dir string, cfg ec.Config, explicit map[string]bool) (ec.Config, bool, error) {
	if dir == "" {
		return cfg, false, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, false, nil
	}
	if err != nil {
		return cfg, false, err
	}
	var saved ec.Config
	if err = json.Unmarshal(b, &saved); err != nil {
		return cfg, false, err
	}
	cfg.Namespace = saved.Namespace
	cfg.Since = saved.Since
	if !explicit["channel"] {
		cfg.Channel = saved.Channel
	}
	if !explicit["timezone"] {
		cfg.Timezone = saved.Timezone
	}
	if !explicit["seven-tv"] {
		cfg.SevenTV = saved.SevenTV
	}
	if !explicit["seven-tv-set"] {
		cfg.SevenTVSet = saved.SevenTVSet
	}
	if !explicit["vod"] {
		cfg.VOD = saved.VOD
	}
	return cfg, true, nil
}
