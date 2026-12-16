# 63 - Jukebox

## Overview

A tab that lists feed entries with an audio attachment, like the website's
Jukebox tab. It uses the API v0.9.7 filters on `GET /v1/posts`: `audio=1`
for every track, or `genre=<genre>` for one genre (`genre` implies
`audio=1`; the server ignores case and treats spaces as hyphens).

Tracks play in the TUI through a background `mpv` in local mode: `P` plays
the selected track and queues the rest (see "Playback"). Over SSH, without
mpv, or with "play music in app" off, a track opens in the browser instead,
and `o` opens it there at any time.

The tab sits between `circ` and `journal` and opens with `g k`. It can be
hidden in Settings ("show jukebox tab", display group), a local-only
preference (`config.Config.HideJukeboxTab`, inverted as
`App.showJukeboxTab`). When hidden it is left out of the tab bar, arrow-key
cycling, the `g k` chord and the help legend, through the same `tabHidden`
check as Globe. See `docs/17-settings.md`.

Adding the tab is also why the `1`-`9` tab aliases are off
(`numberKeysEnabled` in `internal/ui/layout_tabs.go`): they map by position
in `menuTabs`, so a new tab shifts every number after it, and they never
covered every tab. The code stays and can be switched back on.

---

## Track cards

Each entry renders as a track card, like the website's Jukebox: the track,
not the post. The post body, post title, topics, badges and date are left
out; `enter` opens the full post in post detail, where you can reply.

```
╭──────────────────────────────────────────────────╮
│ [cover, 6 rows]            Merry Christmas (I    │
│                            Don't Wanna Fight…    │
│                            Ramones               │
│                            [punk]                │
│                                                  │
│                            @hal (3 ↩)            │
╰──────────────────────────────────────────────────╯
```

- Text: the track title (up to 2 lines, then `…`), the artist, the genre
  dimmed in brackets on its own line (cut at 20 characters), a blank row,
  and a meta line `@<author> (<n> ↩)` (replies omitted at 0, `[nsfw]` in
  front for NSFW posts).
- The card uses the first audio attachment. Posts without one are left out
  of the list (`JukeboxModel.visiblePosts`); the API filters on audio, so
  this should not happen.
- Content warnings are not shown: the Jukebox shows only the music. A
  warning covers the post, and post detail applies it (and the reveal
  setting) when the track is opened.

### Cover

`jukeboxCover` follows the website's `coverFor`:

1. the attachment's `cover` (set on `latex` tracks);
2. else the YouTube thumbnail `https://img.youtube.com/vi/<id>/mqdefault.jpg`
   (320x180). `music.youtube.com` links are rewritten to `www.youtube.com`
   here only, not in `youtube.ExtractVideoID`, which also gates `/song`. The
   video ID must match `[A-Za-z0-9_-]{11}`;
3. else a built-in music note (`builtin:music-note`), drawn locally.

A cover that fails to load draws a placeholder instead of leaving the
column blank:

| Failure | Shows | Retried |
|---|---|---|
| Server answers 404 (video removed) | Note with a red diagonal strike (`builtin:music-note-gone`) | No |
| Network error, timeout, other status | Plain note | After the 60 s inline image cooldown; the real cover replaces the note |

Both notes go through dithering and the image colour settings like any
cover. Covers are scaled up to fill their box, unlike other inline
thumbnails. Both behaviours come from `InlineImageSlot.Cover`.

### Card size and when covers are drawn

| Situation | Card |
|---|---|
| Images on, Kitty or iTerm2 | Cover column, 6 rows inside |
| Images on, Sixel with a reported cell size | Cover column, 6 rows inside |
| Images on, Sixel without a reported cell size | Text-art note in the cover column, 6 rows inside, nothing fetched |
| Images off, no graphics protocol, SSH session, or narrower than 60 columns | Text only, 3 to 5 lines, no blank row |

Covers are only drawn where their size is exact: Kitty and iTerm2 fit the
image into cells, and Sixel draws real pixels from the cell size the
terminal reports (`imgview.TerminalCellPixelSize`). Without that size the
encoder guesses 10x20 px and a cover could spill past its box, so the
Jukebox draws none (`SharedConfigMsg.ImageSizeUncertain`). Because of that,
cards need no spare rows below the cover, unlike feed images.

The cover column is 27 columns plus a 2-column gap. A 16:9 cover 6 rows tall
needs about 20 columns on Konsole (cells about 1.9:1) and 24 on Ghostty
(about 2.2:1); 27 reaches 6 rows on cells up to 2.4:1. On squarer cells the
cover is narrower and leaves blank columns before the text.

