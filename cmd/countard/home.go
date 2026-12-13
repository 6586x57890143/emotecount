package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	ec "github.com/6586x57890143/emotecount"
)

type savedSession struct {
	dir    string
	report ec.Report
}

// home opens an active recording directly. When only completed sessions exist,
// it presents recent recordings and accepts a new channel to start recording.
func home(ctx context.Context) error {
	sessions := listSessions("sessions")
	var active *savedSession
	for _, session := range sessions {
		if session.report.Status == "running" && time.Since(session.report.GeneratedAt) < 90*time.Second {
			active = &session
			break
		}
	}
	if !terminalInput() {
		if active != nil {
			return openDashboardWithImages(ctx, active.dir, true)
		}
		return errors.New("no active recording; run countard <kick channel> to start one")
	}

	reader := bufio.NewReader(os.Stdin)
	for {
		printHomeMenu(sessions, active)
		if active != nil {
			fmt.Print("\n  Choose  › ")
			choice, err := reader.ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			switch strings.ToLower(strings.TrimSpace(choice)) {
			case "", "d":
				return openDashboardWithImages(ctx, active.dir, true)
			case "n":
				channel, err := promptChannel(reader, "Channel or Kick URL to record: ")
				if err != nil {
					return err
				}
				if channel == "" {
					continue
				}
				return runArgs(ctx, []string{"watch", "--channel", channel, "--wait"})
			case "a":
				channel, err := promptChannel(reader, "Channel or Kick URL to auto-record: ")
				if err != nil {
					return err
				}
				if channel == "" {
					continue
				}
				return autoRecord(ctx, []string{channel})
			case "r":
				return browseSessions(ctx, reader, sessions)
			case "q", "quit":
				return nil
			default:
				fmt.Println("Choose Enter, n, a, r, or q.")
			}
			continue
		}
		fmt.Print("\n  Choose  › ")
		value, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		value = strings.TrimSpace(value)
		if value == "q" || value == "quit" {
			return nil
		}
		if value == "n" || value == "new" {
			channel, err := promptChannel(reader, "Channel or Kick URL to record: ")
			if err != nil {
				return err
			}
			if channel == "" {
				continue
			}
			return runArgs(ctx, []string{"watch", "--channel", channel, "--wait"})
		}
		if value == "" && errors.Is(err, io.EOF) {
			return nil
		}
		if strings.HasPrefix(strings.ToLower(value), "a ") {
			return autoRecord(ctx, []string{strings.TrimSpace(value[2:])})
		}
		if strings.EqualFold(value, "a") {
			channel, err := promptChannel(reader, "Channel or Kick URL to auto-record: ")
			if err != nil {
				return err
			}
			if channel == "" {
				continue
			}
			return autoRecord(ctx, []string{channel})
		}
		if strings.EqualFold(value, "r") {
			return browseSessions(ctx, reader, sessions)
		}
		if index, parseErr := strconv.Atoi(value); parseErr == nil {
			if index > 0 && index <= min(5, len(sessions)) {
				return openDashboardWithImages(ctx, sessions[index-1].dir, true)
			}
			fmt.Println("Choose one of the listed session numbers.")
			continue
		}
		if value == "" {
			fmt.Println("Enter a channel name or Kick URL.")
			continue
		}
		return runArgs(ctx, []string{"watch", "--channel", value, "--wait"})
	}
}

