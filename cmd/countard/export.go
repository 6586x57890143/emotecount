package main

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"

	ec "github.com/6586x57890143/emotecount"
)

func exportOrStatus(command string, fs *flag.FlagSet, out *string, args []string) error {
	if e := fs.Parse(args); e != nil {
		return e
	}
	if *out == "" {
		return errors.New("--out is required")
	}
	if command == "status" {
		b, e := os.ReadFile(filepath.Join(*out, "summary.json"))
		if e != nil {
			return e
		}
		_, e = os.Stdout.Write(b)
		return e
	}
	b, e := os.ReadFile(filepath.Join(*out, "config.json"))
	if e != nil {
		return e
	}
	var cfg ec.Config
	if e = json.Unmarshal(b, &cfg); e != nil {
		return e
	}
	s, e := ec.Open(*out, cfg)
	if e != nil {
		return e
	}
	defer s.Close()
	status := "stopped"
	b, e = os.ReadFile(filepath.Join(*out, "summary.json"))
	if e == nil {
		var r ec.Report
		if e = json.Unmarshal(b, &r); e != nil {
			return e
		}
		status = r.Status
	}
	return s.Export(status)
}
