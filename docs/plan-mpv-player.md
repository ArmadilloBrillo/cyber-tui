# Plan: play Jukebox tracks through mpv

Branch: `feature/mpv-player`, from `dev`.

## Status

All phases done (2026-12-15): merged in PR #242, follow-ups (stop on
missing yt-dlp and after 3 failed tracks, the "play music in app" setting,
`P` on the Feed and post detail) in PR #243. Changes after the live check
are noted in the sections below. Final description: `docs/63-jukebox.md`,
"Playback".

## Goal

Play Jukebox tracks from the TUI in local mode: a background `mpv` process
controlled over its JSON IPC, a one-line now-playing bar, and keys for
play, pause, stop, next, previous and volume. Over SSH there is no
playback (opening links is disabled there as well).

Replaces the proposal in `docs/00-youtube-audio-player-idea.md` (fixed
`/tmp` socket, `p` and space keys, which are taken).

## Website reference (Nuxt bundle, 2026-12-15)

- Two origins: `youtube` (watch URL, played with the YouTube IFrame API)
  and `latex` (`https://latex.gg/share/<id>.mp3`, played with one shared
  HTML5 `Audio`).
- One persistent player bar. Clicking a track in a list plays it and makes
  the rest of the visible list the queue; infinite scroll appends to the
  queue when the list context matches. When a track ends, `playNext()`.
- History for "previous", capped at 50, kept in `localStorage`. Current
  track and queue are restored paused after a reload.
- A YouTube error skips to the next track only in Radio; elsewhere playback
  stops. An audio error pauses.
- Controls: play/pause, seek, volume and mute, prev, next, a "History & Up
  Next" panel, open on YouTube / latex.gg, link to the post. Keys `p`,
  left arrow, right arrow.
- Radio: 16 fixed stations, shuffled, topped up below 5 queued tracks.
- No play reporting to the server was found (grep only).

## Why mpv

| Option | Verdict |
|---|---|
| mpv + yt-dlp over JSON IPC | Chosen: no build change, Linux/macOS/Windows, YouTube through ytdl_hook, latex MP3s with the same code |
| beep/oto (pure Go) | YouTube still needs yt-dlp and ffmpeg; we would write a player |
| libmpv (cgo) | Release builds cross-compile without cgo (`.github/workflows/release.yml`) |
| ffplay | No IPC; pause only by SIGSTOP (no Windows equivalent) |
| MPD, VLC rc, mplayer | Nothing gained over mpv |

Prior art driving mpv over IPC: ytfzf, youtube-tui, vimyt (Bubble Tea),
go-musicfox (one of its engines).

## mpv interface

Manual: https://mpv.io/manual/stable/#json-ipc

- Start once, on the first play, and keep it running idle:
  `mpv --idle=yes --vid=no --sid=no --ytdl-format=bestaudio/best --terminal=no --no-config --input-ipc-client=fd://3`
  with one end of a `socketpair` in `cmd.ExtraFiles`. No socket file, no
  path another local user can connect to (the protocol has no auth and its
  `run` command executes programs). mpv quits when the connection closes
  (manual, `--input-ipc-client`), which covers a crash of the TUI. The
  manual gives no minimum version; 0.33 per interface-changes.rst, to
  confirm in Phase 1. `--ytdl-format` because `--vid=no` alone may still
  fetch video; `--sid=no` because ytdl_hook otherwise fetches subtitles.
- File descriptors, which the crash guarantee depends on:
  - Our end must be close-on-exec, or it leaks into children such as
    `xdg-open` (and the browser it starts) and mpv never sees EOF. Linux:
    `SOCK_CLOEXEC`. macOS has no such flag: create the pair and call
    `syscall.CloseOnExec` while holding `syscall.ForkLock`.
  - Close mpv's end in the parent after `Start`, or our reader never sees
    EOF when mpv dies.
  - `cmd.Wait()` in a goroutine to reap mpv.
- `cmd.Stdin/Stdout/Stderr` left nil (null device) and `--terminal=no`, so
  mpv never touches the TTY. `Setpgid` so a terminal Ctrl-C does not reach
  it.
