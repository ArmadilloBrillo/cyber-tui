# 17 — Settings

## Overview

User preferences are fetched from the API on login via `GET /v1/settings` and stored in `App.settings`. Settings are broadcast to all screens via `SharedConfigMsg` so they can respond to user preferences (content filtering, display format, etc.) without building a UI screen yet.

This feature aligns the codebase with API v0.3.2, which supports 13 preference fields. Screens can read `msg.Settings` in their Update method. Future work includes a Settings UI screen and syncing changes back via `PATCH /v1/settings`.

---

## Settings Fields

| Field | Type | Purpose | Scope |
|-------|------|---------|-------|
| `Notifications.Bookmark` | bool | Alert on bookmarks | Device-roaming |
| `Notifications.Reply` | bool | Alert on replies | Device-roaming |
| `Notifications.Poke` | bool | Alert on pokes | Device-roaming |
| `FilterNSFW` | bool | Hide posts where `isNSFW == true` in Feed, Topics, Guilds (posts view), and Profile (Posts tab). Bookmarks and PostDetail are unaffected. | Device-roaming |
| `ShowFollowerCount` | bool | Public follower visibility | Device-roaming |
| `AutoWatchOnReply` | bool | Auto-subscribe to thread on reply | Device-roaming |
| `IconTheme` | string | Icon set (not yet modelled) | Device-roaming |
| `TimeDisplayFormat` | string | Time display: `"datetime"`, `"relative"`, `"unix"`, `"swatch"` | Device-roaming |
| `FollowedTopics` | []string | Topics subscribed to | Device-roaming |
| `MutedTopics` | []string | Muted topics — posts tagged with any are hidden. Managed from the Topics tab (`m`), not this screen. See `docs/54-muted-topics.md`. | Device-roaming |
| `ImagePixelSize` | string | `rough`, `medium`, `sharp` or `crisp` (dither pixel size, see `docs/59-image-pixel-size.md`) | Device-roaming |
| `ImageColor` | bool | Dither images in colour (web-safe palette) instead of the theme fg/bg, see `docs/60-image-color.md` | Device-roaming |
| `DefaultPublicPost` | bool | Posts default to public | Device-roaming |

**Note:** `KeyboardBindings` and `MutedUsersByRoom` are opaque JSON objects — not modelled yet.

---

## Data Flow

### On Login

1. `loginCmd` or `tokenLoginCmd` exchanges credentials for tokens and calls `GetOwnProfile()`.
2. `afterLoginCmd` is triggered on successful auth, which:
   - Sets `a.active = screenFeed`
   - Calls `a.broadcastConfig()`
   - Triggers a `tea.Batch` including `a.loadSettingsCmd()`
3. `loadSettingsCmd()` calls `a.client.GetSettings()` and emits `settingsLoadedMsg`.
4. `handleSettings` receives the message, stores in `a.settings`, and calls `a.broadcastConfig()` again.

### Broadcasting to Screens

`broadcastConfig()` sends `SharedConfigMsg{..., Settings: a.settings}` to all active screens. Each screen's `Update` method can inspect `msg.Settings` and respond (e.g., filter NSFW posts if `FilterNSFW` is true).

---

## Model

```go
type NotificationPrefs struct {
    Bookmark bool
    Reply    bool
    Poke     bool
}

type Settings struct {
    Notifications      NotificationPrefs
    FilterNSFW         bool
    ShowFollowerCount  bool
    AutoWatchOnReply   bool
    IconTheme          string
    FollowedTopics     []string
    MutedTopics        []string
    ImagePixelSize     string // "rough", "medium", "sharp" or "crisp"
    TimeDisplayFormat string // "datetime", "relative", "unix", or "swatch"
    DefaultPublicPost bool
}
```

---

## Local Setting: Hard Line Break Key

