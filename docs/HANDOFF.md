# Handoff

## Current state

`main` is the only branch. It's a local-only CLI: the browser dashboard (`serve`, `web/`),
Docker/compose, Postgres storage and the Skua bot integration were removed, so that
anyone can download one binary and run it. Persistence is the local JSONL journal
plus an OS file lock.

## Last milestone

- Removed the web, Docker, Postgres and Skua code, and their dependency on pgx.
- Renamed the CLI package from `cmd/emotecount` to `cmd/countard`, so `go install` gives `countard`.
- When the program is double-clicked, it waits for Enter after an error.
- Added a release workflow that builds Windows/macOS/Linux binaries on `v*` tags.
- Rewrote the README for non-developers.

## Deliberately not done

- No code signing, so Windows SmartScreen and macOS Gatekeeper warn on first run.
- The Discord webhook is kept as an opt-in flag and isn't exposed in the menu.
