package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	ec "github.com/6586x57890143/emotecount"
)

func watch(ctx context.Context, fs *flag.FlagSet, out *string, args []string) error {
	channel := fs.String("channel", "", "Kick channel name or channel/chat URL (required)")
	since := fs.String("since", "", "optional start override; defaults to the entire stream from Kick's start_time")
	zone := fs.String("timezone", "UTC", "IANA timezone for an optional local start override")
	seven := fs.Bool("seven-tv", true, "count 7TV channel/global aliases")
	set := fs.String("seven-tv-set", "", "override the channel 7TV emote-set ID")
	vod := fs.String("vod", "", "optional VOD URL/UUID to select a particular stream; otherwise current stream")
	poll := fs.Duration("poll", 2*time.Second, "chat history polling interval (minimum 1s)")
	wait := fs.Bool("wait", false, "wait for the next live stream if the channel is offline")
	webhook := fs.String("discord-webhook-env", "", "environment variable holding an optional Discord webhook URL; uploads final CSV/PNG")
	plain := fs.Bool("plain", false, "log output without the live dashboard")
	noImages := fs.Bool("no-images", false, "disable terminal emote image")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	cfg, resumed, e := resumeConfig(*out, ec.Config{Channel: *channel, Timezone: *zone, SevenTV: *seven, SevenTVSet: *set, VOD: *vod}, explicit)
	if e != nil {
		return e
	}
	slug, e := ec.ChannelSlug(cfg.Channel)
	if e != nil {
		return e
	}
	cfg.Channel = slug
	if *since != "" {
		cfg.Since, e = ec.ParseSince(*since, cfg.Timezone, time.Now())
		if e != nil {
			return e
		}
	}
	if cfg.Since.IsZero() {
		api := ec.NewAPI()
		for {
			cfg, e = api.ResolveConfig(ctx, cfg)
			if e == nil {
				break
			}
			if !*wait {
				return e
			}
			slog.Info("waiting for stream metadata", "channel", slug)
			timer := time.NewTimer(15 * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	if *out == "" {
		*out = filepath.Join("sessions", slug+"-"+cfg.Since.UTC().Format("20060102T150405Z"))
	}
	var hook string
	if *webhook != "" {
		hook = os.Getenv(*webhook)
		if hook == "" {
			return fmt.Errorf("environment variable %s is empty", *webhook)
		}
	}
	s, e := ec.Open(*out, cfg)
	if e != nil {
		return e
	}
	defer s.Close()
	r := ec.NewRunner()
	r.Poll = *poll
	uiCtx, stopUI := context.WithCancel(ctx)
	defer stopUI()
	var uiDone chan struct{}
	if !*plain && ec.TerminalSupported() {
		logFile, e := os.OpenFile(filepath.Join(*out, "collector.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer logFile.Close()
		r.Log = ec.NewLogger(logFile)
		uiDone = make(chan struct{})
		go func() {
			defer close(uiDone)
			d := ec.Dashboard{Images: !*noImages}
			d.Run(uiCtx, os.Stdout, s)
		}()
	}
	finishUI := func() {
		stopUI()
		if uiDone != nil {
			<-uiDone
			uiDone = nil
		}
	}
	defer finishUI()
	if *wait && !resumed && cfg.VOD == "" {
		for {
			c, e := r.API.Channel(ctx, slug)
			if e == nil && c.Livestream != nil {
				break
			}
			slog.Info("waiting for live stream", "channel", slug, "error", e)
			t := time.NewTimer(15 * time.Second)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
	}
	e = r.Run(ctx, s)
	finishUI()
	if e == context.Canceled {
		fmt.Println("Stopped. CSV, PNG and raw messages saved in", *out)
		return nil
	}
	if e != nil {
		return e
	}
	fmt.Println("Stream ended. CSV and PNG saved in", *out)
	if hook != "" {
		if e = ec.SendWebhook(ctx, hook, s.Snapshot("final")); e != nil {
			return e
		}
	}
	return nil
}