### Track blocks in posts

Post cards show their first audio attachment as a track block, the same
cover column and text column as a Jukebox card without the meta line (the
post header already names the poster): in the feed, Guilds, Topics, Search,
post detail and replies. Plan: `docs/plan-feed-track-covers.md`.

```
│ @hal  2h  ♫                                     3 replies │
│ Listening to this all week.                               │
│                                                           │
│ [cover, 6 rows]            Merry Christmas (I Don't Wa…   │
│                            Ramones                        │
│                            [punk]                         │
│                                                           │
│ #music                                                    │
```

- Order in the card: header, badges, post title, body text, one blank row,
  the track block, other attachment lines, topics. In post detail the
  event box follows the block. An audio-only post still gets the blank row.
- Title, artist and `[genre]` on its own line, as in the Jukebox card.
- Only the first audio attachment becomes a block, as on the website;
  further ones keep their `[AUDIO]` line.
- A content warning hides the block with the rest of the post until it is
  revealed; no cover is fetched while hidden.
- Covers, placeholders, sizes and the text-only and text-art cases are the
  same as for Jukebox cards. A reply's block is indented with the reply,
  and the 60-column rule uses the card's own width.
- Code: `appendAttachments` (`internal/ui/screens/render.go`), used by
  `renderPostBody` (feed and `RenderPost`), `renderFullPost` and
  `renderReply`. It trims the body first and counts the cover's row from
  the body's final height, so spliced image bands and the "more lines" row
  are included. Cover slots are keyed `<screen prefix>:<id>:cover`.

---

## Controls

| Key | Action |
|---|---|
| `↑`/`↓`, `j`/`k` | Move the selection; at the bottom, load the next page |
| `pgup` / `pgdown` | Move by a page |
| `↑` at the top | Refresh from the first page |
| `enter` | Open the post |
| `P` | Play the selected track and queue the rest (see "Playback") |
| `o` / `O` | Open a link from the selected post (the track URL included) |
| `f` | Filter by genre: opens a prompt prefilled with the current genre; empty clears it |

---

## Behaviour

- Loads the first page on the first visit, like the other tabs. No background
  polling.
- The active genre shows above the list, for example `genre: ambient`.
- Empty states: "no tracks yet", or "no tracks in genre <genre>" with a
  filter.
- NSFW filtering and muted topics apply as in the feed. `hideAudioInFeed`
  does not: it is a feed setting, and every Jukebox entry has audio.
- When filtering leaves the visible list shorter than the screen and more
  pages exist, the next page loads by itself. This is checked in `App.step`
  for the active screen (feed and Jukebox), because filter settings reach
  screens through `broadcastConfig`, which drops the commands screens return.
- Pages carry the genre they were fetched for. A page that arrives after the
  genre changed is dropped (`JukeboxModel.SetPosts` / `AppendPosts`).
- The genre prompt is an app-level modal (`PathPromptModel`, like the attach
  URL prompt), so typing a genre never triggers global keys such as `t`
  (theme).

---

## Playback

Local mode only, on Linux, macOS and Windows (macOS and Windows not tried
on hardware). Needs
`mpv` on PATH, and `yt-dlp` for YouTube tracks; latex.gg MP3s play without
it. Plan, spike results and design notes: `docs/plan-mpv-player.md`.

### Starting

| Where | `P` plays | Then |
|---|---|---|
| Jukebox | The selected track | The rest of the list, then further pages of the Jukebox's genre at the time `P` was pressed |
| Feed | The selected post's first track | Nothing |
| Post detail | The post's first track (not replies') | Nothing |

`P` always replaces the queue. Guilds keeps `P` for promote; other screens
have no `P`.

### The queue

- Built from the Jukebox list as shown: NSFW and muted-topic filters
  apply, posts with two tracks give both.
- When the current track is within 2 of the end, the next page of the
  queue's genre is fetched and appended with the same filters. A page that
  is all filtered out leads to the next one.
- Refreshing the Jukebox or changing its genre does not touch a running
  queue; it keeps fetching its own genre. Pages fetched for an earlier queue
  are dropped.
- A failed page fetch stops the queue growing until the next `P`.
- Only YouTube hosts (`youtube.com`, `www.`, `m.`, `music.youtube.com`,
  `youtu.be`) and `latex.gg` are played; other tracks are left out.

### Keys

Work on every tab, except Login. While a text box has focus only `ctrl+y`
works, so in cIRC and C-Mail conversations that is the only one.