- One reader goroutine, `bufio.Scanner` with a raised buffer, one JSON
  object per line. Writes under a mutex with increasing `request_id`.
- `observe_property` on `time-pos`, `duration`, `pause`, `idle-active`.
  Title and artist come from the attachment, volume is set by us. After a
  file change `time-pos` can arrive with no `data`: treat as unknown.
- Stale events: the `loadfile` reply carries the new `playlist_entry_id`
  (seen in Phase 1). Only act on an `end-file` whose id equals the latest
  reply's id, and ignore `eof`/`error` while a `loadfile` is unanswered.
  Otherwise an `eof` for track A arriving after `loadfile B` advances the
  queue to C and B is skipped.
- `end-file`: `eof` plays the next queued track; `error` shows a toast
  and plays the next one. The toast text is the last `ytdl_hook` error
  line starting with `ERROR:` (from `request_log_messages error`), for
  example "This video is unavailable"; else `file_error`, which for a
  failed YouTube track is only "unrecognized file format". `stop`, `quit` and `redirect` do nothing.
- Each track is `loadfile <url> replace`. The queue lives in Go, so no
  version-dependent `append-play` flags.
- The player handles `eof` itself (Bubble Tea is not in that loop). It
  keeps its state under a mutex and signals changes on a size-1
  `chan struct{}` with non-blocking sends, so the UI reads the latest
  state, a slow UI never blocks the reader, and no update is lost to
  render throttling.
- Hand-rolled client (about 150 lines). DexterLB/mpvipc and the others
  only dial a socket path.
- Availability: `exec.LookPath("mpv")`. Without it, `P` shows a toast and
  opens the track with `urlutil.OpenURL`. `yt-dlp` is not checked: latex
  tracks play without it, and a YouTube failure arrives as an `end-file`
  error.

## TUI design

### Package

`internal/player`: `Player` with `Play(queue, index)`, `TogglePause()`,
`Stop()`, `Next()`, `Prev()`, `Volume(delta)`, `State()`, `Close()`, and
the change channel. The value is built in `cmd/cyber-tui/main.go` (no
process yet; mpv starts on the first play), passed in with
`app.WithPlayer(p)`, and closed with `defer p.Close()` in main. A player
created inside `Update` would be unreachable from main: `p.Run()`'s model
is discarded (`main.go:189`).

### SSH

Off when `App.ephemeral` (`internal/ui/app.go:636`), the same gate as copy,
the URL opener and desktop notifications. No player is passed in SSH mode.
`P` shows the toast "Playback is disabled in SSH sessions"; the other
player keys do nothing.

### Updates into Bubble Tea

The cmail/cIRC pattern (`waitForDM`, `internal/ui/screens/cmail.go:142`):
a `tea.Cmd` blocks on the player's change channel and is re-armed after
each signal. The handler reads `State()` and stores it on App for the bar.
While playing, a 1 s `tea.Tick` refreshes the elapsed time instead of
forwarding every `time-pos` event.

### Now-playing bar

In the blank separator row under the tab bar (`renderFeedPendingBar`,
`internal/ui/layout_tabs.go:194`). It takes no content height and does not
move inline images. On Feed the "N new entries" label wins while it is
shown.

```
♫ Merry Christmas (I Don't Wanna Fight Tonight) · Ramones   1:12 / 3:05   vol 60
⏸ Merry Christmas (I Don't Wanna Fight Tonight) · Ramones   1:12 / 3:05   vol 60
♫ loading…
```

Title and artist come from the attachment, not `media-title`. Truncated to
the width; time and volume are dropped first when narrow.

After the live check (2026-12-15) the bar became
`⏮  ⏸  ⏭   [genre]  Title · Artist   1:12 / 3:05   vol 60` (▶ in the
middle while paused), drawn as one block in reverse video of the theme's
highlight colour with a space of padding on each side, and centred on the
row beside the feed's new-entries label.

### Keys

All are unused on every screen today (`P` is promote on Guilds, so it is
dispatched only when the Jukebox is active). Global, so the bar can be
driven from any tab; ignored while an input has focus, except the ctrl
twin. Login has no focused-input case in `HasFocusedInput`
(`internal/ui/layout_tabs.go:108`), so the keys also check
`a.active != screenLogin`, like the other global keys. cIRC and C-Mail
detail views keep compose focused, so only `ctrl+y` works there.

