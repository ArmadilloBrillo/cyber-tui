# 63 - Jukebox

## Overview

A tab that lists feed entries with an audio attachment, like the website's
Jukebox tab. It uses the API v0.9.7 filters on `GET /v1/posts`: `audio=1`
for every track, or `genre=<genre>` for one genre (`genre` implies
`audio=1`; the server ignores case and treats spaces as hyphens).

The TUI has no audio output, so there is no playback. A track opens in the
browser with `o`, the same as from the feed. Local playback through `mpv` is
in the backlog (`docs/00-youtube-audio-player-idea.md`); it cannot work over
SSH.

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

## Controls

| Key | Action |
|---|---|
| `↑`/`↓`, `j`/`k` | Move the selection; at the bottom, load the next page |
| `pgup` / `pgdown` | Move by a page |
| `↑` at the top | Refresh from the first page |
| `enter` | Open the post |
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

## Data flow

| Step | Code |
|---|---|
| First load / refresh / genre change | `LoadJukeboxMsg` -> `loadJukeboxCmd` -> `jukeboxLoadedMsg{genre}` -> `JukeboxModel.SetPosts` |
| Next page | `LoadMoreJukeboxMsg` -> `loadJukeboxPageCmd` -> `jukeboxPageMsg{genre}` -> `AppendPosts` |
| Genre prompt | `f` -> `OpenGenrePromptMsg` -> `handleGenrePromptKey` -> `SetFetching(genre)` + `loadJukeboxCmd` |
| API | `Client.GetJukebox(genre, cursor)`: `GET /v1/posts?limit=20&audio=1`, or `&genre=<url-escaped, trimmed genre>` |

---

## Not done

- Playback (see above).
- A genre picker: the API has no endpoint that lists genres, so the genre is
  typed.
- Opening `cyberspace.online/jukebox` links in the tab (`routeURL`); they
  open in the browser.
- The tab bar does not truncate. With Jukebox it renders about 142 columns
  (about 131 before), so on narrower terminals the right end is cut off.
  This predates the Jukebox tab.