Not part of the API settings. Stored as `hardBreakKey` in `~/.cyber-tui.json` and edited in the Settings screen under "chat & compose" ("line break key"). It is the key that inserts a line break (default `alt+enter`): a markdown hard line break in post and reply compose, and a plain newline in the cIRC and C-Mail compose box. Any combo with a ctrl, alt or shift modifier. The row captures a keypress instead of offering a list: `enter` on the row, then press the combo, and it is bound at once; `esc` cancels. The value reaches every compose box through `SharedConfigMsg.HardBreakKey`. See `docs/00-project-reference.md` (Compose) for the rules on which keys can be bound.

---

## API Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| `GET` | `/v1/settings` | Fetch user's preference settings |
| `PATCH` | `/v1/settings` | Update one or more settings |

Rate limit: 2/min, 10/day (PATCH only).

---

## Local vs API Settings

### Local-Only (Never sync to server)
- `Timezone` (UTC offset, stored in `~/.cyber-tui.json`)
- `Density` (display compactness)
- `Theme` (color palette)

These are device-specific and should never roam.

### API-Driven (Sync to server)
All fields in the `Settings` struct above. These can be modified from multiple devices and should stay consistent.

---

## What's Not Yet Implemented

1. **Settings UI screen** — no screen to edit preferences yet; deferred to future feature branch.
2. **PATCH on change** — no endpoint calls to sync changes back to the server.
3. **Opaque JSON fields** — `KeyboardBindings` and `MutedUsersByRoom` are not modelled.
4. **Preference application** — most settings not yet used (e.g., filtering NSFW when `FilterNSFW=true`). **Exception:** `TimeDisplayFormat` is now applied to all timestamp displays.

---

## Timezone Note

Timezone (UTC offset) is **not** part of API settings. It remains local-only in `~/.cyber-tui.json` and is controlled via the `z` key picker. The API field `timeDisplayFormat` controls the display format (`"datetime"`, `"relative"`, `"unix"`, or `"swatch"`), which *is* synced.

### Relative time live refresh

`"relative"` mode ("2m ago") is the only display format whose output depends on the current time rather than just the message's own timestamp — every other format's string is fixed once the message exists. In CIRC and C-Mail, message bodies (timestamp included) are memoized in `chatBodyCache`/`cmailBodyCacheEntry` (`internal/ui/screens/render.go`) to avoid re-running the expensive per-message render on every redraw, so nothing forced a relative string to advance once cached — it displayed whatever it said when first rendered until an unrelated field (resize, theme switch, edit) happened to invalidate it.