| Key | Action |
|---|---|
| `P` (Jukebox) | Play the selected track; queue the rest of the list after it |
| `P` (Feed, Post Detail) | Play the selected post's track only; nothing follows (added 2026-12-15) |
| `s` / `ctrl+y` | Pause / resume (`ctrl+y` also while typing) |
| `S` | Stop and clear the queue |
| `>` / `<` | Next / previous |
| `]` / `[` | Volume up / down by 5 |

`ctrl+y` joins the focused-input bypass list (`internal/ui/app.go:1256`)
and `hardBreakReserved` (`internal/ui/screens/hardbreak.go:20`). Keys go in
`helpLines` and `screenHints` (`internal/ui/layout_tabs.go`).

### Queue

- `P` snapshots every visible track (`JukeboxModel.visiblePosts()`; a new
  exported method returns the audio attachments, all of them for posts
  with several) and starts at the selected one. The queue is a slice plus
  a cursor: `>` is cursor+1, `<` is cursor-1. A genre change or refresh
  does not touch a running queue.
- The queue fetches its own pages (changed after the live check,
  2026-12-15; the first version stopped at the end of the snapshot, which
  ran out quickly when skipping from other tabs):
  - `P` records the Jukebox's genre ("" for all) and the cursor of its next
    page. Pressing `P` again replaces the queue and starts over with the
    genre the Jukebox shows then.
  - When the current track is within 2 of the end, the App fetches the
    next page of that genre (`GET /v1/posts?audio=1` or `?genre=`) and
    appends its tracks, with the Jukebox's NSFW and muted-topic filters
    (`screens.JukeboxTracks`). A page that is all filtered out leads to the
    next fetch.
  - Refreshing the Jukebox tab or changing its genre does not touch a
    running queue, which keeps fetching its own genre.
  - A failed fetch stops the queue growing until the next `P` (no retry).
- The bar shows the queue's genre in brackets after the controls, on every
  tab, so it stays visible when the title is cut.

### Input safety

`Src` is user content. `urlutil.HTTPURL` (`internal/ui/urlutil/open.go:16`)
already rejects mpv protocols (`av://`, `lavfi://`, `file://`, `edl://`,
`memory://`) and a leading `-`, and arguments sent over IPC are not option
parsed; ytdl_hook passes `--` before the URL. Still, any http URL would
make mpv or yt-dlp fetch from the user's machine (localhost, the LAN, a
playlist). So only:

- `origin == youtube` with host `youtube.com`, `www.`, `m.`,
  `music.youtube.com` or `youtu.be`;
- `origin == latex` with host `latex.gg`.

Other tracks are skipped when the queue is built.

### Shutdown

`defer p.Close()` in `cmd/cyber-tui/main.go`, and `Stop()` where the
session ends (`sessionGen++`, `internal/ui/app.go:3132`, which covers the
logout paths including the unauthorized handler). The socketpair makes mpv
quit by itself if the TUI dies without calling `Close`.

## Phases

Each phase is tested and shown before the next starts.

### Phase 1: spike against a real mpv

Install mpv, yt-dlp (and Deno if yt-dlp asks for it). A throwaway
`go run` program: start mpv over the socketpair, play one YouTube and one
latex track, pause, volume, read events, kill -9 the parent while a browser
started by it is still open and confirm mpv exits. Also check:

- delay from `loadfile` to first audio for YouTube;
- whether the `loadfile` reply carries `playlist_entry_id`;
- whether `observe_property` sends an initial value;
- the installed mpv version accepts `fd://`;
- on macOS (if available), whether mpv shows a Dock icon with `--vid=no`.

Expect the design to change after this.

### Phase 1 results (2026-12-15)

mpv 0.41.0, yt-dlp 2026.12.12, no Deno, Linux (PipeWire). Spike outside
the repo, real tracks from `GET /v1/posts?audio=1` (49 YouTube, 1 latex
in 50 posts).