func printHomeMenu(sessions []savedSession, active *savedSession) {
	reset, mint, dim, lilac := "\x1b[0m", "\x1b[38;2;101;231;181m", "\x1b[38;2;136;155;176m", "\x1b[38;2;187;151;255m"
	if !terminalInput() || !ec.TerminalSupported() {
		reset, mint, dim, lilac = "", "", "", ""
	}
	fmt.Println()
	for _, line := range ec.WordmarkLines() {
		fmt.Println("    " + line + reset)
	}
	fmt.Println("   " + dim + "KICK STREAM ARCHIVE" + reset)
	fmt.Println("  ╭──────────────────────────────────────────────────────────────────╮")
	if active != nil {
		fmt.Printf("  │  %s● LIVE%s  %-57s │\n", mint, reset, active.report.Config.Channel)
		fmt.Println("  ├──────────────────────────────────────────────────────────────────┤")
		fmt.Printf("  │  %s[ enter ]%s  Open live dashboard                                  │\n", mint, reset)
		fmt.Printf("  │  %s[   n   ]%s  Record a channel                                     │\n", lilac, reset)
		fmt.Printf("  │  %s[   a   ]%s  Auto-record every future stream                      │\n", lilac, reset)
		fmt.Printf("  │  %s[   r   ]%s  Browse recent recordings                             │\n", dim, reset)
	} else {
		fmt.Printf("  │  %sYOUR RECORDINGS%s%-48s │\n", mint, reset, "")
		fmt.Println("  ├──────────────────────────────────────────────────────────────────┤")
		if len(sessions) == 0 {
			fmt.Println("  │  No recordings yet. Start with a Kick channel or URL.             │")
		} else {
			for i, session := range sessions[:min(4, len(sessions))] {
				state, color := sessionStatus(session.report.Status, mint, lilac, dim, reset)
				line := fmt.Sprintf("  %s[%d]%s  %-23s  %s · %s messages", lilac, i+1, reset, session.report.Config.Channel, state, strconv.FormatInt(session.report.Messages, 10))
				fmt.Printf("  │%-68s│\n", padMenu(line, 68))
				_ = color
			}
		}
		fmt.Println("  ├──────────────────────────────────────────────────────────────────┤")
		fmt.Printf("  │  %s[   n   ]%s  Record a channel now                                 │\n", lilac, reset)
		fmt.Printf("  │  %s[   a   ]%s  Auto-record every future stream                      │\n", lilac, reset)
	}
	fmt.Printf("  │  %s[   q   ]%s  Quit                                                 │\n", dim, reset)
	fmt.Println("  ╰──────────────────────────────────────────────────────────────────╯")
	if active == nil && len(sessions) > 0 {
		fmt.Println(dim + "   Enter a number to open a recording." + reset)
	}
}

func sessionStatus(status, mint, lilac, dim, reset string) (string, string) {
	switch status {
	case "final":
		return mint + "◆ ENDED" + reset, mint
	case "stopped":
		return lilac + "◇ SAVED" + reset, lilac
	default:
		return mint + "● LIVE" + reset, mint
	}
}

func padMenu(value string, width int) string {
	plain := strings.ReplaceAll(value, "\x1b[0m", "")
	for i := strings.Index(plain, "\x1b["); i >= 0; i = strings.Index(plain, "\x1b[") {
		_ = i
		break
	}
	return value + strings.Repeat(" ", max(0, width-len(strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\x1b[38;2;101;231;181m", ""), "\x1b[38;2;187;151;255m", "")))))
}

func listSessions(root string) []savedSession {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	sessions := make([]savedSession, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		report := ec.ReadLatestReport(dir, ec.Report{})
		if report.Config.Channel != "" {
			sessions = append(sessions, savedSession{dir: dir, report: report})
		}
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].report.GeneratedAt.After(sessions[j].report.GeneratedAt)
	})
	return sessions
}

func promptChannel(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	value, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

func browseSessions(ctx context.Context, reader *bufio.Reader, sessions []savedSession) error {
	if len(sessions) == 0 {
		fmt.Println("No saved recordings yet.")
		return nil
	}
	for i, session := range sessions[:min(10, len(sessions))] {
		state := map[string]string{"final": "ended", "stopped": "saved"}[session.report.Status]
		if state == "" {
			state = "live"
		}
		fmt.Printf("  %d. %-22s  %s · %d messages\n", i+1, session.report.Config.Channel, state, session.report.Messages)
	}
	fmt.Print("Recording number (blank to return): ")
	value, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	index, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return nil
	}
	if index < 1 || index > min(10, len(sessions)) {
		return errors.New("recording number is out of range")
	}
	return openDashboardWithImages(ctx, sessions[index-1].dir, true)
}

func terminalInput() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