Fixed via a 20s app-level tick (`relativeTimeTickMsg`, `internal/ui/app.go`) that calls `RefreshRelativeTimestamps()` on whichever of CIRC/C-Mail is active and in `"relative"` mode. To avoid reintroducing the full-history re-render the cache exists to prevent, the refresh is scoped to only the messages currently visible in the viewport (`visibleMessageIDs()`, mirroring `maybeStartStyleAnim`'s existing scoping for the style-animation ticker) — a message scrolled off-screen keeps its last-rendered string until it scrolls back into view, bounding the per-tick cost to viewport height regardless of room/conversation history length.

**Known gap:** every other screen using `displayTime`'s `"relative"` mode (Notifications, Feed, Guilds, Journal, PostDetail, Search, Bookmarks) has the same missing-timer problem but not the caching half of it — each recomputes its content on every discrete render event rather than memoizing it, so there's no shared render entry point to hook a scoped refresh into the way CIRC/C-Mail's `chatBodyCache` allowed. Not yet fixed.

---

## Settings Screen

The Settings screen is the fourth tab (shortcut `4` or tab navigation with `←` / `→`). It is a full-screen, cursor-navigable list of editable preferences grouped under six headers: **alerts**, **feed & posts**, **display**, **images**, **chat & compose**, and **advanced**. Rows backed by the API `Settings` struct and local-only config rows are mixed freely within a group; `ctrl+s` saves both.

### Key Bindings

| Key | Action |
|-----|--------|
| `j` / `↓` | Move cursor down |
| `k` / `↑` | Move cursor up |
| `space` / `enter` | Toggle boolean setting |
| `tab` / `shift+tab` | Cycle enum option forward / backward (e.g., time format) |
| `ctrl+s` | Save all pending changes |
| `esc` | Revert unsaved changes |

### Save Strategy

Changes are accumulated in memory until `ctrl+s` is pressed. This respects the API rate limit (2 writes/min, 10/day). A dirty indicator appears in the status bar and footer hint area while unsaved changes exist.

### Editable Fields

**alerts:** bookmark alerts, reply alerts, poke alerts, alert keywords (opens the keyword editor), desktop notifications (OSC 9)

**feed & posts:** filter nsfw, show guild posts in feed, hide audio in feed, auto-refresh (background poll), always reveal content warnings, default public post, auto-watch on reply, show follower count

**display:** time format (datetime / relative / unix / swatch), timezone, thread depth, color nicknames, show globe tab, show jukebox tab

**media:** image viewer, then (terminal viewer only) graphics protocol, inline images, dithering, and (dithering on only) sharpness and color; play music in app. Called "images" before the music setting was added.

**chat & compose:** line break key, typing indicators

**advanced:** wander mode, debug log (on restart)

### Deferred Fields

The following settings require complex pickers and are deferred to a future feature branch:
- `IconTheme` — icon set selection
- `FollowedTopics` — topic subscription management
- `ImagePixelSize` — image scaling or presets

`MutedTopics` (muted topics) shipped in Feature 54 — managed from the Topics
tab, not this screen; included in `PATCH /v1/settings`. See `docs/54-muted-topics.md`.

**Show globe tab (display group; local-only, not part of the API `Settings` struct):**
- Show globe tab (bool) — toggles `config.Config.HideGlobeTab` (inverted:
  `App.showGlobeTab`). When off, Globe is excluded from the tab bar/nav
  sidebar, arrow-key cycling, and the `g l` leader chord — the same
  `visibleTabs`/`leaderRows` filtering Search's hidden entry already uses.
  See `docs/55-globe.md`.

**Show jukebox tab (display group; local-only):**
- Show jukebox tab (bool): toggles `config.Config.HideJukeboxTab` (inverted:
  `App.showJukeboxTab`), with the same `tabHidden` filtering as Globe. See
  `docs/63-jukebox.md`.

**Play music in app (media group; local-only):**
- Play music in app (bool, on by default): toggles
  `config.Config.NoAudioPlayback` (inverted: `App.audioPlayback`). When off,
  `P` on the Jukebox opens the track in the browser, the player keys are
  not bound, and the player section of the help and the `P` hint are
  hidden. Turning it off while a track plays stops it. Has no effect over
  SSH, where playback is always off. See `docs/plan-mpv-player.md`.

**Hide audio in feed (feed & posts group; API `hideAudioInFeed`):**
- Removed in `6a67f21` as web-only, added back for API v0.9.7 once the TUI
  rendered audio attachments. The server does not filter by it (checked live
  2026-12-14), so the feed hides posts with an audio attachment itself. Read
  from `GET /v1/settings` and sent back on every PATCH, so a TUI save never
  resets the website's value. The Jukebox tab ignores it.

**Save guard:** nothing is PATCHed until `GET /v1/settings` has succeeded in
the current session. Before that, `App.settings` holds zero values (or the
previous account's), and a save would reset every setting on the server.

---

## Integration Checklist

- [x] `Settings` type added to `internal/model/types.go`
- [x] `GetSettings()` and `UpdateSettings()` added to `Client` interface
- [x] Mock and HTTP implementations
- [x] Fetch on login via `loadSettingsCmd()`
- [x] Broadcast to screens via `SharedConfigMsg`
- [x] Settings UI screen
- [x] PATCH on settings change
- [x] Use settings to filter/display content in screens (`TimeDisplayFormat` applied to all timestamp displays)
