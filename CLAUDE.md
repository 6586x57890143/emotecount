# countard

## What this is

A local Go CLI that records a Kick stream's chat and counts native Kick and 7TV emotes.
It has a live terminal dashboard and CSV/PNG/JSON exports in `sessions/<channel>-<start>/`.
There's no server, web UI or database. The root package is the library, and
`cmd/countard` is the CLI.

## Commands

```sh
go build -trimpath ./cmd/countard
go test ./...
go vet ./...
gofmt -l .
```

Release: push a `v*` tag; `.github/workflows/release.yml` builds and publishes binaries.
