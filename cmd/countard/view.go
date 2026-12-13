package main

import (
	"context"
	"errors"
	"flag"
	"os"

	ec "github.com/6586x57890143/emotecount"
)

func dashboard(ctx context.Context, fs *flag.FlagSet, out *string, args []string) error {
	noImages := fs.Bool("no-images", false, "disable terminal emote image")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if *out == "" {
		return errors.New("--out is required")
	}
	return openDashboardWithImages(ctx, *out, !*noImages)
}

func openDashboardWithImages(ctx context.Context, dir string, images bool) error {
	var latest ec.Report
	load := func() ec.Report {
		latest = ec.ReadLatestReport(dir, latest)
		return latest
	}
	if load().Config.Channel == "" {
		return errors.New("no session report found")
	}
	d := ec.Dashboard{Images: images}
	d.RunSource(ctx, os.Stdout, load)
	return nil
}
