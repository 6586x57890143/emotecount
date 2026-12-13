package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	ec "github.com/6586x57890143/emotecount"
)

func main() {
	slog.SetDefault(ec.NewLogger(os.Stderr))
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "countard:", err)
		// Launched by double-click: keep the window open so the error is readable.
		if len(os.Args) == 1 && terminalInput() {
			fmt.Fprint(os.Stderr, "Press Enter to close.")
			_, _ = fmt.Scanln()
		}
		os.Exit(1)
	}
}

func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return runArgs(ctx, os.Args[1:])
}

func runArgs(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return home(ctx)
	}
	command := args[0]
	if command == "watch" && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		args = append([]string{"watch", "--channel", args[1]}, args[2:]...)
	}
	if !knownCommand(command) {
		return runArgs(ctx, append([]string{"watch", "--channel", command}, args[1:]...))
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	out := fs.String("out", "", "session directory")
	switch command {
	case "dashboard":
		return dashboard(ctx, fs, out, args[1:])
	case "export", "status":
		return exportOrStatus(command, fs, out, args[1:])
	case "watch":
		return watch(ctx, fs, out, args[1:])
	case "auto":
		return autoRecord(ctx, args[1:])
	default:
		return errors.New("expected watch, dashboard, auto, export, or status")
	}
}

func knownCommand(command string) bool {
	switch command {
	case "dashboard", "export", "status", "watch", "auto":
		return true
	default:
		return false
	}
}
