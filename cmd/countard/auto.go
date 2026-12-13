package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	ec "github.com/6586x57890143/emotecount"
	"time"
)

// autoRecord starts one durable session per stream and waits for the next one
// after each stream finalizes. Ctrl+C stops the current session cleanly.
func autoRecord(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("auto", flag.ContinueOnError)
	channel := fs.String("channel", "", "Kick channel name or URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *channel == "" && fs.NArg() == 1 {
		*channel = fs.Arg(0)
	}
	if *channel == "" || fs.NArg() > 1 {
		return errors.New("usage: countard auto <kick channel>")
	}
	slug, err := ec.ChannelSlug(*channel)
	if err != nil {
		return err
	}
	for ctx.Err() == nil {
		fmt.Printf("\nWaiting for %s to start streaming…\n", slug)
		err = runArgs(ctx, []string{"watch", "--channel", slug, "--wait"})
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			fmt.Printf("Recording paused: %v\n", err)
		}
		if ctx.Err() == nil {
			time.Sleep(time.Second)
		}
	}
	return nil
}
