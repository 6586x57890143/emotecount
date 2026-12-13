# countard

Counts every emote spammed in a Kick stream's chat, both native Kick emotes and 7TV, and shows it live in your terminal. You get a per-chatter leaderboard and exports in CSV, PNG and JSON.

Everything runs on your own computer. There's no server, no account, no database and nothing to configure. countard only reads public chat from Kick and the emote list from 7TV.

## Setup

1. Download the file for your system from the [latest release](../../releases/latest):
   - Windows: `countard-windows-amd64.exe`
   - Mac (Apple Silicon): `countard-darwin-arm64`. Intel Macs: `countard-darwin-amd64`
   - Linux: `countard-linux-amd64`
2. Put it in its own folder. Recordings are saved in a `sessions` folder next to it.
3. Run it:
   - **Windows:** double-click it. If SmartScreen warns you, click *More info → Run anyway*.
   - **Mac/Linux:** in a terminal, `chmod +x countard-*` and then `./countard-darwin-arm64`. On a Mac, if it's blocked, run `xattr -d com.apple.quarantine countard-*` first.

That's it. A menu opens. Type a channel name (or paste a Kick URL) and press Enter. If the channel is offline, countard waits for the stream to start and then records all of it from the beginning.

Press **Ctrl+C** to stop. Your counts are saved, and running the same channel again carries on where it left off.

## Menu

| Key | Does |
|---|---|
| channel name or URL | Record that channel's current or next stream |
| `a` | Auto-record every future stream of a channel, one after another |
| `1`–`4` | Open a past recording |
| `r` | Browse more past recordings |
| `q` | Quit |

## Results

Each stream gets its own folder in `sessions/`, updated while recording and finalized when the stream ends:

| File | Contents |
|---|---|
| `emotes.csv` | Every emote with its count |
| `chatters.csv` | Messages and emotes per chatter |
| `emotes.png` | Chart of the top 30 emotes |
| `summary.json` | Totals, stream start/end and any notes about gaps |
| `export.zip` | All four of the above in one file |
| `messages.jsonl` | The raw recorded chat (used to resume) |

## Command line (optional)

```sh
countard <channel>                     # record (same as typing it in the menu)
countard auto <channel>                # record every future stream
countard dashboard --out sessions/<x>  # view a recording without recording
countard export --out sessions/<x>     # rebuild the CSV/PNG of a stopped recording
countard status --out sessions/<x>     # print summary.json
```

Options for recording: `--plain` (log lines instead of the dashboard), `--no-images` (hide the emote picture), `--seven-tv=false` (count native Kick emotes only), `--since 2026-10-29T00:30:00Z` (count from a set time instead of the stream start), `--vod <url>` (a past stream).

**Discord (optional):** to post the final CSV/PNG to a Discord channel when the stream ends, put a webhook URL in an environment variable and name it:

```sh
DISCORD_WEBHOOK_URL=https://discord.com/api/webhooks/... countard watch --channel <channel> --discord-webhook-env DISCORD_WEBHOOK_URL
```

## How counting works

- Each native `[emote:ID:name]` counts once per occurrence, so repeats inside one message all count. Text in reply quotes is never counted again.
- 7TV emotes match exact, case-sensitive words from the channel's set and the global set. The channel set wins on name clashes. Personal 7TV emotes aren't counted.
- Every message is saved to disk before it's counted, and duplicates are dropped by Kick message ID. A crash or restart never double-counts.
- countard records chat live and also backfills Kick's chat history to the stream start, which fills any gaps.

Counts are exact for the messages countard saw. Kick may not return messages that were deleted before they were fetched, and 7TV aliases are refreshed once a minute. `summary.json` lists any gaps it noticed.

## Build from source

Requires [Go](https://go.dev/dl/) 1.27 or newer.

```sh
go install github.com/6586x57890143/emotecount/cmd/countard@latest
# or, from a clone:
go build -trimpath ./cmd/countard
go test ./...
```

Maintainers: push a tag like `v1.0.0` and GitHub Actions publishes the downloads.

## Credits

- Kick's chat and VOD reads use its undocumented web endpoints, which may change.
- [7TV](https://7tv.app/) supplies the emote catalogs and images.
- The [UnifrakturMaguntia](https://github.com/google/fonts/tree/main/ofl/unifrakturmaguntia) font is bundled under the [SIL Open Font License](assets/OFL.txt).