| Check | Result |
|---|---|
| Start over `socketpair` + `--input-ipc-client=fd://3` | Works on 0.41.0 |
| `loadfile` reply | `{"data":{"playlist_entry_id":N}}` |
| `observe_property` initial value | Sent at once (no `data` while nothing is loaded) |
| YouTube, `loadfile` to `file-loaded` | About 2.0 s |
| latex MP3, same | 0.6 to 0.7 s; `--ytdl=no` makes no difference |
| Skip while a YouTube track plays | Next track loaded 5.2 s later (seen once); from idle 0.7 s |
| Rapid `loadfile B`, `loadfile C` | B never starts while a track plays (no events); from idle B gets `start-file` then `end-file stop` |
| Natural end | `end-file reason eof`, then `idle` |
| Removed video | `ytdl_hook` errors "ERROR: [youtube] <id>: This video is unavailable", then `end-file reason error`, `file_error` "unrecognized file format" |
| Pause, `add volume` | Work; `pause` change event follows |
| Deno missing | No warning, YouTube plays (for now) |
| kill -9 of the parent with a long-lived child (stand-in for a browser) | mpv exits within 1 s; the child holds only `/dev/null` fds |
| macOS Dock icon | Not tested, no Mac |

### Phase 2: `internal/player`

Process start over the socketpair, IPC client, event parsing, queue and
cursor, the origin/host allowlist. Tests against a fake mpv: a goroutine
on the other end of the socketpair speaking the protocol (queue advance on
`eof`, toast state and advance on `error`, a stale `eof` after `Next` does not skip a
track, prev and next at the ends, reader exits when the fake closes).

### Phase 3: App wiring and bar

`P` on Jukebox, global keys, the SSH gate, the waiting `tea.Cmd`, the bar,
shutdown hooks, the toast when mpv is missing. Tests: bar rendering at
several widths, keys ignored over SSH, on Login and while typing (except
`ctrl+y`), `P` on Guilds still promotes, queue snapshot and start index.

### Phase 4: live check

Ghostty and Konsole: play through a genre, auto-advance, a removed video,
a latex track, pause across tab switches, quit while playing, kill -9 the
TUI, resize, mpv missing from PATH, Sixel covers on Konsole while scrolling
with the bar ticking.

### Phase 5: docs

`docs/63-jukebox.md` (Playback section, Controls table),
`docs/00-youtube-audio-player-idea.md` (replace with a pointer),
`docs/00-project-reference.md`, README dependencies.

## Out of scope

- Windows: added later (`start_windows.go`) with an inherited pipe handle
  (`--input-ipc-client=handle://N`) and no Job Object, relying on mpv
  quitting when the pipe closes. Not tried on Windows.
- Seek, mute, a history/up-next panel, Radio, shuffle, repeat.
- Play from feed, post detail, cIRC and C-Mail track blocks.
- Restoring the queue after a restart; a saved volume.
- Audio over SSH (PulseAudio forwarding: client setup, Linux only).

## Edge cases to check

- `P` before mpv has started: first play starts mpv, the bar shows
  "loading…" until `media-title` or `time-pos` arrives.
- A YouTube error (removed, age-restricted, outdated yt-dlp): toast with
  the reason, then the next track. A queue of only broken tracks ends
  after the last one, it does not loop.
- mpv dies on its own (crash, killed): the reader sees EOF, the bar clears,
  the next `P` starts a new mpv.
- `S` then `>`: queue is empty, nothing happens.
- `<` at the start of history and `>` at the end of the queue: nothing.
- Logout while playing: playback stops.
- Many quick `>` presses: each sends one `loadfile replace`; stale
  `end-file` events are ignored (see mpv interface), so no track is
  skipped twice.
- A queued track whose post is later muted or filtered: plays anyway, it
  was in the snapshot.
- A track with a disallowed origin or host: left out of the queue; `P` on
  it shows a toast.
- Typing `s`, `[` and so on in the Login form does not reach the player.
- Narrow terminal: bar truncates, never wraps.

## Decisions (agreed 2026-12-15)

1. A broken track shows a toast and skips to the next one (the website
   only skips in Radio).
2. Player keys work from every tab.