| Key | Action |
|---|---|
| `s` / `ctrl+y` | Pause / resume |
| `S` | Stop and clear the queue |
| `<` / `>` | Previous / next track |
| `[` / `]` | Volume down / up by 5 |

### Now-playing bar

In the row under the tab bar, centred, one block in reverse video of the
theme's highlight colour:

```
 ⏮  ⏸  ⏭   [punk]  Merry Christmas (I Don't Wanna Fight Tonight) · Ramones   1:12 / 3:05   vol 100
```

- ▶ replaces ⏸ while paused; "loading…" precedes the title while a track
  loads.
- `[genre]` is the queue's genre, shown on every tab; none for a Feed or
  post detail track, or an unfiltered Jukebox.
- On the Feed, the "↑ load N new entries ↑" label stays on the left and the
  bar moves right to clear it; when the row is too narrow for both, only the
  label shows.
- When narrow, volume is dropped first, then the time, then the title is
  cut. It never wraps.

### Failures

| Case | What happens |
|---|---|
| mpv not on PATH | Toast, the track opens in the browser |
| SSH session | Toast "Playback is disabled in SSH sessions" |
| Track host not allowed | Toast "this track can't be played here" |
| Stream opened but nothing played | Loaded once more without a toast; a second failure counts as a failed track |
| yt-dlp error (removed, private) | Toast "track failed: …", next track |
| yt-dlp missing | Playback stops: "yt-dlp not found, install it to play YouTube tracks" |
| 3 tracks in a row fail (for example an outdated yt-dlp, no network) | Playback stops: "stopped after 3 failed tracks: …" |

A track that starts playing resets the failure count, and so does `P`.
With `"debug": true` in the config, mpv's warnings and every failed track
go to the debug log.

### Setting

"play music in app" in the Settings "media" group (local-only, on by
default; config `noAudioPlayback`). Off: `P` opens the track in the
browser, the player keys are not bound, and the help section and `P`
hints are hidden. Turning it off while a track plays stops it. See
`docs/17-settings.md`.

### Process

On Linux and macOS mpv runs with `--input-ipc-client=fd://3` on a
close-on-exec socketpair: no socket file. On Windows it gets
`--input-ipc-client=handle://N`, the client end of a named pipe that only
the current user can open and that is connected before mpv starts; mpv.exe
is started rather than the mpv.com console wrapper, without a window. Either
way mpv quits when the TUI exits or is killed. It starts on
the first `P` and stays idle between tracks. Code: `internal/player`
(process, IPC, queue), `internal/ui/playback.go` (keys, queue pages, bar),
`internal/ui/musicplayer.go` (the interface App uses, faked in tests).

---

## Data flow

| Step | Code |
|---|---|
| Card | `renderJukeboxCard(post, selected, width, coverMode)` in `internal/ui/screens/jukebox.go`, built from `trackLayout`, `trackLines` and `trackBlock` (shared with post cards) |
| Image slot | `visibleSlot` (`internal/ui/screens/inlineimage.go`): covers get a 27x6 box, a 6-row visibility check and a `:cover` key; body images keep the full-width band |
| Cover URL | `jukeboxCover(attachment)` |
| Cover fetch and placeholders | `App.fetchInlineImageCmd` (`internal/ui/app.go`), `imgview.HTTPStatusError`, built-in images in `internal/ui/imgview/builtin.go` |
| First load / refresh / genre change | `LoadJukeboxMsg` -> `loadJukeboxCmd` -> `jukeboxLoadedMsg{genre}` -> `JukeboxModel.SetPosts` |
| Next page | `LoadMoreJukeboxMsg` -> `loadJukeboxPageCmd` -> `jukeboxPageMsg{genre}` -> `AppendPosts` |
| Genre prompt | `f` -> `OpenGenrePromptMsg` -> `handleGenrePromptKey` -> `SetFetching(genre)` + `loadJukeboxCmd` |
| API | `Client.GetJukebox(genre, cursor)`: `GET /v1/posts?limit=20&audio=1`, or `&genre=<url-escaped, trimmed genre>` |

---

## Not done

- Seek, mute, a history or up-next panel, radio, shuffle, repeat.
- `P` in Guilds, Topics, Search and Bookmarks.
- A genre picker: the API has no endpoint that lists genres, so the genre is
  typed.
- Opening `cyberspace.online/jukebox` links in the tab (`routeURL`); they
  open in the browser.
- The tab bar does not truncate. With Jukebox it renders about 142 columns
  (about 131 before), so on narrower terminals the right end is cut off.
  This predates the Jukebox tab.
