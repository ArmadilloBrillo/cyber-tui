# cyber-tui Project Reference

Comprehensive map of every module, file, and artifact in this repository. Use this as the starting point when navigating or extending the codebase.

---

## Overview

**cyber-tui** is a terminal user interface (TUI) client for [cyberspace.online](https://cyberspace.online) — a retro text-only social network. It is written in Go, using [Bubble Tea](https://github.com/charmbracelet/bubbletea) for the TUI event loop, [Lip Gloss](https://github.com/charmbracelet/lipgloss) for styling, and [Wish](https://github.com/charmbracelet/wish) to optionally host the client over SSH.

The client talks to the cyberspace.online REST API (current target v0.7; see CLAUDE.md) and to Firebase Realtime Database (RTDB) for live direct messages and public chatrooms (SSE). See `docs/00-latest-api-reference.md` for the current API spec snapshot.

---

## Repository Layout

```
cyber-tui/
├── cmd/
│   └── cyber-tui/
│       └── main.go              # Application entry point
├── internal/
│   ├── api/
│   │   ├── interface.go         # Client interface (contracts)
│   │   ├── client.go            # Production HTTP client
│   │   ├── mock.go              # Mock client (development / tests)
│   │   ├── client_test.go       # HTTP client tests
│   │   └── mock_test.go         # Mock client tests
│   ├── config/
│   │   ├── session.go           # Config load / save / timezone helpers
│   │   ├── session_test.go      # Config tests
│   │   └── timezone_test.go     # Timezone parsing tests
│   ├── model/
│   │   └── types.go             # Shared domain types
│   ├── sanitize/
│   │   ├── sanitize.go          # Strip control chars from untrusted server strings
│   │   └── sanitize_test.go     # Sanitizer tests
│   ├── rtdb/
│   │   ├── client.go            # Firebase RTDB REST + SSE client
│   │   ├── jwt.go               # JWT decode for RTDB project ID
│   │   └── client_test.go       # RTDB client tests
│   ├── player/
│   │   ├── player.go            # mpv-backed player: JSON IPC client, queue, state
│   │   ├── start_unix.go        # Starts mpv over a close-on-exec socketpair
│   │   ├── start_windows.go     # Starts mpv over an inherited named-pipe handle (not tried on Windows)
│   │   └── start_other.go       # Other systems: not supported
│   ├── ssh/
│   │   └── server.go            # SSH server (Wish)
│   └── ui/
│       ├── app.go               # Root Bubble Tea model
│       ├── app_test.go          # App integration tests
│       ├── screens/
│       │   ├── shared.go        # Cross-screen messages & types
│       │   ├── login.go         # Login screen
│       │   ├── feed.go          # Home feed screen
│       │   ├── postdetail.go    # Post + replies screen
│       │   ├── profile.go       # Profile view / edit screen
│       │   ├── notifications.go # Notification feed screen
│       │   ├── settings.go      # Settings screen
│       │   ├── cmail.go         # Direct messages (C-Mail) screen
│       │   ├── chatrooms.go     # Public chatrooms screen
│       │   ├── reconnect.go     # Shared RTDB reconnect backoff/retry helpers (cmail.go + chatrooms.go)
│       │   ├── inputhistory.go  # Shell-style sent-line recall buffer (per conversation/room) for the cIRC/C-Mail compose input
│       │   ├── compose.go       # Reusable multi-line text editor
│       │   ├── timeutil.go      # Time formatting helpers
│       │   ├── timeutil_test.go # Time formatting tests
│       │   ├── notifications_test.go
│       │   ├── settings_test.go
│       │   ├── timezone_test.go
│       │   └── screens_test.go
│       ├── markdown/
│       │   ├── renderer.go      # GFM markdown → ANSI renderer + @mention extension
│       │   └── renderer_test.go # Renderer unit tests
│       ├── urlutil/
│       │   ├── extract.go       # ExtractURLs (goldmark AST walk) + NormalizeURL
│       │   ├── open.go          # OpenURL — OS browser launch (xdg-open / open)
│       │   └── extract_test.go  # URL extraction unit tests
│       └── theme/
│           ├── theme.go         # Color palettes + Lip Gloss styles
│           └── theme_test.go    # Theme tests
├── docs/                        # Feature documentation (numbered)
│   ├── 00-project-reference.md  # This file
│   ├── 00-api-backlog.md        # Unimplemented features and known server bugs
│   ├── 00-latest-api-reference.md # Live API spec snapshot
│   ├── 01-scaffold.md
│   ├── 02-menu-bar-navigation.md
│   ├── 03-api-reference.md
│   ├── 24-profile-sub-tabs.md   # Feature 24: profile Posts/Replies/Following/Followers tabs
│   ├── 25-note-revisions.md     # Feature 25: journal revision history
│   ├── 26-markdown-rendering.md # Feature 26: GFM markdown rendering
│   └── ... (see docs/ listing)
├── go.mod                       # Go module definition
├── go.sum                       # Dependency checksums
├── CLAUDE.md                    # Workflow guardrails for Claude
├── README.md                    # User-facing guide
└── cyber-tui                    # Compiled binary (gitignored in practice)
```

---

## Package Reference

---

### `cmd/cyber-tui`

#### `main.go`

Application entry point. Orchestrates startup:

1. Moves a legacy `~/.cyber-tui.json` to the new location via `config.Migrate()`, then loads it via `config.Load()`
2. Applies theme via `theme.Set(config.Theme)`
3. Selects API client: `api.MockClient` when `config.UseMock == true`, otherwise `api.HTTPClient`
4. Decides which mode to start:
   - **SSH server mode** — if `config.SSHListenAddr` is set, calls `ssh.Serve()`
   - **Saved session** — if a refresh token exists, constructs `App` with `WithSavedSession()`
   - **Auto-login** — if `AutoEmail` + `AutoPassword` are set, calls `WithAutoLogin()`
   - **Fresh login** — otherwise starts at the login screen, optionally with `WithSavedEmail()`

---

### `internal/model`

#### `types.go`

Shared domain types used by both the API client and the UI. All types map 1-to-1 to cyberspace.online API response shapes; conversion is handled in `api/client.go`.

| Type | Purpose |
|---|---|
| `Tokens` | IDToken, RefreshToken, RTDBToken, RTDBUrl returned from login |
| `User` | Profile (ID, username, displayName, email, bio, websiteUrl, websiteName, websiteImageUrl, pinnedPostID, locationName, locationLatitude, locationLongitude) |
| `Post` | Feed item (ID, authorID, authorUsername, content, title, slug, guildID, guildSlug, isGuildThread, topics, repliesCount, bookmarksCount, isPublic, isNSFW, deleted, createdAt) |
| `Watch` | Thread-watch record (ID, PostID, CreatedAt) — returned by GET /v1/watches |
| `Reply` | Comment on a post (ID, postID, authorID, authorUsername, content, parentReplyID, createdAt) |
| `ProfileUpdate` | Optional fields for PATCH /v1/users/me (all pointer types, includes new website/location fields) |
| `Message` | DM/chat message (ID, from, body, createdAt) |
| `Conversation` | 1-on-1 DM thread (ID, participants, messages, UnreadCount, LastMessage) |
| `Room` | Public chatroom (ID, slug, name, lastMessageAt, sortOrder, onlineCount) |
| `RoomUser` | Presence entry for a cIRC room (userID, username, isChatAdmin, lastSeen, lastActivity — nil means always active) |
| `NotificationPrefs` | Notification subscription toggles (bookmark, reply, poke) |
| `Settings` | All user preferences (notifications, content filters, display options) |
| `Notification` | Alert event (ID, type, read status, actor, targetID, targetType, replyID, threadAuthorUsername, guildName, guildSlug, postSlug, postAuthorUsername, postContent, replyContent, roomSlug, roomName, messageContent) |
| `Bookmark` | Saved post or reply (ID, type, postID/replyID, content snapshot, author, createdAt) |
| `Topic` | Tag with post count (slug, postCount) |
| `Guild` | Guild community (ID, name, slug, icon, bio, memberCount, apprenticeCount, founderUsername, createdAt, isMember, role, link, linkText, profilePictureUrl) |
| `GuildMember` | Guild membership record (membershipID, guildID, guildSlug, userID, username, role, joinedAt, displayName, profilePictureUrl); role is founder/member/apprentice |
| `GuildMembership` | Entry from a user's guilds list (guildID, slug, name, icon, profilePictureUrl, role, joinedAt) — badge guild first, then apprenticeships |
| `Follow` | Follow relationship (ID, followerID, followedID, followerUsername, followedUsername, createdAt) |
| `Note` | Private journal note (ID, authorID, content, topics, revisionNumber, deleted, createdAt) |
| `NoteRevision` | Single historical revision of a note (revisionNumber, content, topics, createdAt) |
| `SearchPreview` | Grouped `type=all` search response (Users, Posts, Replies — up to 8 each, reusing the existing `User`/`Post`/`Reply` types) |

---

### `internal/api`

Implements all API operations. The UI layer depends only on the `Client` interface, never on a concrete type.

#### `interface.go`

Defines the `Client` interface — the only type the UI layer imports from this package.

**Method groups:**

| Group | Methods |
|---|---|
| Auth | `Login(email, password)`, `LoginWithRefreshToken(token)`, `Logout()`, `ResendVerification(idToken)` |
| Feed | `GetFeed(cursor)`, `GetJukebox(genre, cursor)`, `CreatePost(content, title, slug, topics, isPublic, isNSFW)`, `GetPost(postID)`, `DeletePost(postID)`, `EditPost(postID, content, title, topics, isPublic, isNSFW)` |
| Thread watching | `GetWatches(cursor)`, `WatchPost(postID)`, `UnwatchPost(postID)` |
| Replies | `GetPostReplies(postID)`, `GetReply(replyID)`, `CreateReply(postID, content, parentReplyID)`, `DeleteReply(replyID)`, `EditReply(replyID, content)` |
| Profile | `GetOwnProfile()`, `GetProfile(username)`, `UpdateProfile(update)` |
| User History | `GetUserPosts(username, cursor)`, `GetUserReplies(username, cursor)` |
| Follows | `GetFollowing(cursor)`, `GetFollowers(cursor)`, `GetUserFollows(userID, followType, cursor)`, `Follow(followedID)`, `Unfollow(followID)` |
| Poke | `Poke(username)` |
| Settings | `GetSettings()`, `UpdateSettings(update)` |
| Rooms | `GetRooms()`, `GetRoomMessages(roomID, limit)`, `SendRoomMessage(roomID, body)` |
| Notifications | `GetNotifications(cursor, unreadOnly, types)`, `GetUnreadNotificationCount()`, `MarkNotificationRead(id)`, `MarkAllNotificationsRead()` |
| Bookmarks | `GetBookmarks(cursor)`, `CreateBookmark(postID, replyID)`, `DeleteBookmark(id)` |
| Topics | `GetTopics(cursor)`, `GetTopicPosts(slug, cursor)` |
| Guilds | `GetGuilds(cursor)`, `GetGuild(slug)`, `GetGuildPosts(slug, cursor)`, `CreateGuildPost(slug, content, title, postSlug, topics)`, `GetGuildMembers(slug, cursor)`, `GetUserGuilds(username)`, `JoinGuild(slug) (role, error)`, `LeaveGuild(slug)`, `PromoteGuild(slug) (role, error)` |
| Notes | `GetNotes(cursor)`, `GetNote(noteID)`, `GetNoteRevision(noteID, revision)`, `GetNoteRevisions(noteID, cursor)`, `CreateNote(content, topics)`, `UpdateNote(noteID, content, topics)`, `DeleteNote(noteID)` |
| Direct Messages | `GetConversations()`, `GetMessages(convID, limit)`, `SendMessage(convID, body)`, `StartConversation(recipientUsername)`, `MarkCMailRead(convID)`, `SubscribeDMs(ctx, convID) <-chan model.Message`, `AnnounceTyping(convID)`, `ClearTyping(convID)`, `SubscribeDMTyping(ctx, convID, staleAfterMs) <-chan []model.TypingUser`, `SubscribeUserConversations(ctx, uid, initial) <-chan []model.Conversation` |
| Chatrooms | `GetRooms()`, `GetRoomMessages(roomID, limit, before)`, `SendRoomMessage(roomID, body)`, `MarkRoomRead(roomID)`, `SubscribeRoom(ctx, roomID) <-chan model.Message`, `GetRoomUsers(roomID)`, `AnnouncePresence(roomID, lastActivity) (heartbeatMs, staleAfterMs, idleAfterMs, err)`, `LeaveRoomPresence(roomID)`, `SubscribeRoomPresence(ctx, roomID, staleAfterMs) <-chan []model.RoomUser` |
| Search | `Search(query)` (grouped `type=all` preview), `SearchPosts(query, cursor)`, `SearchReplies(query, cursor)`, `SearchUsers(query, cursor)` |

#### `client.go`

Production REST HTTP client. Exported type: `HTTPClient`.

**Key exported identifiers:**

| Identifier | Kind | Purpose |
|---|---|---|
| `HTTPClient` | struct | HTTP client with baseURL, tokens, rtdbClient, debug flag |
| `APIError` | struct | Typed API error with Code, Message, Status, and Account (set when the error is the caller's own account state; such errors match `ErrUnauthorized`) |
| `AccountBlocked(err)` | func | Reports a banned, deleted or deletion-pending account (API v0.9.7 403s) |
| `ErrUnauthorized` | var | Sentinel for 401 responses |
| `ErrRateLimited` | var | Sentinel for 429 responses |
| `NewHTTPClient(baseURL)` | func | Production constructor |
| `NewHTTPClientForTesting(baseURL, hc)` | func | Test constructor with injected `http.Client` |
| `WithDebug(bool)` | method | Enables metadata-only request and RTDB stream logging (no bodies, query strings or tokens) |

**Internal helpers (unexported):**

- `doRequest(method, path, body)` — core HTTP wrapper; automatically retries on 401 by calling `refresh()`
- `doJSON(method, path, body)` — marshals request body and delegates to `doRequest`
- `refresh()` — token refresh path; does not recurse
- `wirePostToModel()`, `wireReplyToModel()`, `wireUserToModel()`, `wireSettingsToModel()`, `wireNotificationToModel()`, `wireNoteToModel()` — convert API JSON wire types to `model.*` types

**Wire types (unexported):** `loginRequest`, `loginResponseData`, `resendVerificationRequest`, `wirePost`, `wireUser`, `wireReply`, `wireNotification`, `wireSettings`, `wireNote`, `wireBookmark`, `wireTopic`, `wireFollow`, `wireRoom`, `wireCircMessage`, `wireRoomUser`, `wirePresenceResponse`, `wireRTDBPresenceEntry`, `wireCMailConversation`, `wireCMailMessage`, `wireRTDBMessage`, `wireRTDBSSEData`, `wireSearchPreview` — match the JSON envelope shapes returned by the API.

**Note:** `HTTPClient.tokens` is guarded by a `sync.Mutex`. Bubble Tea runs commands in concurrent goroutines, so reads in `doRequest` and writes in `Login`/`refresh` go through the token accessor methods (`idToken`, `setTokens`, `snapshotTokens`, `applyRefresh`). See `docs/30-security-hardening.md`.

#### `mock.go`

Development and test mock implementing `Client`. Exported type: `MockClient`.

- `NewMockClient()` creates a client pre-populated with static data: 3 users (neuromancer, molly_millions, wintermute), posts, replies, notifications, and conversations.
- Enabled by setting `useMock: true` in the config file.
- Allows full UI development without API credentials.

#### `client_test.go` / `mock_test.go`

Unit tests covering login/refresh flows, error handling (401, rate limiting, malformed responses), cursor pagination, type conversions, and mock client behavior.

---

### `internal/config`

#### `session.go`

Reads and writes the user's persistent configuration at `DefaultPath()` (see Configuration File below). `migrate.go` moves the legacy `~/.cyber-tui.json` there.

**Exported identifiers:**

| Identifier | Kind | Purpose |
|---|---|---|
| `Config` | struct | All persisted state (see Configuration File section below) |
| `Load()` | func | Reads config from disk; returns empty Config if missing |
| `Save(Config)` | func | Writes config with mode 0600 |
| `Dir()` | func | Config directory: `$XDG_CONFIG_HOME/cyber-tui` or `~/.config/cyber-tui` (Linux, macOS), `%AppData%\cyber-tui` (Windows); does not create it |
| `DefaultPath()` | func | Returns `Dir()/config.json` |
| `Migrate()` | func | Moves legacy `~/.cyber-tui.json` to `DefaultPath()` (symlink-aware, copy fallback); new file wins if both exist |
| `Clear()` | func | Deletes the config file |
| `GetLocation()` | method | Parses `Config.Timezone` to `*time.Location` |
| `ParseTimezoneLabel(label)` | func | Converts "UTC+5:30" string to `*time.Location` |
| `AvailableTimezones` | var | Slice of 32 UTC offset labels (-12:00 to +14:00) |
| `IsRandomizeLocationEnabled()` | method | Returns true when `RandomizeLocation` is nil or true |
| `ShouldWanderNow(cfg)` | func | Returns true when wander is enabled and ≥12 h since last update |
| `WanderInterval` | const | Minimum time between wander updates (12 h) |

Passwords are not stored. The refresh token is used for auto-login; on 401 the app refreshes silently.

#### `session_test.go` / `timezone_test.go`

Tests for config round-trip (load/save) and timezone string parsing.

---

### `internal/rtdb`

Firebase Realtime Database client. Communicates with RTDB using its REST API and SSE (Server-Sent Events) for live subscriptions. Knows nothing about the application domain.

#### `client.go`

| Identifier | Kind | Purpose |
|---|---|---|
| `Client` | struct | RTDB HTTP client (baseURL, token, idle timeout, httpClient, streamClient) |
| `SSEEvent` | struct | Single SSE event (Event string, Data []byte, Err error). `Event` is `"auth_revoked"`/`"cancel"` on a terminal server event, always paired with `Err` set. |
| `New(baseURL, token)` | func | Production constructor (15s timeout for REST; SSE stream has no overall timeout but a 30s `ResponseHeaderTimeout` on connect) |
| `NewForTesting(baseURL, token, hc)` | func | Test constructor with injected `http.Client` |
| `Get(ctx, path, params)` | method | One-shot GET, returns raw JSON bytes |
| `Put(ctx, path, val)` | method | Marshals val to JSON and PUTs it |
| `Subscribe(ctx, path, params)` | method | Opens SSE stream; returns `<-chan SSEEvent`, closed (with a terminal `Err`) on cancel, server close, `auth_revoked`/`cancel`, or a 10-minute idle-read timeout |
| `SetIdleTimeoutForTesting(d)` | method | Test-only override of the idle-read watchdog duration (default 10 min) |

Internal: `readSSE(ctx, cancel, reader, ch)` parses the SSE wire format, forwards events, and races a per-line idle timer against `ctx.Done()` — any line (including a discarded `:`-comment) resets the timer; `buildURL(path, params)` constructs authenticated URLs under `mu.RLock()`; `SetToken(token)` replaces the auth token under `mu.Lock()` (called by `HTTPClient.applyRefresh` on token refresh) — this only affects *future* connections, since an open SSE stream's token is fixed in its URL at connect time and can't be revived without reconnecting.

#### `client_test.go`

Tests for RTDB REST operations, SSE parsing (including `auth_revoked`/`cancel` terminal events and the idle-read watchdog), and `SetToken` token-update behaviour.

---

### `internal/ssh`

#### `server.go`

SSH server hosting via Wish (Charmbracelet).

`Serve(addr, hostKeyPath, newClient func() api.Client)`:

1. Creates a Wish server with Bubble Tea middleware
2. Each SSH connection gets a fresh `ui.App` built with its own `api.Client` from `newClient`, marked ephemeral via `WithEphemeralSession` so it never reads or writes the host config
3. Listens for SIGTERM/Interrupt and shuts down gracefully with a 5-second timeout; `ListenAndServe` errors are surfaced

SSH mode is experimental and unauthenticated; startup warns accordingly. The SSH and local modes otherwise share all TUI code. See `docs/30-security-hardening.md`.

---

### `internal/update`

#### `check.go`

`Latest(ctx) (Release, error)` fetches GitHub's latest-release API and returns `{TagName, HTMLURL}`. Dedicated HTTP client (8s timeout, identifying User-Agent), independent of the cyberspace.online API client. Used once at startup to power the update-available banner — see `docs/47-update-check.md`.

---

### `internal/player`

Plays Jukebox tracks through a background `mpv`, controlled over its JSON
IPC. `New()` finds mpv on PATH on the first `Play`; mpv runs with
`--input-ipc-client=fd://3` on a close-on-exec socketpair (Windows:
`handle://N`, the client end of an owner-only named pipe), so there is no
socket file and mpv quits when the TUI exits or is killed. One reader
goroutine turns mpv events into `State`; `Changes()` is a size-1 channel
that signals a new state.

| Symbol | Purpose |
|---|---|
| `Play(tracks, start)` | Replace the queue with the allowed tracks and play `start` |
| `Append(tracks)` | Add tracks to the queue (the App's own page fetches) |
| `TogglePause`, `Next`, `Prev`, `Volume(delta)`, `Stop`, `Close` | Controls |
| `State()` | Snapshot for the bar: track, position, duration, pause, volume, queue index and length, last error |
| `Allowed(track)` | Only YouTube hosts and `latex.gg` |
| `ErrNotFound`, `ErrUnsupported`, `ErrNotAllowed`, `YtdlMissing` | Errors and the yt-dlp-missing message |

End-of-track events for an earlier track are ignored (matched on
`playlist_entry_id`), a stream that plays nothing is retried once, and
playback stops when yt-dlp is missing or after 3 failed tracks in a row.
Not used over SSH. See `docs/63-jukebox.md`, "Playback", and
`docs/plan-mpv-player.md`.

---

### `internal/ui`

#### `app.go`

Root Bubble Tea model. Acts as the message hub and screen lifecycle manager.

**Exported identifiers:**

| Identifier | Kind | Purpose |
|---|---|---|
| `App` | struct | Root model; holds all sub-models, active screen, display state |
| `NewApp(client)` | func | Creates App |
| `WithSavedSession(config)` | method | Pre-loads session (tokens, username, timezone, etc.) |
| `WithAutoLogin(email, password)` | method | Pre-fills credentials for programmatic login |
| `WithSavedEmail(email)` | method | Pre-fills email field on login screen |

**Screen enum values:** `screenLogin`, `screenFeed`, `screenChatrooms`, `screenCMail`, `screenProfile`, `screenPostDetail`, `screenNotifications`, `screenBookmarks`, `screenGuilds`, `screenTopics`, `screenJournal`, `screenSearch`, `screenSettings`, `screenGlobe`, `screenJukebox`

**Responsibilities:**

- Routes Bubble Tea messages to the active screen or handles them at the app level
- Dispatches API calls in response to screen-emitted messages (`SubmitLoginMsg`, `LoadMoreFeedMsg`, `SubmitNewPostMsg`, etc.)
- Manages screen transitions (e.g., `ShowPostMsg` → navigate to PostDetail)
- Broadcasts `SharedConfigMsg` to all screens on resize, theme change, or settings update
- Renders tab bar, active screen, and status bar
- Manages global shortcuts (`1`–`9` screen jump, `v` density toggle, `?` help, `t` theme picker, `z` timezone picker, `o` URL opener, `q`/`ctrl+c` quit)
- Handles automatic token refresh on `ErrUnauthorized` responses
- Surfaces transient errors via a **global notification banner** that replaces the status-bar row, colored by severity, and auto-dismisses after 4 s or on the next keypress (which still performs its normal action)
- **Desktop notifications** (opt-in, `desktopNotifications` local config): emits an OSC 9 escape to `os.Stdout` via `desktopNotifyCmd` (`desktopnotify.go`), gated by `shouldDesktopNotify(source screen)` — enabled, not an SSH/ephemeral session, and either the terminal window isn't focused or it is but `a.active != source` (the tab the event belongs to). Focus is tracked from `tea.FocusMsg`/`tea.BlurMsg` (`tea.WithReportFocus()` in `main.go`), handled in `updateInner`. **Activity toasts** are built in the `notifsLoadedMsg` handler (`desktopNotifyForNewNotifs`) from `screens.NotifToastText(n)` — the same one-line text a Notifications-tab row shows — for each list item newer than the `lastNotifiedAt` high-water mark; `notifScreen(type)` routes the gate per type (`chat_mention`→cIRC, `dm_message` skipped, else Notifications), >3 collapse to a count. **C-Mail toasts** come from `maybeNotifyNewCMail` in `Update`, via a before/after `a.cmail.TotalUnread()` snapshot around any `IsDMStreamMsg` (works whether or not C-Mail is the active tab). One-shot guards `notifBaselined` / `cmailUnreadBaselined` suppress the login backlog. See `docs/53-desktop-notifications.md`
- Runs background tick jobs: `schedulePollCmd` (60 s unread count), `scheduleWanderCmd` (1 h wander check), `scheduleRelativeTimeTickCmd` (20 s, keeps CIRC/C-Mail's `"relative"`-mode timestamps advancing — see `docs/17-settings.md`)

**Error handling — errors never block a screen:**

- **Load failures** (a fetch that populates a screen returns an error) wrap the error in `errMsg`; `handleErr` fires the transient global banner (text via `friendlyErr`) **and** sets the active screen's `err`. That `err` only feeds a subtle inline "couldn't load …" empty-state — no `View()` collapses to a full-screen error. Every screen clears `err` on the next fetch (`SetFetching`) and on each success setter, so a load error can never trap the user.
- **Post-open from Notifications** uses `notifPostLoadErrMsg` instead of `errMsg`, so a deleted target (404) shows a friendly "This post has been deleted" banner; 401 still redirects to login. The notification payload has no deleted-target field, so the 404 on open is the only signal (API v0.4.1).
- **Action failures** (create/reply/delete/follow/save/submit) wrap the error in `actionErrMsg`; `handleNotify` shows it as the transient global banner without blanking the screen, so the tab stays usable. The banner is driven by `notifyText`/`notifyLevel`/`notifyGen` on `App`; `notifyExpireMsg` carries a generation id so a stale auto-dismiss tick cannot clear a newer notification. `notifyMsg` and the `notify(level, text)` helper allow surfacing info/warning messages directly. See `docs/31-global-notifications.md`.

#### `app_test.go`

Integration tests covering screen transitions, token refresh, notification handling, and settings persistence.

---

### `internal/ui/screens`

All screen models implement Bubble Tea's `Model` interface (`Init`, `Update`, `View`). None hold API client references; they emit messages and App dispatches API calls.

#### `shared.go`

Cross-screen message types and shared enums.

| Type | Purpose |
|---|---|
| `SharedConfigMsg` | Broadcast by App on resize or settings change (Width, Height, Loc, Relaxed, Settings) |
| `ShowUserProfileMsg` | Emitted by Feed/PostDetail/Notifications on `p` (Username to look up) |
| `BackFromProfileMsg` | Emitted by Profile on ESC in read-only mode |
| `SaveSettingsMsg` | Emitted by Settings on ctrl+s (carries updated Settings and LocalPrefs) |

#### `login.go`

Email + password login form.

- Two `textinput` fields (email, password)
- Tab/Up/Down navigate between fields; Enter on the password field emits `SubmitLoginMsg` (picked up by App)
- Esc quits the app (handled globally in `app.go`'s `handleKeys`, gated to `screenLogin`)
- Supports email prefill from config
- Shows loading spinner and error messages
- Renders a retro ASCII banner

Key types: `LoginModel`, `SubmitLoginMsg` (email + password), `LoginErrMsg` (error from App after failed login)

#### `feed.go`

Home feed of posts from followed users.

- Cursor-based pagination: emits `LoadMoreFeedMsg` when viewport reaches the bottom; App appends new posts
- Emits `RefreshFeedMsg` when pressing Up at the top (no entries pending) — see `docs/13-feed-refresh.md`
- Background poll every 60s (configurable off via Settings → feed & posts → auto-refresh; local-only `Config.FeedManualRefreshOnly`) stages newly-seen posts (`pendingNew`) without touching the viewport; shows a "load N new entries" banner and a Feed-tab badge. Pressing Up at the top with entries pending merges them locally instead of emitting `RefreshFeedMsg` — see `docs/39-feed-background-poll.md`
- Emits `ShowPostMsg` on Enter → App navigates to PostDetail
- Emits `SubmitNewPostMsg` on compose submit (content + topics)
- `n` opens compose for a new post (with topics input); `r` opens compose for a reply
- New-post panel: `Ctrl+S` publishes to the feed, **`Ctrl+D` saves it as a private Journal note instead** (emits `SaveNewPostAsNoteMsg`; title becomes a `#` heading; create-mode only, non-empty body) — `docs/51-compose-to-journal.md`
- Compose panel stays open + populated on submit until App reports the outcome; a failed publish reopens it with the fields intact (`CloseComposeAfterSuccess`/`ClearComposeSubmitting`), a success closes it. Submit keys are inert while in flight.
- `d` on the selected post (own posts only) shows a y/n confirmation overlay; on `y` emits `DeletePostMsg`
- Dense/relaxed display modes; post content truncated to 4 lines in list view
- Timezone-aware timestamps via `displayTime()`
- The first audio attachment renders as a track block with its cover after the body text (`appendAttachments`, `internal/ui/screens/render.go`; shared with Guilds, Topics, Search and post detail; see `docs/63-jukebox.md`, "Track blocks in posts")
- Every eligible inline image in a post's body renders inline (not just the first) when the InlineImages setting is on and a graphics protocol was detected (`VisibleInlineImages()`, `internal/ui/screens/inlineimage.go`) — see the `internal/ui/imgview` package section for protocol details and `docs/plan-inline-images-improvements.md` for the iTerm2/Sixel repaint workarounds this depends on

Key types: `FeedModel`, `LoadMoreFeedMsg`, `RefreshFeedMsg`, `ShowPostMsg`, `ShowPostForReplyMsg`, `SubmitNewPostMsg` (Content, Title, Topics, IsPublic, IsNSFW), `SaveNewPostAsNoteMsg` (Content, Topics), `DeletePostMsg`  
Key function: `ParseTopics(s string) []string` — splits comma-separated string, caps at 3  
Key methods: `SetCurrentUsername(username)`, `RemovePost(postID)`

#### `postdetail.go`

Single post with all its replies in a scrollable pager.

- Post rendered at top; replies below with nesting (indicated by `parentReplyID`)
- `j`/`k` (or arrows) navigate/select post or individual replies
- `r` on a selected item opens the compose box (top-level or nested reply)
- `d` on the selected item (own post or own reply) shows a y/n confirmation overlay; on `y` emits `DeletePostMsg` or `DeleteReplyMsg`
- ESC emits `BackToFeedMsg` → if `App.postDetailStack` is non-empty, App pops it and restores that snapshot (post, loaded replies, scroll position — no refetch) instead; only once the stack is empty does App return to `postDetailReturn` (whichever of the 7 origins — Feed, Profile, Bookmarks, Guilds, Topics, Notifications, Search — opened the post) and close it (`PostDetailModel.Close()`)
- **Nested post-to-post links**: a post's content can link to another post (`routeURL`/`urlPostLoadedMsg` in `app.go`); opening one while already in PostDetail pushes the current `PostDetailModel` onto `postDetailStack` rather than overwriting `postDetailReturn` with `screenPostDetail` itself (the bug that used to leave ESC doing nothing after following such a link). The origin-tab escape hatch below also clears `postDetailStack` so a stale nested session can't leak into a later, unrelated post visit.
- `ScrollToReply(replyID)` scrolls to a specific reply (used by Notifications to deep-link)
- **Persists across tab switches**: switching away from PostDetail (any nav key) no longer closes it — `PostDetailModel.SetPost` (the only thing that resets its state) isn't called again until a *different* post is opened, so the open post, its scroll position, and any in-progress reply draft just sit there until you come back. `activateScreen` (`layout.go`) checks `PostDetailModel.HasPost()`: landing on the origin tab *from elsewhere* resumes the post instead of showing that tab's own list; re-navigating to the origin tab *from PostDetail itself* (its own key/chord, or plain/ctrl `←`/`→` landing back on it, though cycling never does in one step — see `tabIndexOf`) is the escape hatch that actually closes it, matching Circ/C-Mail's re-press-the-tab-key convention. If the post was opened from inside a browsed Guild/Topic, closing it lands back on that same guild/topic, not the top-level list — Guilds/Topics' own browse state is untouched throughout, and PostDetail's check runs first in `activateScreen` so it "wins" while open. Mirrors Circ's background-room persistence (`docs/33-circ.md`) but architecturally simpler: pure REST content, no live subscription to keep alive. The tab-bar/nav "in detail" marker (`docs/02-menu-bar-navigation.md`) reflects this the same way it does for Circ/Guilds/Topics.
- Plain `←`/`→` cycle tabs from PostDetail exactly like `ctrl+←`/`ctrl+→` already did (previously excluded — a live bug, not intentional). Cycling's tab-position lookup (`tabIndexOf`) resolves `screenPostDetail` to `postDetailReturn`'s position rather than defaulting to Feed's, so cycling away is anchored to wherever the post was actually opened from.
- Inline images render for both the post and its replies (`VisibleInlineImages()`) — same gating/mechanism as Feed's, see that section

Key types: `PostDetailModel`, `BackToFeedMsg`, `SubmitReplyMsg` (postID, parentReplyID, content), `DeletePostMsg`, `DeleteReplyMsg`  
Key methods: `SetCurrentUsername(username)`, `RemoveReply(replyID)`, `HasPost()`, `Close()`

#### `profile.go`

View and edit user profiles (own or others'). Includes five sub-tabs accessible in view mode.

- **Info tab** (default): username, displayName, bio, website, location, follow/edit hint
- **Posts tab**: paginated post history for the viewed user
- **Replies tab**: paginated reply history
- **Following tab**: users this person follows
- **Followers tab**: users who follow this person
- `tab` / `shift+tab` cycle sub-tabs in view mode
- `j` / `k` navigate items in list tabs; `enter` opens a post or navigates to a user profile
- `e` opens the multi-field inline editor (Info tab, own profile only)
- Tab/Shift+Tab in **edit mode** navigate between the 7 edit form fields
- Ctrl+S or ComposeSubmitMsg saves all fields via `SaveProfileMsg`; ESC cancels
- `SetReadOnly(true)` hides edit controls when viewing another user's profile
- `SetCanGoBack(true)` allows ESC to emit `BackFromProfileMsg`
- `ClearTabs()` resets sub-tab state (called when switching to a new user's profile)
- When the InlineImages setting is gated on (`VisibleInlineImages()`), `ProfilePictureUrl` renders inline between the username line and the followers/following count line; `WebsiteImageUrl` renders inline below all tab content instead (`viewBodyBeforeWebsiteBand()` recomputes that height since it varies by tab) — both use a smaller, Profile-specific row budget than Feed/PostDetail/chat. `infoTabView`'s existing "Picture"/"img" URL text rows are untouched
- Same InlineImages gate also renders a **supporter badge icon** inline next to the username line and on the Info tab's Supporter row — see `docs/48-badge-icons.md`. Off/unsupported, the Supporter row falls back to its pre-existing text (`"yes (pi)"`). Guild badges were attempted in the same feature and reverted (`GuildIcon` uses an unresolvable icon-naming scheme, not the supporter-icon convention) — the Guild row stays plain text

Key types: `ProfileModel`, `SaveProfileMsg`, `ShowProfilePostMsg`, `ShowUserPostsMsg`, `ShowUserRepliesMsg`, `ShowUserFollowingMsg`, `ShowUserFollowersMsg`, `LoadMoreUserPostsMsg`, `LoadMoreUserRepliesMsg`, `LoadMoreUserFollowingMsg`, `LoadMoreUserFollowersMsg`

#### `notifications.go`

Notification feed (replies, new followers, pokes, bookmarks, thread replies).

- Cursor-based pagination matching the feed pattern
- `j`/`k` navigate; Up at top emits `RefreshNotifsMsg`
- `enter` emits `ShowNotificationPostMsg` → App navigates to PostDetail (includes ReplyID for scroll-to) for post/reply notifications; `OpenRoomMsg` (jump to the cIRC room) for `chat_mention`; `StartConversationMsg` (open/create the C-Mail conversation with the sender) for `dm_message`
- `m` emits `MarkNotifReadMsg`; `M` emits `MarkAllNotifsReadMsg`
- `u` toggles unread-only filter
- `f` opens a category filter panel (all/mentions/social/threads/c-mail/account-system, single-select, cursor wraps at both ends, ~1s debounced live-apply on cursor move, `enter` applies immediately, `esc` reverts, not persisted across sessions) — filters server-side via `GetNotifications`'s `types` param; see `docs/15-notifications.md`
- `chat_mention` and `post_mention`/`reply_mention` notifications show an inline `"> …"` preview of the mentioning content (`MessageContent`/`PostContent`/`ReplyContent`)
- `chat_mention` notifications for the cIRC room currently open in Chatrooms detail view are auto-suppressed (marked read, no badge bump) — see `docs/15-notifications.md`

Key types: `NotificationsModel`, `LoadMoreNotifsMsg`, `RefreshNotifsMsg`, `MarkNotifReadMsg`, `MarkAllNotifsReadMsg`, `ShowNotificationPostMsg`, `OpenRoomMsg`  
Key methods: `SetNotifs(notifs, cursor)`, `AppendNotifs(notifs, cursor)`

#### `settings.go`

Editable user preferences rendered as a navigable list.

Settings are organised into static `settingsGroups`, each containing `settingsItem` rows with a label, a kind (`"bool"` or `"enum"`), and options for enum items.

**Managed fields (sent to API via PATCH):**

| Group | Field |
|---|---|
| Notifications | bookmark, reply, poke |
| Content | filterNSFW |
| Social | showFollowerCount, autoWatchOnReply, defaultPublicPost |
| Display | timeDisplayFormat (enum) |

**Deferred fields** (read from API, never patched): `iconTheme`, `followedTopics`

**Local-only fields** (persisted to the config file, never sent to the API): `imageViewer` (enum, "terminal"/"browser" — "terminal" tries inline/fullscreen-modal rendering via `internal/ui/imgview` when a graphics protocol was detected, falling back to the browser only if none was; "browser" always opens images externally regardless of protocol detection), `inlineImages` (bool, gates Feed/Post Detail's automatic inline rendering independent of the fullscreen modal), `feedManualRefreshOnly` (bool, "feed & posts" group, "auto-refresh (background poll)" — disables the 60s feed background poll; see `docs/39-feed-background-poll.md`), `typingIndicatorsEnabled` (bool, "chat & compose" group, "typing indicators" — positive polarity; disables C-Mail's typing-presence subscription, announce/clear calls, and merged anim/idle-check tick; see `docs/00-battery-audit.md` item #6), `desktopNotifications` (bool, "alerts" group, "desktop notifications (OSC 9)" — off by default; OSC 9 toast for new C-Mail and new activity, carrying the Notifications-tab row text, when the window is unfocused or focused on a different tab than the event; never fires from an SSH session; see `docs/53-desktop-notifications.md`)

- `j`/`k` navigate; Space/Enter toggle booleans or cycle enum options
- ctrl+s emits `SaveSettingsMsg` with the updated settings; ESC discards
- Unsaved changes are highlighted

Key types: `SettingsModel`, `SaveSettingsMsg`

#### `cmail.go`

Direct messages (C-Mail) with live Firebase RTDB integration.

- Two-mode flow: `cmailModeList` (full-width conversation cards) → `cmailModeDetail` (history viewport + compose input); ESC returns to list — unless the conversation was reached via a deep link (see "Starting a conversation" below), in which case ESC leaves C-Mail entirely and returns to the origin screen
- Subscribes to RTDB SSE stream via `api.Client.SubscribeDMs()` on conversation selection; cancelled on ESC (leaving the conversation) or logout — an ordinary tab switch now leaves it running in the background (see below)
- `waitForDM(sub)` is a Bubble Tea `Cmd` that blocks on the subscription channel and returns each incoming message as a `tea.Msg`
- Other person's messages left-aligned; my messages right-aligned (driven by `currentUser` field)
- `j`/`k` navigate conversation list in list mode; Enter opens detail mode; Enter sends a message; `↑`/`↓` scroll history one line in detail mode, or move message-by-message once browsing is entered (see below)
- **Per-message browsing:** mirrors `chatrooms.go`'s browsing mode. Reaching the top of the loaded messages via `↑` selects the newest message (`selectedMsgID`, blurs the compose input) instead of scrolling further; `↑`/`↓` then move the selection message-by-message via the shared `selectableMessageIndices`/`selectablePos`/`pageNav`/`selOffsets`/`selHeights`/`ensureMessageVisible` helpers (generalized out of `chatrooms.go` to take plain slices instead of a `ChatroomsModel`, so both screens use the same code), `Esc` or `↓` past the newest exits back to typing. `refreshMessages()` (mirroring `ChatroomsModel.refreshMessages`) renders via `renderChatMessagesWithSelection` (`render.go`), tracking each message's `msgOffsets`/`msgHeights` and highlighting the selected one with `theme.SelectedRow`. No flag/delete (no CMail message flag/delete API endpoint — see `docs/00-api-backlog.md`) or spoiler/l33t reveal (unsupported here); `updateCMailBrowsingKey` is the trimmed CMail counterpart to `updateBrowsingKey`. `SelectedMessageID() string` exposes the current selection for testing/App. `GetFocusedURLs()` scopes to just the selected message while browsing, falling back to aggregating every loaded message otherwise — same change made to `ChatroomsModel.GetFocusedURLs()`.
- **Sent-line recall:** while typing (not while browsing messages), `ctrl+↑` / `ctrl+↓` walk the compose input back and forth through lines sent **in the open conversation** this session, shell-style — `ctrl+↑` stashes the half-typed draft on the first step, `ctrl+↓` steps forward and finally restores it, and `ctrl+↓` is inert until the first `ctrl+↑`. Backed by `inputHistory` (`inputhistory.go`, capped at 100 lines per thread) held in a `sentHistory map[string]*inputHistory` keyed by conversation ID, with a `histFor(id)` lazy-create helper (mirrors the `mutedUsersByRoom` map pattern); `record()` on send, `reset()` on conversation open. `chatrooms.go` has the identical wiring keyed by room slug. See `docs/52-sent-line-recall.md`.
- **View profile:** `p`/`ctrl+p` views the other participant's profile from the conversation list (highlighted card); `ctrl+p` also works in an open conversation with the compose box focused (no message selected — reads `OtherParticipant(*activeConv)` directly, since a bare `p` there would just type into the compose box) and, like Chatrooms, `p`/`ctrl+p` views the selected sender's profile in per-message browsing mode. See `docs/16-view-profile.md`.
- **Starting a conversation:** pressing `c` on any highlighted post, reply, notification, or read-only profile (or opening a `dm_message` notification) emits `StartConversationMsg{Username}` (defined in `messages.go`); App records the originating screen in `App.cmailReturn` and sets `CMailModel.canGoBack = true`, then calls `StartConversation(username)` via REST, switches to C-Mail, and opens the returned conversation in detail mode; self-DMs are dropped in the App handler. Distinct from `g m` (see "Keyboard Shortcuts" → Global): `c` targets the specific highlighted user, `g m` just opens the C-Mail tab's conversation list — the in-app hint for `c` reads "message" rather than "c-mail" to keep the two from being conflated
- **Background across tab switches:** `activateScreen` (`layout.go`) no longer cancels the C-Mail subscription on tab-away — it calls `CMailModel.SetFocused(false)` instead; the RTDB message/typing streams and reconnect-retry chains keep running because `App.handleCMail` (`app.go`) routes any message matching `screens.IsDMStreamMsg` to `a.cmail.Update` whenever C-Mail isn't the active screen. Unlike Chatrooms, there's no separate `unreadCount` counter — `UnreadCount` lives per-conversation in `m.conversations`, and `TotalUnread()` sums it for the tab-bar badge. It has a single writer: the account-wide `user_conversations/<uid>` RTDB subscription (see below), which delivers the server-authoritative count within ~1s of a new message, no poll involved. `dmReceivedMsg` (the per-conversation message stream) no longer bumps `UnreadCount` locally — an earlier optimistic `bumpActiveConvUnread` local increment was removed because it raced with the account-wide push and stacked on top of the already-correct value, so the badge only ever grew and never reset to the true count. `SetFocused(true)` on return still zeroes the open conversation's count via `zeroActiveConvUnread`, and opening a conversation zeroes it directly (`SetActiveConversation`). Switching back into C-Mail from a *different* tab skips `ResetToList()` when `HasLiveConv()` is true, resuming the same conversation; re-pressing the C-Mail key while *already* on it still resets to the list (the escape hatch out of a deep-linked conversation — see below). Only the one conversation the user had open stays live.
- **Deep-link ESC:** when `canGoBack` is true, ESC in detail mode emits `LeaveCMailMsg` instead of dropping to the conversation list; App sets `active = cmailReturn`, returning straight to whatever screen the conversation was opened from. Entering C-Mail through ordinary tab/leader-key navigation calls `CMailModel.ResetToList()` in `activateScreen` (`layout.go`), which clears `canGoBack` *and* forces `mode` back to list — so manually switching to the C-Mail tab while a deep-linked conversation is still open also drops to the list instead of leaving it stuck in detail mode, same as ESC — this mirrors the `canGoBack`/`profileReturn` pattern in `profile.go`
- **Scroll-to-load history:** reaching the top of the loaded messages via `↑` fetches the next older page (`GetMessages(convID, 50, before)`, `before` = oldest loaded message's timestamp) and prepends it via `PrependMessages`, preserving scroll offset; guarded by `loadingHistory`/`historyExhausted` fields, reset on conversation open. A failed fetch resets `loadingHistory` (so a retry is possible) and sets `err`, which `renderMessages()` surfaces as "couldn't load messages" when the list is still empty.
- **Live-stream reconnect:** when `dmStreamClosedMsg` fires for the still-active conversation (idToken expiry, an idle-read timeout, a terminal `auth_revoked`/`cancel` event, or a network error — see `internal/rtdb`), `reconnectConvCmd` calls `api.Client.RefreshSession()` then re-subscribes; on failure it retries with backoff (`reconnectDelay`/`reconnectBackoffSchedule` in `reconnect.go`, shared with `chatrooms.go`: `1s, 2s, 4s, 8s, 15s`, 6 attempts total) via `scheduleReconnectRetryCmd`/`tea.Tick`, tracked by `m.reconnecting`/`m.reconnectAttempt`/`m.reconnectFailed`. Success emits `CMailReconnectedMsg`, which App turns into a "reconnected to live chat" toast, and clears the retry state. While retrying, `View()` shows `(live updates lost, reconnecting… N/6)` in the header; once attempts are exhausted, `(live updates lost)` persists until the user leaves and re-enters — independent of `renderMessages()`'s empty-list error path, so it's visible even with history already loaded. `cancelDMSub()` (called on navigation away) cancels any in-flight retry sequence via `m.reconnectCancel`. A stale close event (from an abandoned conversation) is a no-op.
- **Live conversation list:** an account-wide `SubscribeUserConversations(ctx, uid, initial)` RTDB subscription on `user_conversations/<uid>` keeps the conversation list and unread badge current, opened directly in `afterLoginCmd` (`CMailModel.OpenUserConvsSubscription()`) right after login — **no REST seed**: the subscription's own first event is a full snapshot (same as `chat_presence`'s), so it's the sole writer to `CMailModel.conversations` after login. (A REST `GetConversations()` seed followed by the live subscription was tried first and reverted — the REST call and the subscription's internal merge state were two independent writers with no reconciliation, so a REST-only update would get silently clobbered by the next unrelated live event; `activateScreen`'s C-Mail case and the post-`StartConversation` refresh both used to call `GetConversations()` for the same reason and were removed for the same reason.) Torn down only on session end (`CancelUserConvsSubscription()`, called from `handleUnauthorized`) — independent of `dmSub`/`activeConvID` and unaffected by tab switches or leaving a conversation. Its own reconnect sequence (`userConvsReconnect*` fields/messages) mirrors `reconnectConvCmd`'s backoff schedule but gives up silently with no UI indicator on exhaustion. `pollUnreadTickMsg`'s 60s ticker no longer touches C-Mail — it now drives only the notifications unread-count badge.
- **Slash commands:** normal commands (`/me`, `/dice`, etc.) are expanded server-side, except `/bork`, which is rewritten client-side (`docs/57-bork.md`); `/help` posts nothing, so `SendMessage`'s reply text is routed through app.go's `cmailCommandReplyMsg` into `AppendSystemMessage`, which injects a local-only `model.Message{IsSystem: true}` rendered via `renderSystemNotice`. `/me`-style messages carry an undocumented `isAction` field (`model.Message.IsAction`, confirmed live for CIRC, parsed defensively here) rendered via `renderActionLine` as classic IRC `* username body *`
- When InlineImages is gated on, a message's image (its `ImageUrl`/`GifUrl` attachment field, or the first image-looking URL found in its body — `chatInlineImageURL()`, `shared.go`) renders inline in a reserved band appended after that message; the message is rendered from a `sanitizeChatMessageForInlineImage()` copy so its attachment badge or URL-only body isn't shown redundantly behind the image (a URL alongside other text is left alone — `renderChatMessagesWithSelection`, `render.go`); `VisibleInlineImages()` exposes the currently on-screen slots the same way Feed/PostDetail do. The band starts at a fixed fallback-max size and shrinks to the image's real fetched row count once known (`chatImageBandRows()`, `App.recordInlineImageRealRows` → `SetImageRealRows()`) — never a trailing spacer, so a small image never leaves a wall of blank lines below it
- **Typing indicator:** while the compose input is non-empty, `announceTypingCmd`/`AnnounceTyping` announces "typing" and a self-rescheduling heartbeat `tea.Tick` (`scheduleTypingHeartbeatCmd`, cadence from the server response, never hard-coded) re-announces it. Idle-clearing (`clearTypingCmd`/`ClearTyping`, 2.5s threshold, `dmTypingIdleThreshold`) is folded into the same merged `tea.Tick` chain that drives the "..." dot animation (`scheduleTypingAnimCmd`/`typingAnimTickMsg`) — the two used to be independent 500ms chains and were coalesced into one (`docs/00-battery-audit.md` item #6). Sending a message clears the local flag without a network call (the server auto-clears typing on send). Opening a conversation also subscribes to the other participant's live typing status (`SubscribeDMTyping`, `dm_presence/<convID>` — full filtered snapshot per receive, mirroring `SubscribeRoomPresence`); when fresh, `View()` appends `@other is typing…` to the detail header. Detail-header-only, no list-mode badge. The whole subsystem (subscription, announce/clear, and the merged tick) is gated by the **Settings → chat & compose → typing indicators** toggle (local-only `Config.TypingIndicatorsDisabled`, positive-polarity `CMailModel.typingIndicatorsEnabled` at runtime) — live in both directions, reacting to `SharedConfigMsg` even while a conversation is already open.
- When InlineImages is gated on, the detail header's `"@other"` also shows the other participant's **supporter badge icon** — detail-header-only, same as the typing indicator; never the conversation list card, never per-message. Conversation data alone never carries `SupporterIcon` (thin `wireCMailOtherUser` shape), so opening a conversation additionally fetches the participant's full profile (`OtherProfileFetchTarget`/`loadCMailOtherProfileCmd`/`SetOtherProfile`, cached by username, never re-fetched) — the badge silently stays absent until that resolves. Guild badge is not attempted (`GuildIcon` uses an unresolvable icon-naming scheme). See `docs/48-badge-icons.md`.

Key types: `CMailModel`, `cmailMode` (`cmailModeList` / `cmailModeDetail`), `CMailConvSelectedMsg` (emitted on Enter; App calls `MarkCMailRead`), `SendCMailMsg`, `StartConversationMsg`, `CMailReconnectedMsg`, `LeaveCMailMsg`
Key internal types: `dmSubscription` (RTDB channel + cancel func + `ConvID`), `dmSubscribedMsg`, `dmReceivedMsg`, `dmStreamClosedMsg`, `dmReconnectedMsg`, `dmReconnectFailedMsg`, `dmReconnectRetryDueMsg`, `cmailMsgsLoadedMsg`, `cmailOlderMsgsLoadedMsg`; typing: `dmTypingSubscription`, `typingAnnouncedMsg`, `typingHeartbeatTickMsg`, `typingIdleCheckMsg`, `typingAnimTickMsg`, `dmTypingSubscribedMsg`, `dmTypingReceivedMsg`, `dmTypingStreamClosedMsg`
Exported background-tab helpers: `IsDMStreamMsg(msg) bool` (identifies the internal types above so `App` can route them regardless of active screen), `SetFocused(bool)`, `HasLiveConv() bool`, `ComposeEmpty() bool` — no standalone `UnreadCount() int` the way Chatrooms has one; the badge stays `TotalUnread()` (sum across all conversations), deliberately not CIRC's single-room counter

#### `chatrooms.go`

Public chatroom browser and chat — CIRC (tab `4`, key `4`). Full API integration including live RTDB SSE.

- Two-mode flow: `chatroomModeList` (full-width room cards) → `chatroomModeDetail` (header + message viewport + compose input); ESC returns to list — unless the room was reached via a deep link (see "Jump-to-room from a notification" below), in which case ESC leaves Chatrooms entirely and returns to the origin screen
- Room cards show name, `#slug · N online` subtitle (`onlineCount` from `GET /v1/circ`), and last-message timestamp (right-aligned)
- IRC-style message rendering via `renderCircMessages` (see `render.go`): `<username>  body` with right-aligned timestamp; long bodies word-wrap to the viewport width, with room reserved so the timestamp trails the last wrapped line instead of overflowing
- Subscribes to RTDB SSE stream via `api.Client.SubscribeRoom()` on room selection; cancelled only on ESC (leaving the room) or logout — an ordinary tab switch now leaves it running in the background (see below)
- `waitForRoomMsg(sub)` is the Bubble Tea Cmd pump (mirrors `waitForDM` in `cmail.go`)
- `RoomOpenedMsg` is emitted on Enter; App calls `MarkRoomRead` fire-and-forget
- `CancelSubscription()` is called only when the room is actually left (ESC), not on tab switch
- **Background across tab switches:** `activateScreen` (`layout.go`) no longer cancels the Chatrooms subscription on tab-away — it calls `ChatroomsModel.SetFocused(false)` instead, which only stops unread-badge counting; the RTDB message/presence streams, heartbeat, and reconnect-retry chains keep running because `App.handleChatrooms` (`app.go`) routes any message matching `screens.IsRoomStreamMsg` to `a.chatrooms.Update` whenever Chatrooms isn't the active screen. `ChatroomsModel.unreadCount` increments on each `roomReceivedMsg` while unfocused and is shown as a `(N)` tab-bar badge (`renderTabBar`/`renderNav`); `SetFocused(true)` on return clears it. Switching back into Chatrooms from a *different* tab skips `ResetToList()` when `HasLiveRoom()` is true, resuming the same room; re-pressing the Chatrooms key while *already* on it still resets to the list (the escape hatch out of a `chat_mention` deep link — see below). Only the one room the user had open stays live, not every joined room.
- **Scroll-to-load history:** reaching the top of the loaded messages via `↑` fetches the next older page (`GetRoomMessages(roomID, 50, before)`, `before` = oldest loaded message's timestamp) and prepends it via `PrependMessages`, preserving scroll offset; guarded by `loadingHistory`/`historyExhausted` fields, reset on room open. A failed fetch resets `loadingHistory` (so a retry is possible) and sets `err`, which `renderMessages()` surfaces as "couldn't load messages" when the list is still empty.
- **Live-stream reconnect:** when `roomStreamClosedMsg` fires for the still-active room (idToken expiry, an idle-read timeout, a terminal `auth_revoked`/`cancel` event, or a network error — see `internal/rtdb`), `reconnectRoomCmd` calls `api.Client.RefreshSession()` then re-subscribes; on failure it retries with backoff (shared `reconnectDelay`/`reconnectBackoffSchedule` from `reconnect.go`: `1s, 2s, 4s, 8s, 15s`, 6 attempts total) via `scheduleRoomReconnectRetryCmd`/`tea.Tick`, tracked by `m.reconnecting`/`m.reconnectAttempt`/`m.reconnectFailed`. Success emits `RoomReconnectedMsg`, which App turns into a "reconnected to live chat" toast, and clears the retry state. While retrying, `View()` shows `(live updates lost, reconnecting… N/6)` in the header; once attempts are exhausted, `(live updates lost)` persists until the user leaves and re-enters — independent of `renderMessages()`'s empty-list error path. `cancelRoomSub()` (called on navigation away) cancels any in-flight retry sequence via `m.reconnectCancel`. A stale close event (from an abandoned room) is a no-op.
- **Presence — online users panel:** entering a room announces presence (`AnnouncePresence`), starts a self-rescheduling heartbeat `tea.Tick` at the server-specified `heartbeatMs` (never hard-coded), loads the initial list (`GetRoomUsers`), and opens a live presence RTDB stream (`SubscribeRoomPresence`, `chat_presence/<roomId>` — unlike the message stream, each receive is a full filtered snapshot, not a diff). A responsive side panel (`panelWidths`, `renderRoomUsersPanel`) shows admins (`★`-marked) then everyone else, both alphabetical (`sortRoomUsers`); it collapses on narrow terminals or before the first snapshot arrives. The header shows a live `N online` count. Leaving via ESC sends an explicit `LeaveRoomPresence`; a tab switch/search no longer tears the room down at all, so presence/heartbeat just keep running in the background — the server's `staleAfterMs` expiry only matters if the app is closed mid-session — see `docs/33-circ.md` Known limitations. Admin status is no longer shown as a `[admin]` tag on individual messages (removed from `renderCircMessages`) now that the panel is the single source for it.
- **Own name & mentions:** `renderCircMessages`/`renderActionLine` style the current user's own username in `theme.MeHighlight` (bold white) instead of `theme.Highlight` (yellow) for the message-author prefix, and pass `currentUser` straight into `markdown.RenderInline` for the body — its `highlightUser` param bolds the same case-insensitive, word-bounded mentions (bare or `@`-prefixed) at the same raw-text level as the rest of the inline styling, not as a separate post-render pass (a prior version did this via a `highlightMentions` regex splicing a fresh `Render()` call into already-ANSI-rendered text, which broke surrounding styling after the match — see `docs/33-circ.md`) — white rather than cyan since cyan is already the CIRC room-title/border/tab-mnemonic color
- **Jump-to-room from a notification:** Notifications' `enter` on a `chat_mention` emits `OpenRoomMsg{RoomSlug, NotifID}`; App records the originating screen in `App.chatroomsReturn`, activates this screen (reloading the room list, since Chatrooms wasn't already active and has no live room yet — `activateScreen` calls `ChatroomsModel.ResetToList()` as part of that, clearing `canGoBack` and forcing list mode, so `canGoBack` is set back to `true` right after), and calls `SetPendingRoomSlug`, then `OpenPendingRoom()` (called from the `roomsLoadedMsg` handler) auto-enters detail mode for the matching room via the shared `enterRoomDetail` helper — the same code path the list `enter` keybinding uses
- **Deep-link ESC:** when `canGoBack` is true, ESC in detail mode emits `LeaveChatroomsMsg` instead of dropping to the room list; App sets `active = chatroomsReturn`, returning straight to Notifications (or wherever else a future deep link originates). Re-pressing the Chatrooms key while *already* on the screen still calls `ChatroomsModel.ResetToList()` in `activateScreen`, clearing `canGoBack` and forcing `mode` back to list — the intentional escape hatch out of a deep-linked room without ESC. Switching into Chatrooms from a *different* tab, however, resumes whatever room was left open instead of resetting (`activateScreen` only resets when the previously active screen wasn't already Chatrooms — see "Background across tab switches" above) — this mirrors the `canGoBack`/`profileReturn` pattern in `profile.go`, also just adopted by `cmail.go`
- **Slash commands:** normal commands (`/me`, `/dice`, etc.) are expanded server-side, except `/bork`, which is rewritten client-side (`docs/57-bork.md`); `/help` posts nothing, so `SendRoomMessage`'s reply text is routed through app.go's `roomCommandReplyMsg` into `AppendSystemMessage`, which injects a local-only `model.Message{IsSystem: true}` rendered via `renderSystemNotice` (shared with `cmail.go`). `/me`-style messages carry an undocumented `isAction` field (`model.Message.IsAction`, confirmed live) rendered via `renderActionLine` as classic IRC `* username body *` — see `docs/33-circ.md` for the live-testing findings. Before sending, the `"enter"` handler checks a `/`-prefixed input's first word against `isKnownSlashCommand` (shared with `cmail.go`); an unrecognized command is rejected locally via `AppendSystemMessage` (`*** unknown command: /xyz`) instead of being sent as a literal chat message — see `docs/33-circ.md`
- Same inline-image rendering/text-suppression as `cmail.go` — see that section (shared `chatInlineImageURL()`/`sanitizeChatMessageForInlineImage()`/`renderCircMessagesWithSelection` machinery). `VisibleInlineImages()` additionally computes each slot's `ColIndent` from `circMessageTextIndent()` (username-length-derived), so the image lines up with where that message's own wrapped body text starts
- **Sent-line recall:** identical to `cmail.go`'s — `ctrl+↑` / `ctrl+↓` walk the compose input through the lines sent in the open room this session while typing, backed by `inputHistory` in a `sentHistory map[string]*inputHistory` keyed by room slug (`histFor(slug)` helper, `reset()` in `enterRoomDetail`). See `docs/52-sent-line-recall.md`.
- **Per-message browsing:** reaching the top of the loaded messages via `↑` selects the newest message (`selectedMsgID`, blurs the compose input) instead of scrolling further; `↑`/`↓` then move the selection message-by-message (`updateBrowsingKey`, via `selectableMessageIndices`/`selectablePos`/`pageNav`), `Esc` or `↓` past the newest exits back to typing. `!` flags the selected message (opens the shared `FlagPrompt` overlay, `FlagKindMessage`) and `d` soft-deletes your own (`DeleteRoomMessageMsg`, y/n confirm); `Enter` toggles a spoiler/l33t message's reveal state; `p`/`ctrl+p` views the sender's profile (`docs/16-view-profile.md`). `refreshMessages()` renders via `renderCircMessagesWithSelection` (`render.go`), tracking `msgOffsets`/`msgHeights` and highlighting the selection with `theme.SelectedRow`. `GetFocusedURLs()` scopes to just the selected message while browsing, falling back to aggregating every loaded message otherwise. `cmail.go`'s browsing mode mirrors this (minus flag/delete/reveal, which CMail doesn't support) via free functions generalized out of this file to take plain slices instead of a `ChatroomsModel`, so both screens share the same navigation code.

Key types: `ChatroomsModel`, `chatroomMode` (`chatroomModeList` / `chatroomModeDetail`), `SendRoomMessageMsg`, `RoomOpenedMsg`, `RoomReconnectedMsg`, `OpenRoomMsg`, `LeaveChatroomsMsg`
Key internal types: `roomSubscription` (RTDB channel + cancel func + `RoomID`), `roomSubscribedMsg`, `roomReceivedMsg`, `roomStreamClosedMsg`, `roomReconnectedMsg`, `roomReconnectFailedMsg`, `roomReconnectRetryDueMsg`, `circMsgsLoadedMsg`, `circOlderMsgsLoadedMsg`; presence: `roomPresenceSubscription`, `roomPresenceAnnouncedMsg`, `roomHeartbeatTickMsg`, `roomUsersLoadedMsg`, `roomPresenceSubscribedMsg`, `roomPresenceReceivedMsg`, `roomPresenceStreamClosedMsg`
Exported background-tab helpers: `IsRoomStreamMsg(msg) bool` (identifies the internal types above so `App` can route them regardless of active screen), `SetFocused(bool)`, `UnreadCount() int`, `HasLiveRoom() bool`
- Room selected with arrow keys or Enter; Enter in the input pane sends via `SendRoomMessageMsg`
- App handles `SendRoomMessageMsg` → `api.Client.SendRoomMessage()`

Key types: `ChatroomsModel`, `SendRoomMessageMsg`  
Key methods: `SetRooms(rooms)`, `SetActiveRoom(room, messages)`, `InputFocused()`

#### `bookmarks.go`

Saved posts and replies, cursor-paginated.

- `j`/`k` navigate items; `enter` opens the bookmarked post in PostDetail
- `d` removes the selected bookmark (emits `DeleteBookmarkMsg`)
- `b` on a post in Feed/PostDetail toggles a bookmark (emits `ToggleBookmarkMsg`)
- `p`/`ctrl+p` on the selected bookmark views its author's profile (`bookmarkAuthor()` reads `Post.AuthorUsername`/`Reply.AuthorUsername`); see `docs/16-view-profile.md`

Key types: `BookmarksModel`, `DeleteBookmarkMsg`, `ToggleBookmarkMsg`  
Key methods: `SetBookmarks(items, cursor)`, `AppendBookmarks(items, cursor)`, `RemoveBookmark(id)`

#### `guilds.go`

Browse the guild directory, drill into threads, and view guild members.

- Three-mode screen: guild list → guild thread feed → member list
- Guild list sorted by member count, cursor-paginated; `enter` opens the thread feed
- Thread feed is a standard paginated post list; `m` opens the member list, `esc` returns to the guild list
- Thread feed shows a membership hint bar (`J` to join, `L` to leave, `P` to promote an apprenticeship to badge) with y/n confirmation; `GetGuild` is fetched alongside the thread list to populate membership state (`role` is `""`, `"member"`, `"apprentice"`, or `"founder"`)
- Member list is cursor-paginated oldest-joined first, mixing members and apprentices (role icon `◆`/`•`/`◇`); `enter` navigates to the member's profile, `esc` returns to the thread feed
- Thread feed now supports inline images the same as Feed (`RenderPost(..., inlineImagesEnabled, imageSizeUncertain, revealCW)`, `VisibleInlineImages()` via `visibleSlot`)
- Profile's Info tab shows an "Apprentice" row listing the viewed user's apprenticeships (fetched via `GetUserGuilds`, non-fatal on error)
- Guild list icons stay text-only (`◆`/★/☆, `guildIcon()`/`isEmojiIcon()`, unchanged from before feature 48) — a real inline-image badge was attempted and reverted, since `Guild.Icon` values are confirmed live to be Unicode/CLDR emoji character names or an unidentified `dinkie-icons:` set, not a resolvable icon-library code. See `docs/48-badge-icons.md` and `docs/00-api-backlog.md`.

Key types: `GuildsModel`, `LoadMoreGuildsMsg`, `LoadGuildPostsMsg`, `LoadMoreGuildPostsMsg`, `LoadGuildMembersMsg`, `LoadMoreGuildMembersMsg`, `JoinGuildMsg`, `LeaveGuildMsg`, `PromoteGuildMsg`  
Key methods: `SetGuilds`, `AppendGuilds`, `SetGuildPosts`, `AppendGuildPosts`, `SetGuildMembers`, `AppendGuildMembers`, `SetGuildDetail`, `BackToGuildList`  
Key accessors: `IsBrowsingGuild()`, `IsBrowsingMembers()`, `IsDetailLoaded()`, `GuildDetail()`, `IsConfirmingJoin()`, `IsConfirmingLeave()`, `IsConfirmingPromote()`

#### `topics.go`

Browse all topics (tags) and drill into posts for a selected topic.

- Two-mode screen: topic list → topic feed
- Topic list sorted by post count, cursor-paginated; `enter` opens the topic feed
- Topic feed is a standard paginated post list; `esc` returns to the topic list
- `m` (topic list only) mutes/unmutes the highlighted topic — emits `SetMutedTopicsMsg`, App persists `Settings.MutedTopics` via a debounced `PATCH /v1/settings`; muted rows show a `MUTED` marker. See `docs/54-muted-topics.md`
- `f` (topic list only) cycles the list filter: all → hide muted → only muted (session-only). "only muted" is sourced from `Settings.MutedTopics`, so it lists every muted topic regardless of pagination
- Same inline-image support as `guilds.go`'s thread feed — see that section

Key types: `TopicsModel`, `LoadMoreTopicsMsg`, `LoadTopicPostsMsg`, `LoadMoreTopicPostsMsg`, `SetMutedTopicsMsg`  
Key methods: `SetTopics(topics, cursor)`, `AppendTopics(topics, cursor)`, `SetTopicPosts(posts, cursor)`, `AppendTopicPosts(posts, cursor)`

#### `journal.go`

Private notes (Journal), cursor-paginated. Notes are visible only to the author.

- List mode: `j`/`k` navigate notes; `d` prompts to delete
- Edit mode: embeds `ComposeModel` (Ctrl+S saves, Ctrl+P publishes note as a post with confirmation, Esc cancels); `tab` toggles between compose and topics input
- Confirmation overlay (y/n) for publish and delete actions
- Viewport height dynamically adjusts when compose box grows or confirmation overlay appears
- `Ctrl+P` → `y` no longer closes the editor synchronously: it stays open + populated (`publishing` flag; `Ctrl+P`/`Ctrl+S`/`Esc` inert, hint shows `… publishing`) until App reports the outcome. Success → `CloseEditAfterPublish()`; a non-401 failure → `ClearPublishing()` + banner, so unsaved text survives a rate-limited publish (`docs/51-compose-to-journal.md`)

Note creation (`n`), editing (`enter`), deletion (`d`), and revision history (`h`) are all active. `PATCH /v1/notes/:id` was fixed server-side in API v0.4.

Key types: `JournalModel`, `SubmitSaveNoteMsg`, `SubmitPublishNoteMsg`, `SubmitDeleteNoteMsg`, `LoadMoreJournalMsg`, `LoadNoteRevisionsMsg`, `LoadNoteRevisionMsg`  
Key methods: `SetNotes(notes, cursor)`, `AppendNotes(notes, cursor)`, `PrependNote(note)`, `UpdateNoteContent(noteID, content, topics)`, `DeleteNote(noteID)`, `CloseEditAfterPublish()`, `ClearPublishing()`, `IsPublishing()`, `SetRevisions(noteID, revisions, cursor)`, `SetRevisionPreview(note)`

#### `search.go`

Full-text search across users, posts, and replies — tab `search` (reached via the global `/` shortcut or `←`/`→` cycling). See `docs/34-search.md`.

- Three modes: query (text input) → preview (grouped, up to 8 hits per category) → type-list (one category, fully paginated). Results stay cached across mode changes.
- `esc` peels back one level at a time — type-list → preview → query (focused) — and, from the query box (the outermost level; no result list is showing there, so there's nothing left to peel back), leaves Search entirely and returns to the screen `/` was pressed from (`App.searchReturn`, the same return-to-origin pattern as `profileReturn`/`postDetailReturn`). Also the escape hatch if a search request fails: `SetError` never changes the view, so this is otherwise the only way back to normal tab/quit navigation. `esc` always blurs the query box on its way out so a later arrival via tab-cycling (which doesn't call `FocusQuery`) never inherits a stuck focused state.
- `j`/`k` navigate a flattened row list (section headers are not selectable); `enter` opens a hit or drills into a "see all" row.
- User hits emit the shared `ShowUserProfileMsg`; post hits emit `ShowSearchPostMsg`; reply hits emit `ShowSearchReplyMsg{PostID, ReplyID}` (fetches the parent post, then scrolls to the reply — same mechanism as the Notifications reply deep-link).
- Post hits support inline images the same as Feed (`RenderPost(..., inlineImagesEnabled, imageSizeUncertain, revealCW)`, `VisibleInlineImages()` via `visibleSlot`); user/reply hits never contribute a slot

Key types: `SearchModel`, `SubmitSearchMsg`, `DrillSearchTypeMsg`, `LoadMoreSearchMsg`, `ShowSearchPostMsg`, `ShowSearchReplyMsg`, `LeaveSearchMsg`  
Key methods: `SetPreview(preview, query)`, `SetTypeResults(hitType, posts, replies, users, cursor)`, `AppendTypeResults(...)`, `FocusQuery()`, `InputFocused()`, `IsInTypeList()`, `LastQuery()`

#### `jukebox.go`

Feed entries with an audio attachment (`GET /v1/posts?audio=1`, or
`genre=<genre>`), tab `jukebox` between `circ` and `journal`, reached via
`g k` or cycling. `f` opens an app-level genre prompt; pages carry their
genre and stale ones are dropped. Hideable from Settings ("show jukebox
tab"). Entries render as track cards (`renderJukeboxCard`, built from the
`trackLayout`/`trackLines`/`trackBlock` pieces post cards share): cover,
title, artist, genre and a meta line, no post content and no content
warning; posts without audio are left out. `jukeboxCover` picks the
attachment's `cover`, else the YouTube thumbnail, else the built-in note;
cover slots set `InlineImageSlot.Cover` (scale up to fill, note
placeholder on failure). No covers on Sixel without a known cell size
(`SharedConfigMsg.ImageSizeUncertain`). `P` plays the selection and queues
the rest; App takes the queue from `Tracks()`, `Genre()` and `NextCursor()`
and filters its own later pages with `JukeboxTracks` (playback lives in
`internal/ui/playback.go`). See `docs/63-jukebox.md`.

Key types: `JukeboxModel`, `LoadJukeboxMsg`, `LoadMoreJukeboxMsg`, `OpenGenrePromptMsg`  
Key methods: `SetFetching(genre)`, `SetPosts(genre, posts, cursor)`, `AppendPosts(genre, posts, cursor)`, `NeedsMore()`, `LoadMoreIfShort()`, `SelectedPostID()`, `Tracks()`, `Genre()`, `NextCursor()`, `GetFocusedURLs()`, `VisibleInlineImages()`  
Key functions: `JukeboxTracks(posts, filterNSFW, mutedTopics)`

#### `globe.go` / `globe_landmask.go`

Rotating globe plotting the caller's own location plus a toggleable marker
set for every guild they belong to (their guild plus up to five
apprenticeships) — tab `globe`, reached via
`g l` or cycling. See `docs/55-globe.md`.

- Pure sphere-projection math (`sphereProject`/`markerScreenPos`/`landAt`) over
  a 720×360 (0.5°/cell) land/ocean bitmap generated from Natural Earth's
  public-domain 1:50m dataset — no rendering dependency, no API client held
  by the screen
- Renders entirely in Unicode quadrant block characters (`classifyGlobeCell`,
  U+2580–259F range), not braille: each pane cell is sampled as a 2×4
  sub-pixel grid (`globeSubCols`/`globeSubRows`, `brailleDotBit` numbering —
  only the sampling geometry is braille-shaped, no braille glyph is ever
  rendered), collapsed to a 2×2 quadrant glyph. Rim cells (the disc's outer
  silhouette) get a single flat land/ocean-majority color; cells fully inside
  the disc render two-tone (land foreground, ocean background), so a
  coastline is a genuine proportional split instead of a majority-vote flip.
  Marker glyphs (`@`/`#`, each followed by a username label) fully override
  the terrain glyph in their cell
- No follow-network marker set: tried and removed, since `GET /v1/follows`
  doesn't return usernames and there's no by-ID location lookup to fall back
  to (`docs/00-api-backlog.md`)
- Guild member locations come from `GetUserGuilds` (the caller's guild plus
  apprenticeships) fanned out to `GetGuildMembers` per guild, merged and
  deduplicated; `App` then paces the per-user profile fetches those
  usernames need (the members-list response doesn't include locations) well
  under the `GET /v1/users/:username` 30/min rate limit — markers pop in
  progressively
- `+`/`-` zoom, `m` toggles guild markers, `space` pauses rotation; no manual
  spin control (matches every other single-pane screen's avoidance of
  arrow/`h`/`l` keys, which are claimed by tab-cycling/list-nav)
- The tab itself can be hidden via Settings ("show globe tab", local-only —
  `config.Config.HideGlobeTab`), which excludes it from `visibleTabs`,
  `leaderRows`, and the `g l` chord, same as Search's hidden entry

Key types: `GlobeModel`  
Key methods: `SetSelf(user)`, `SetGuildMembers(usernames)`, `SetProfile(username, user)`, `NextPending()`, `Requeue(username)`, `Advance()`

#### `compose.go`

Reusable multi-line text editor embedded in Feed, PostDetail, Profile, and C-Mail.

- Built on `bubbles/textarea`
- Enter inserts a paragraph break (`\n\n`); the configurable hard-break key (default alt+enter) inserts a hard line break (two spaces plus `\n`); ctrl+s emits `ComposeSubmitMsg`; ESC emits `ComposeCancelMsg`
- Auto-expands from `composeMinLines=3` to `composeMaxLines=8` as content grows
- Character limit and placeholder text are configurable per embedding screen
- Active/inactive border styling (cyan when focused, dimmed otherwise)

`PostComposePanel` is a unified single-box compose panel for new posts (title, optional slug, body, topics, public/nsfw). Tab cycles through all fields. The `slug` field accepts `[a-z0-9-]` up to 60 chars; an invalid value blocks submit, focuses the slug field, and shows a red inline error. Empty slug is silently omitted from the wire (server generates one). `Ctrl+D` (create mode, non-empty body) emits `ComposeSaveAsNoteMsg` — the host diverts the text to the Journal. A `submitting` flag keeps the panel open + populated between submit and outcome, suppressing `Ctrl+S`/`Ctrl+D`/`Esc` (`docs/51-compose-to-journal.md`).

Key types: `ComposeModel`, `ComposeSubmitMsg` (Content), `ComposeSaveAsNoteMsg` (Content), `ComposeCancelMsg`, `PostComposePanel`  
Key methods (`ComposeModel`): `Open(ctx, placeholder)`, `OpenWithContent(ctx, placeholder, content)`, `SetCharLimit(n)`, `SetWidth(w)`, `IsActive()`, `Content()`, `Close()`  
Key methods (`PostComposePanel`): `Open(defaultPublic)`, `Close()`, `TitleValue()`, `SlugValue()`, `TopicsRaw()`, `IsPublic()`, `IsNSFW()`, `PanelHeight()`, `SetWidth(w)`, `MarkSubmitting()`, `ClearSubmitting()`, `IsSubmitting()`  
Key functions: `ValidateSlug(s string) error`

#### `timeutil.go`

Time formatting helpers used by all screens.

| Function | Purpose |
|---|---|
| `formatTime(t, loc, fmt)` | Same-day → time only; older → "02-Jan-2006 HH:MM" |
| `formatRelativeTime(t, now, loc)` | Returns "Xm ago", "Xh ago", "Xd ago", or "02-Jan" |
| `dayLabel(t, now, loc)` | Returns "today", "yesterday", or "Mon 2 Jan" |
| `swatchBeats(t)` | Swatch Internet Time in @000–@999 format |
| `displayTime(t, loc, setting, compact)` | Routes to one of the above based on `Settings.TimeDisplayFormat` |

---

### `internal/ui/theme`

#### `theme.go`

Color palettes and Lip Gloss style objects for four retro themes, plus a user-editable fifth "custom" theme.

**Layout constants:**

| Constant | Value | Purpose |
|---|---|---|
| `TabBarHeight` | 1 | Height of the tab/menu bar |
| `StatusBarHeight` | 1 | Height of the status bar |
| `SeparatorHeight` | 1 | Height of any horizontal separator |
| `ChromeHeight` | 3 | Sum of the above; used by screens to compute usable height |

**Color variables** (package-level; reassigned by `Set()`):  
`ColorGreen`, `ColorDimGreen`, `ColorCyan`, `ColorYellow`, `ColorRed`, `ColorBackground`, `ColorMuted`, `ColorWhite`, `ColorMeta`

**Style objects** (Lip Gloss; auto-update when `Set()` is called):  
`Base`, `Title`, `Subtle`, `Highlight`, `MeHighlight`, `Error`, `Border`, `ActiveBorder`, `StatusBar`, `Tab`, `ActiveTab`

**Functions:**

| Function | Purpose |
|---|---|
| `Set(name string)` | Applies a theme by name ("cyber", "c64", "vt320", "bland", "custom"); defaults to "cyber" |
| `CurrentName() string` | Returns the active theme name |
| `ValidHex(s string) bool` | Reports whether `s` is a well-formed `#RRGGBB` hex color |
| `(Palette) Valid() bool` | Reports whether the 9 rendered fields of a `Palette` are well-formed hex (`Background`/`CodeBackground` are optional) |
| `SetCustomPalette(p Palette)` | Stores `p` as the "custom" theme's palette; re-applies immediately if "custom" is already active (live preview) |
| `CurrentPalette() Palette` | Returns the colors currently active, as a `Palette` |
| `ParsePost(content string) (Palette, bool)` | Detects and parses a cyberspace.online custom-theme post block; `ok=false` only when no block is found. See `docs/40-custom-themes.md`. |
| `ExpandHome(path string) (string, error)` | Expands a leading `~` to the user's home directory |
| `ExportToFile(path string, p Palette) error` | Writes `p` as indented JSON (mode 0600), expanding `~` |
| `ImportFromFile(path string) (Palette, error)` | Reads/validates a theme file; fails on a missing file, invalid JSON, or JSON that fails `Valid()` |

**`Palette` type:** the data-driven counterpart to the literal `setCyber`/`setC64`/etc. themes, named by UI role rather than color so the theme editor and config file read as "what does this control": `Foreground`, `Dimmed`, `Border`, `Accent`, `Highlight`, `Error`, `BarText`, `Self`, `Meta` (all rendered; map internally to `ColorGreen`, `ColorMuted`, `ColorDimGreen`, `ColorCyan`, `ColorYellow`, `ColorRed`, `ColorBackground`, `ColorWhite`, `ColorMeta` respectively), plus `Background`/`CodeBackground` (reserved, unused by the renderer today, hidden from the editor). `Self` and `Meta` were one field until `ColorWhite` turned out to drive both the own-username highlight and unrelated status-bar text — split so each row controls exactly one thing. Used by the "custom" theme (edited in-TUI, see `docs/40-custom-themes.md`) and exposed for a future "detect theme in a post" feature to build/inspect palettes without touching `theme`'s internals — see that doc's post-field mapping table.

**Themes:**

| Name | Palette |
|---|---|
| **cyber** | Bright green-on-black (#00FF41) with cyan accents (#00FFFF) — default |
| **c64** | Commodore 64 purple background with cyan and bright magenta |
| **vt320** | VT320 terminal dim green with amber accents |
| **bland** | No forced colors — renders in the terminal's own default palette; active/selected states use bold/underline and a thicker active-pane border instead of color |
| **custom** | User-built palette, edited in-TUI via the theme picker (`t`, then `e` on the "custom" row) and persisted to the config file. See `docs/40-custom-themes.md`. |

Because all colors are package variables, styles automatically inherit the new palette when `Set()` is called — no re-initialization needed.

---

### `internal/ui/imgview`

Fetches and displays images in the terminal using native graphics protocols (Kitty, iTerm2, Sixel). Used by Feed/Post Detail's inline rendering and the fullscreen image modal (`o` key). See `docs/plan-inline-images-improvements.md` for the feature's build-out history and known workarounds.

**Protocol detection** (`protocol.go`):

| Identifier | Kind | Purpose |
|---|---|---|
| `GraphicsProtocol` | type | `ProtocolNone`, `ProtocolKitty` (Kitty, Ghostty), `ProtocolITerm2` (iTerm2, WezTerm), `ProtocolSixel` (xterm, foot, mlterm, contour, mintty, yaft, …) |
| `DetectProtocol() GraphicsProtocol` | func | Env-var based (`KITTY_WINDOW_ID`, `TERM_PROGRAM`); returns `ProtocolNone` for an unrecognized terminal, including any Sixel-capable one — Sixel has no reliable env-var signal |
| `ProbeSixel(stdin, stdout *os.File) bool` | func | Active DA1 (Primary Device Attributes) terminal query, only run when `DetectProtocol` returns none; must run before Bubble Tea takes over stdin. Returns `false` on any error, timeout, or non-terminal stdin |
| `ParseDA1SixelSupport(resp []byte) bool` | func | Pure parser for a raw DA1 response, checking for attribute `4` — exported so `ProbeSixel`'s parsing is unit-testable independent of live terminal I/O |
| `ProtocolFromName(name string) (GraphicsProtocol, bool)` | func | Maps `Config.GraphicsProtocol` ("kitty"/"iterm2"/"sixel"/"none") to a protocol, bypassing autodetection — see `docs/41-graphics-protocol-override.md` |

**Encoders** (one file per protocol — `kitty.go`, `iterm2.go`, `sixel.go`): each takes `(img image.Image, maxCols, maxRows, cellPxW, cellPxH int, ..., allowUpscale bool)` and returns the ready-to-write escape sequence plus the computed display size in terminal columns/rows. `allowUpscale=false` (inline thumbnails) never upscales beyond the image's natural pixel size; `allowUpscale=true` (fullscreen modal only) lets the result exceed native size, resampled up via the same bilinear `downscaleToBox`. `cellPxW`/`cellPxH` (from `TerminalCellPixelSize`, run through `EffectiveCellPx` — `<= 0` falls back to an assumed 10×20px cell) matter most for iTerm2 — its `preserveAspectRatio=1` letterboxes against the terminal's real font metrics, so a wrong guess leaves visible blank space; Kitty instead stretches to exactly fill the given box, so a wrong guess there only mildly distorts. `EncodeKitty` additionally takes `placementID`: `0` for the fullscreen modal's anonymous mode (self-heals via a blunt `a=d,d=A` delete-all), non-zero for inline rendering's named placements (never blunt-deletes — see `DeleteKittyPlacement`, which targets exactly one placement). `EncodeSixel` has no terminal-side scale-to-fit, so it downscales/upscales in pixel space itself before encoding (256 colors, hardcoded — true for essentially every Sixel-capable terminal in practice).

**Fetching** (`fetch.go`, `frames.go`, `builtin.go`): `Fetch(ctx, url) (image.Image, error)` and `FetchGIF(ctx, url) (*gif.GIF, error)` (PNG/JPEG/WebP/GIF), capped at 10 MiB response body and ~52 megapixels declared dimensions before decode (matching the API/RTDB client's response cap and guarding against a small file claiming huge dimensions). `GIFFrames(g) (frames, delays)` composites each frame into its own full-canvas RGBA image for the fullscreen modal's animation, bounded at 512 frames and 64M combined frame×width×height pixels. A status other than 200 returns `*HTTPStatusError{Code, Status}`. URLs starting `badge:` go to `FetchBadgeIcon`; URLs starting `builtin:` (`MusicNoteURL`, `MusicNoteGoneURL`) are drawn locally from SVG (Jukebox cover placeholders, 320x180).

**Cell geometry** (`cellsize_unix.go` real impl via `TIOCGWINSZ`, `cellsize_windows.go` stub always returning `ok=false`): `TerminalCellPixelSize(fd int) (cellW, cellH int, ok bool)` — real terminal cell pixel size when available, used by all three encoders' `cellPxW`/`cellPxH` fallback logic above. `NativeCellBox(imgWidth, imgHeight, cellPxW, cellPxH int) (cols, rows int)` — the image's own 1:1-pixel size in cells (ceiling-divided per axis), used by the modal's scale math below.

**Modal scale**: since none of the three protocols let the app read back what it actually rendered at, `Config.ImageScale` (`internal/config/session.go`) is a user-set multiplier on the modal's target box — relative to the image's own native size (`imgview.NativeCellBox`), not the terminal window, so a scale change always has a proportional, visible effect. Applied in `openImageInTerminal` before the box reaches the encoder (`allowUpscale=true`). Also live-adjustable with `+`/`-` while the modal is open — `App.adjustImageScale` steps by 10% of native size, floored at 1 cell, so every press changes the rendered size until the true `[0.2, 2.0]` bound. See `docs/46-image-modal-scale.md`.

---

### `internal/youtube`

Lightweight, unauthenticated helpers for YouTube video links — no `internal/api` dependency (this talks to `youtube.com`, not cyberspace.online). Backs the Song Prompt modal's auto-fill (`docs/49-song-attach.md`).

| Identifier | Kind | Purpose |
|---|---|---|
| `ExtractVideoID(rawURL string) (id string, ok bool)` | func | Recognizes `youtube.com/watch?v=`, `youtu.be/<id>`, `youtube.com/shorts/<id>`, `youtube.com/embed/<id>` (`www.`/`m.` host prefixes accepted). Client-side validation ahead of a fetch or submit — the server itself 400s a non-YouTube `/song` link |
| `FetchMetadata(ctx, rawURL) (title, author string, err error)` | func | GETs YouTube's public oEmbed endpoint, no API key. `author_name` (the channel) stands in for "artist" — oEmbed has no artist/genre field, so genre is always left for the user to fill in manually. Own `http.Client` (8s timeout) and User-Agent, mirroring `internal/ui/imgview/fetch.go`'s pattern for third-party fetches |

---

## Configuration File

Location: `~/.config/cyber-tui/config.json` on Linux and macOS (`$XDG_CONFIG_HOME/cyber-tui/config.json` if set), `%AppData%\cyber-tui\config.json` on Windows. Moved automatically from the legacy `~/.cyber-tui.json`.  
Permissions: `0600` (owner read/write only)

| Field | Type | Default | Purpose |
|---|---|---|---|
| `refreshToken` | string | — | Saved on login; used for auto-login |
| `username` | string | — | Saved on login |
| `email` | string | — | Saved on login |
| `savedAt` | string | — | ISO timestamp of last login |
| `density` | string | `""` | `""` = dense, `"relaxed"` = blank lines between items |
| `timezone` | string | `"UTC"` | UTC offset label (e.g. "UTC+5:30") |
| `theme` | string | `"cyber"` | `"cyber"`, `"c64"`, `"vt320"`, `"bland"`, or `"custom"` |
| `customPalette` | object \| null | `null` | 8-hex-color palette for the "custom" theme, set via the in-TUI theme editor (`docs/40-custom-themes.md`) |
| `apiBaseURL` | string | `"https://api.cyberspace.online"` | Override for development |
| `allowInsecureApi` | bool | `false` | Permit a plain `http://` `apiBaseURL` to a non-loopback host |
| `useMock` | bool | `false` | Use `MockClient` instead of real API |
| `debug` | bool | `false` | Write a metadata-only debug log to `logs/debug-<stamp>.log` next to the config file (newest 10 kept). Toggle in Settings > advanced; applies on next launch. Crash stack traces go to `crash-<stamp>.log` in the same dir regardless of this setting |
| `autoEmail` | string | — | Pre-fill email on login screen |
| `autoPassword` | string | — | Pre-fill password (plain text; not recommended) |
| `sshListenAddr` | string | — | Enable SSH server mode (e.g. `":2222"`) |
| `sshHostKeyPath` | string | — | Path to SSH host private key |
| `allowRemoteSsh` | bool | `false` | Permit `sshListenAddr` to bind a non-loopback address. SSH server mode is unauthenticated, so this is off by default |
| `wanderLust` | bool | `false` | Wander mode toggle; `true` = on, `false` = off |
| `lastWandered` | string | `""` (= never) | ISO timestamp of last wander mode update |
| `graphicsProtocol` | string | `""` (autodetect) | `"kitty"`, `"iterm2"`, `"sixel"`, or `"none"` — bypasses autodetection when it's unreliable (e.g. mintty/Git Bash). Also editable live from the Settings screen (nested under "image viewer", terminal-only) as `"auto"`/`"kitty"`/`"iterm2"`/`"sixel"` — `"none"` stays config-file-only. See `docs/41-graphics-protocol-override.md` |
| `imageScale` | number | `0` (= `1.0`) | Multiplier on the fullscreen image modal's display size, relative to the image's own native (1:1 pixel) size — not the terminal window. Clamped to `[0.2, 2.0]`; upscaling past native resolution is allowed (only for the modal). Also live-adjustable with `+`/`-` while the modal is open (session-only, guaranteed at least a 1-cell step per press). See `docs/46-image-modal-scale.md` |
| `hardBreakKey` | string | `""` (= `"alt+enter"`) | Key that inserts a line break: a markdown hard line break in post/reply compose, a plain newline in the cIRC/C-Mail compose box. It is one Bubble Tea key string with a ctrl, alt or shift modifier (e.g. `"ctrl+l"`). Validated by `screens.ValidateHardBreakKey`; an invalid value falls back to `alt+enter`. Editable from the Settings screen ("line break key", captured by keypress) |
| `hideGlobeTab` | bool | `false` | Removes the Globe tab from the tab bar/nav sidebar, arrow-key cycling, and the `g l` leader chord. Editable from the Settings screen ("show globe tab", inverted) |
| `hideJukeboxTab` | bool | `false` | Same for the Jukebox tab and `g k`. Editable from the Settings screen ("show jukebox tab", inverted) |
| `noAudioPlayback` | bool | `false` | Turns in-app playback through mpv off: `P` opens the track in the browser and the player keys are not bound. Editable from the Settings screen ("play music in app" in the "media" group, inverted) |

---

## Key Architectural Patterns

### Message-Driven Updates

All state changes flow through Bubble Tea messages. Screens emit domain-specific messages (`ShowPostMsg`, `SubmitLoginMsg`, `LoadMoreFeedMsg`). `App.Update()` intercepts these, dispatches API calls (as Bubble Tea `Cmd`s), and triggers screen transitions. Screens never call the API directly.

### Single Responsibility Packages

Each package has one job: `model/` holds types only, `rtdb/` knows nothing about app logic, `theme/` knows nothing about screens. The `ui/app.go` file is the only place that wires them together.

### Shared Configuration Broadcast

`App` sends `SharedConfigMsg` to every screen after a window resize, theme change, or settings save. Screens read only the fields they care about. This avoids point-to-point coupling between App and each screen.

### Transparent Token Refresh

`HTTPClient.doRequest()` catches 401 responses, calls `refresh()`, and retries the original request once. The UI layer never sees the refresh; it only ever receives the final success or a non-401 error.

### Cursor-Based Pagination

Feed and Notifications use opaque cursors (not page offsets). `App` stores the last cursor per screen and fires a load-more command when the viewport reaches the bottom. An empty cursor signals the last page.

### Two-Client Model

`HTTPClient` and `MockClient` both satisfy the `api.Client` interface. `main.go` selects one at startup based on config. The entire UI layer — App, screens, SSH server — is written against the interface, not the concrete type.

### Screen Polymorphism via Composition

All screens implement Bubble Tea's `Model` interface. `ComposeModel` is embedded directly in Feed, PostDetail, Profile, and C-Mail rather than being a separate screen, giving each a self-contained text editor without duplication.

---

## Keyboard Shortcuts

### Global

The leader key reaches all 13 screens. It is derived from the single
`menuTabs` slice in `internal/ui/layout.go`, so it can never disagree with
the tab bar.

**Numeric aliases** are off (`numberKeysEnabled = false` in
`internal/ui/layout_tabs.go`) since the Jukebox tab: they map by position,
so inserting a tab shifts every number after it, and they never covered
every tab. `screenForNumber` and its tests are kept so they can be switched
back on.

**Leader key** — `g` ("go to") arms a pending state; the very next keypress
resolves against a mnemonic map to jump directly to any of the 13 screens. An
unmapped follow-up key silently cancels the pending state rather than doing
anything. The mnemonic letter is shown highlighted inline within each tab's
label on the tab bar / nav sidebar as a hint:

| Chord | Screen | Chord | Screen |
|---|---|---|---|
| `g f` | Feed | `g t` | Topics |
| `g n` | Notifications | `g p` | Profile |
| `g m` | C-Mail | `g s` | Search |
| `g i` | CIRC | `g e` | Settings |
| `g k` | Jukebox | `g l` | Globe |
| `g j` | Journal | | |
| `g b` | Bookmarks | | |
| `g g` | Guilds | | |

Only plain letters are used — no `alt+`, function keys, or `ctrl+`/`shift+`
combinations — since those are caught inconsistently by terminal emulators,
window managers, or (for `ctrl+`/`shift+` on non-letter keys) aren't
reliably distinguishable without the Kitty keyboard protocol. `g` isn't
bound to anything on its own, so there's no ambiguity or timeout to manage.

**Search is hidden from the tab bar and from `←`/`→` cycling** — `menuTabs`' `search` entry has
`hidden: true` (`internal/ui/layout.go`), so `visibleTabs()` (what actually
renders and what cycling iterates over) skips it, the same treatment
`screenPostDetail` already had. It's an explicit-entry-only destination:
the only ways in are `g s` and `/`, and both always land in a focused query
box (`SearchModel.FocusQuery()`) regardless of whatever state Search was
last left in — unlike cycling, which for every other screen intentionally
just resumes wherever it was left. `screenForMnemonic` and the help modal's
leader-key legend still list `g s` normally; only the rendered tab
list/cycling exclude it.

Other global keys:

| Key | Action |
|---|---|
| `←` / `→` | Cycle tabs left / right (does not include Search, which is hidden — see above) |
| `ctrl+←` / `ctrl+→` | Same as `←`/`→`, but reaches the handler even while a compose input is focused |
| `/` | Search — jumps to the Search screen with the query box focused. No-op while any screen's compose input is focused (so `/dice`, `/me`, etc. still type normally in CIRC/C-Mail); no ctrl-twin — a `ctrl+/` shortcut was tried and removed since the byte a physical ctrl+/ keystroke sends is inconsistent across terminals (0x1F on most, a literal NUL on e.g. Git Bash/MinTTY, itself ambiguous there with `ctrl+space`/`ctrl+2`/`ctrl+@`) |
| `v` | Toggle dense / relaxed display |
| `?` | Help modal (no ctrl-twin exists — `ctrl+?` is indistinguishable from `ctrl+backspace`/DEL in most terminals) |
| `t` | Theme picker |
| `ctrl+t` | Same as `t`, but reaches the handler even while a compose input is focused |
| `o` | Open URLs/images from the focused item (direct-open if one, picker if several) — no-op while any screen's compose input is focused. An image opens in the fullscreen modal if a graphics protocol was detected and the Image Viewer setting isn't "browser" (otherwise it opens in the OS browser); `←`/`→` cycle multiple images from the same post without closing the modal, `+`/`-` scale the image live (session-only, see `docs/46-image-modal-scale.md`), any other key closes it |
| `ctrl+o` | Same as `o`, but reaches the handler even while a compose input is focused — the only way to open links in CIRC/C-Mail, since their input is focused for the entire detail view, not just a transient compose sub-mode |
| `q` / `ctrl+c` | Quit |
| `ctrl+q` | Same as `q`, but reaches the handler even while a compose input is focused (`ctrl+c` already worked as a hard escape hatch; `ctrl+q` matches the bare-key mnemonic) |

Player keys, local mode with "play music in app" on, every tab except
Login (see `docs/63-jukebox.md`, "Playback"):

| Key | Action |
|---|---|
| `P` | Play the selected track: Jukebox (queues the rest), Feed, Post Detail. Guilds keeps `P` for promote |
| `s` | Pause / resume |
| `ctrl+y` | Same as `s`, but reaches the handler while a compose input is focused |
| `S` | Stop and clear the queue |
| `<` / `>` | Previous / next track |
| `[` / `]` | Volume down / up by 5 |

The `ctrl+`-prefixed rows above (`ctrl+q`, `ctrl+t`, `ctrl+←`/`ctrl+→`) exist specifically so CIRC/C-Mail's detail view — where the compose input holds focus for the screen's entire lifetime, not just a transient sub-mode — can still reach these global shortcuts; see `activeScreenHasFocusedInput()`'s exemption list in `app.go`.

Timezone is set from the Settings screen's own field (`tab`/`shift+tab` to
cycle), not a global shortcut.

### Login

| Key | Action |
|---|---|
| `tab` / `↓` | Next field |
| `↑` | Previous field |
| `enter` | Submit (on password field) |

### Profile (view mode)

| Key | Action |
|---|---|
| `tab` | Next sub-tab (Info → Posts → Replies → Following → Followers) |
| `shift+tab` | Previous sub-tab |
| `j` / `↓` | Next item in list tab |
| `k` / `↑` | Previous item in list tab |
| `enter` | Open post (Posts/Replies tabs) or view user profile (Following/Followers tabs) |
| `e` | Edit profile (own profile, Info tab) |
| `f` | Follow / unfollow (read-only profiles) |
| `c` | Start C-Mail conversation (read-only profiles only) |
| `p` | Poke (read-only profiles only) |
| `esc` | Back to previous screen |

### Feed

| Key | Action |
|---|---|
| `j` / `↓` | Next post |
| `k` / `↑` | Previous post (at top → refresh) |
| `enter` | Open post detail |
| `r` | Reply to selected post |
| `n` | New post |
| `d` | Delete selected post (own posts only — prompts y/n) |
| `e` | Edit selected post (own posts, supporter account, within 5 min of publishing — see `docs/43-edit-post.md`) |
| `p` | View author's profile |
| `c` | Start C-Mail conversation with post author |
| `w` | Watch / unwatch the selected thread |
| `P` | Play the selected post's track (that track only) |

### Post Detail

| Key | Action |
|---|---|
| `j` / `↓` | Scroll down / next reply |
| `k` / `↑` | Scroll up / previous reply |
| `r` | Reply to selected post or reply |
| `d` | Delete selected post or reply (own content only — prompts y/n) |
| `e` | Edit selected post or reply (own content, supporter account, within 5 min of publishing — see `docs/43-edit-post.md`) |
| `p` | View author's profile |
| `c` | Start C-Mail conversation with focused author |
| `w` | Watch / unwatch the thread (root post focused only; no-op on replies) |
| `T` | Preview a theme detected in the post's body (root post focused only) — opens the theme editor prefilled from it; hint only shown when one is detected. See `docs/40-custom-themes.md`. |
| `P` | Play the post's track (that track only; replies' tracks are not played) |
| `esc` | Back to feed |

### Compose

**Reply/inline compose** (`ComposeModel` — replies, guild/topic threads,
CIRC/C-Mail messages): `enter` inserts a paragraph break (`\n\n`) rather than
submitting. Most terminals can't distinguish `shift+enter` from `enter`
without the Kitty keyboard protocol, so a hard line break has its own
configurable key (default `alt+enter`) that inserts two trailing spaces plus a
newline, which the website renders as `<br>`. The website folds a bare single
newline into a space, so a bracketed paste has its single newlines converted to
hard breaks (blank lines are kept, runs of blank lines collapse to one, fenced
code blocks are left as pasted).

| Key | Action |
|---|---|
| `enter` | Insert paragraph break |
| `alt+enter` (configurable) | Insert hard line break |
| `ctrl+s` | Submit |
| `esc` | Cancel |

**New post panel** (`PostComposePanel` — Feed's `n`, guild/topic new-thread):
a single panel with title, slug, body, topics, and public/NSFW checkbox
fields.

| Key | Action |
|---|---|
| `tab` / `shift+tab` | Cycle fields: title → slug → body → topics → public → NSFW |
| `space` | Toggle the focused checkbox field (public / NSFW) |
| `ctrl+s` | Submit (validates the slug field first; invalid slug refocuses it with an inline error) |
| `ctrl+d` | Feed only, new post only: save what's written as a private Journal note instead of publishing (`docs/51-compose-to-journal.md`) |
| `esc` | Cancel |

The panel stays open and populated between submit and outcome (`ctrl+s`/`ctrl+d`/`esc` inert, hint shows `… posting`); a failed publish reopens it with the fields intact so a rate-limited post isn't lost. Same for the Journal editor's `ctrl+p` publish.

**Hard line break key.** Set in Settings under "chat & compose" > "hard line break
key": press `enter` on the row, then the combo. Every binding must include a
modifier (ctrl, alt or shift) so plain typing is never affected. If the
terminal intercepts `alt+enter`, bind another combo such as `ctrl+l`. While
capturing, every key except `ctrl+c` goes to the settings row (`esc` cancels),
and combos compose already uses are rejected with the reason: `ctrl+s`,
`ctrl+d`, `ctrl+p`, `shift+tab`, the global `ctrl+o/q/t/]/g/j/left/right`, and
the textarea's editing keys. Logic lives in `internal/ui/screens/hardbreak.go`.

### Icon Picker

`Ctrl+]` (`internal/ui/screens/iconpicker.go`) opens a modal over any focused
compose input: tabs between icon sets, a live search box, and a scrollable
list. Two tabs — Emoji and Kaomoji.

| Key | Action |
|---|---|
| `tab` / `shift+tab` | Switch icon set |
| `↑`/`↓`, `pgup`/`pgdn` | Move selection |
| (typing) | Filter the active set by name |
| `enter` | Insert the selected icon and close the picker |
| `ctrl+n` | Insert the selected icon and leave the picker open, for inserting several in a row |
| `esc` | Close without inserting |

### Song Prompt

`ctrl+j` (`internal/ui/screens/songprompt.go`) opens a modal (supporter
accounts only) for attaching a YouTube track: URL, Artist (max 100 chars),
Title (max 150), Genre (max 50, lowercased on read). All three of
Artist/Title/Genre are required — matches the API's documented shape for a
post/reply audio attachment. Artist/Title auto-fill best-effort from the URL
via `internal/youtube`'s oEmbed lookup; Genre is always manual (oEmbed has no
genre field). Opens from CIRC's composer, Feed's new-post panel, and Post
Detail's edit panel/reply compose — not C-Mail
(`docs/49-song-attach.md`, `docs/50-post-reply-attachments.md`).

| Key | Action |
|---|---|
| `tab` / `shift+tab` | Cycle fields: url → artist → title → genre |
| `enter` on url | Validate the URL and fetch artist/title metadata, advancing focus to artist |
| `enter` on artist/title | Advance focus (same as tab) |
| `enter` on genre, or `ctrl+s` | Submit — in CIRC, hands the built `/song ...` command to the composer (still requires `enter` there to send); on a post/reply target, sets a native audio attachment directly |
| `esc` | Cancel without inserting anything |

### Notifications

| Key | Action |
|---|---|
| `j` / `↓` | Next notification |
| `k` / `↑` | Previous (at top → refresh) |
| `enter` | Jump to referenced post/reply |
| `m` | Mark selected as read |
| `M` | Mark all as read |
| `u` | Toggle unread-only filter |
| `f` | Open category filter panel (single-select, live-apply) |
| `c` | Start C-Mail conversation with notification actor |

### C-Mail

**List mode**

| Key | Action |
|---|---|
| `j` / `↓` | Next conversation |
| `k` / `↑` | Previous conversation |
| `enter` | Open conversation (detail mode) |

**Detail mode**

| Key | Action |
|---|---|
| `↑` | Scroll message history up |
| `↓` | Scroll message history down |
| `enter` | Send message (when input non-empty) |
| `esc` | Return to list mode — or, if this conversation was opened via `c` / a `dm_message` notification, leave C-Mail entirely and return to that origin screen |
| `ctrl+o` | Open URLs/images found across the loaded conversation (plain `o` is captured by the compose input) |
| all other | Forwarded to compose input (`j`/`k` type normally) |

**From other screens**

| Key | Action |
|---|---|
| `c` | Start or open C-Mail conversation with highlighted user (feed, post detail, notifications, read-only profile) — self-DM is a no-op |
| `enter` on a `dm_message` notification | Same as `c` |

### CIRC

**List mode**

| Key | Action |
|---|---|
| `j` / `↓` | Next room |
| `k` / `↑` | Previous room |
| `enter` | Open room (detail mode) |

**Detail mode**

| Key | Action |
|---|---|
| `↑` | Scroll message history up (reaching the top loads older history) |
| `↓` | Scroll message history down |
| `enter` | Send message (when input non-empty) |
| `esc` | Return to list mode — or, if this room was opened via a `chat_mention` notification, leave Chatrooms entirely and return to that origin screen |
| `ctrl+o` | Open URLs/images found across the loaded room history (plain `o` is captured by the compose input) |
| `ctrl+j` | Open the Song Prompt modal to attach a YouTube track (supporter accounts only — a non-supporter gets a local `*** song attachments require supporter status` notice instead) |
| all other | Forwarded to compose input |

### Search

`esc` peels back one level at a time, same as everywhere else in the app, and — once there's nothing left to peel back — leaves Search entirely and returns to whichever screen `/` was pressed from (the same return-to-origin pattern `p` → profile → `esc` uses):

type-list → preview → query (focused) → **origin screen**

| Key | Action |
|---|---|
| `j` / `↓` | Next row (skips section headers) |
| `k` / `↑` | Previous row |
| `enter` | Submit the query (in query mode); open the selected hit or drill into a "see all" row (in preview/type-list) |
| `esc` | Step back one level per the chain above |

### Settings

| Key | Action |
|---|---|
| `j` / `↓` | Next setting |
| `k` / `↑` | Previous setting |
| `space` / `enter` | Toggle boolean / cycle enum |
| `ctrl+s` | Save |
| `esc` | Discard |

---

## Dependencies

Listed from `go.mod`. Only direct dependencies:

| Module | Version | Purpose |
|---|---|---|
| `github.com/charmbracelet/bubbles` | v1.0.0 | UI components: textinput, viewport, textarea |
| `github.com/charmbracelet/bubbletea` | v1.3.10 | TUI event loop and model framework |
| `github.com/charmbracelet/lipgloss` | v1.1.0 | Terminal styling: colors, borders, layout |
| `github.com/charmbracelet/ssh` | v0.0.0-20250826160808-ebfa259c7309 | SSH protocol library |
| `github.com/charmbracelet/wish` | v1.4.7 | SSH server middleware wrapping Bubble Tea |
| `github.com/mattn/go-sixel` | v0.0.12 | Sixel graphics protocol encoding (`internal/ui/imgview`) |
| `github.com/muesli/cancelreader` | v0.2.2 | Cancelable stdin reads for the Sixel DA1 capability probe (`imgview.ProbeSixel`) |
| `github.com/srwiley/oksvg` | v0.0.0-20221011165216-be6e8873101c | SVG parsing for badge icons (`imgview.FetchBadgeIcon`) and the built-in music note images (`imgview/builtin.go`) — see `docs/48-badge-icons.md` |
| `github.com/srwiley/rasterx` | v0.0.0-20220730225603-2ab79fcdd4ef | SVG rasterization paired with oksvg above |
| `golang.org/x/image` | v0.44.0 | WebP decoding and image scaling (`internal/ui/imgview`) |
| `golang.org/x/term` | v0.44.0 | Raw terminal mode for the Sixel DA1 probe |

Runtime programs, optional: `mpv` for in-app playback, and `yt-dlp` for its
YouTube tracks. Neither is linked or needed to build; without mpv, tracks
open in the browser.

Several other direct dependencies (`goldmark` for markdown, `go-colorful`/`go-runewidth` for
theming/rendering, etc.) predate this table's last update and aren't listed above — see
`go.mod` for the authoritative current list. 32+ transitive dependencies cover color
detection, terminal input, crypto (SSH), and other library support.

---

## Build & Test

```bash
# Build with version injection (recommended)
make build          # outputs to dist/cyber-tui

# Build without version (dev/quick)
go build -o cyber-tui ./cmd/cyber-tui

# Print version
./dist/cyber-tui --version

# Run all tests
go test ./...

# Static analysis
go vet ./...
```

### Versioning

Version metadata is injected at build time via `-ldflags` from `Makefile`. The version package (`internal/version`) defines three vars — `Version`, `Commit`, `Date` — defaulting to `"dev"/"none"/"unknown"` for untagged builds.

Release tags follow semver: `git tag -a v0.1.0 -m "v0.1.0"`. The `--version` flag and the help modal (`?`) both display the current version.

### Release Platforms

`.github/workflows/release.yml` (and the mirrored `make build-all`) cross-compile release binaries for: `linux/amd64`, `linux/arm64`, `linux/arm` (`GOARM=7`, e.g. Raspberry Pi 3 on a 32-bit OS — asset name `cyber-tui-linux-armv7l`), `darwin/amd64`, `darwin/arm64`, and `windows/amd64`.

---

## Deferred / Known Limitations

| Area | Status |
|---|---|
| **Chatrooms API** | UI fully built; REST integration deferred (server paths not finalized) |
| **HTTPClient thread safety** | Resolved: `tokens` is guarded by a `sync.Mutex` (see `docs/30-security-hardening.md`) |
| **Settings — deferred fields** | `iconTheme`, `followedTopics` are read from the API but intentionally excluded from PATCH until the server-side feature is finalized. (`mutedTopics` *is* PATCHed as of feature 54 — see `docs/54-muted-topics.md`; `imagePixelSize` as of feature 59 — see `docs/59-image-pixel-size.md`; `imageColor` as of feature 60, see `docs/60-image-color.md`.) `mutedUsersByRoom` is also read but excluded from PATCH for a different reason — it's server-managed via `/mute` slash commands only (see `docs/37-circ-mute.md`), never client-patched |
| **Journal write operations** | Fully operational. `PATCH /v1/notes/:id` was fixed server-side in API v0.4. |
| **Post/reply deletion** | Wired and working — `d` key in Feed (own posts) and Post Detail (own posts and replies) |
| **Attachments** | Images render inline (Feed, Post Detail, Search, Topics, Guilds post lists, C-Mail, cIRC, Profile — gated by the InlineImages setting; see `docs/45-inline-images-everywhere.md`) and open in a fullscreen modal (`o`) via `internal/ui/imgview` (Kitty/iTerm2/Sixel, falling back to the OS browser when no protocol is detected or the Image Viewer setting is "browser"). YouTube audio attachments can be composed via the `ctrl+j` Song Prompt modal (`docs/49-song-attach.md`, `docs/50-post-reply-attachments.md`, supporter accounts only) in cIRC, posts, and replies — not yet available in C-Mail. artist/title/genre are all required (max 100/150/50 chars, genre lowercased). Native image/gif attachment on posts/replies (added in `docs/50-post-reply-attachments.md`) was removed 2026-08-28: API v0.8.7 rejects `type: "image"` in a post/reply's `attachments`, and rejects inline markdown images in `content` too unless the URL is `bunker.cyberspace.online`-hosted (website-upload-only) — `ctrl+g` on Feed/Post Detail now warns instead of attaching |
| **Badge icons — supporter only, posts/replies not covered** | A real inline supporter badge icon renders next to usernames on Profile and the C-Mail detail header (`docs/48-badge-icons.md`). Two things it does NOT cover: (1) Feed/Post Detail/Search/Topics/Bookmarks — post/reply API payloads carry no author badge data at all, only `authorId`/`authorUsername`; would need a per-author `GET /v1/users/:username` fetch-and-cache subsystem or the API adding these fields directly. (2) Guild badges (Guilds list icon, Profile's guild badge) — attempted and reverted, since `Guild.Icon`/`GuildIcon` values are confirmed live to be Unicode/CLDR emoji character names or an unidentified `dinkie-icons:` set, not the Lucide/Phosphor scheme `SupporterIcon` uses. See `docs/00-api-backlog.md`. |
| **iTerm2/Sixel inline-image repaint workarounds** | First real-terminal testing of the feature (native macOS iTerm2, this was previously only eyeballed on Kitty) found several rendering bugs whose fixes lean on genuine workarounds rather than clean solutions — an inert dirty-marker byte to force Bubble Tea's per-line diff to reissue a line, and explicit on-screen-rectangle tracking to erase stale image pixels (iTerm2/Sixel have no placement/compositing concept like Kitty's). A residual single-line flash on a selection change touching a visible image was evaluated and accepted rather than fixed. See `docs/plan-inline-images-improvements.md` §8 for what each workaround depends on and when to revisit it. On Windows specifically, Sixel detection via `imgview.ProbeSixel`'s DA1 query has been observed to never receive a response from WezTerm — `DetectProtocol()`'s env-var check (`TERM_PROGRAM=WezTerm` → iTerm2 protocol) is the reliable path there instead |
| **Inline/fullscreen images on Windows: known, accepted limitation** | Do not reliably render — a fragment appears in the wrong screen position instead. This is a Windows/ConPTY problem, not a WezTerm one: WezTerm supports the iTerm2 protocol per its own docs, and the same escape sequence renders correctly on real iTerm2 (macOS, no ConPTY involved) and in isolated replay outside Bubble Tea. Root cause: `injectInlineImages` batches each image's cursor-position (CUP) escape with the image OSC sequence into one write, and Bubble Tea's renderer (`standard_renderer.go`, vendored) always appends its own trailing cursor-position CSI after all frame content in the same syscall write — ConPTY (Windows' only pty layer, unavoidable for a native Win32 console app) is known to reorder an OSC relative to a CSI that follows it in the same write (`microsoft/terminal#17314`). Every graphics protocol this app supports has turned up a confirmed or documented Windows-specific problem during this investigation, not just iTerm2 — Kitty is unimplemented on WezTerm's Windows build entirely (`wezterm/wezterm#5757`), and Sixel is documented broken there too (`wezterm/wezterm#5758`). The workaround is Settings → Image Viewer → `browser`, which routes `o` through the OS browser instead (fully functional) and simply skips inline thumbnails; the app previously surfaced a one-time post-login notice pointing at this on Windows but it was removed as too noisy — the limitation is unchanged, just no longer announced on every login. Not fixable within cyber-tui without bypassing Bubble Tea's renderer for image writes entirely — judged not worth the architectural risk for a Windows-only ConPTY bug; not planned, and deliberately not auto-disabled (kept fully user-controlled via the existing toggle). See `docs/plan-inline-images-improvements.md` §9 for the full investigation. The unrelated fixes found along the way (WezTerm's own scroll-on-last-line bug, and images not being downscaled to their display size before encoding) are kept — both genuinely correct regardless of this outcome |
| **Note revision pagination** | `GetNoteRevisions` cursor is implemented in the API client but the UI loads only the first page |
| **Profile navigation depth** | Navigating from a Following/Followers tab to another user's profile is single-level; ESC returns to the original `profileReturn` destination, not the intermediate profile |
| **Feed position — deep pagination** | When returning to the Feed tab, the selected post is restored by ID from the fresh first-page load. If the post was reached via pagination it will not be in page 1 and the feed falls back to the top. Fix options: re-fetch pages sequentially until found (expensive), or skip the tab-switch reload (stale data). Neither is warranted for typical usage. |
| **Ambiguous-width character stripping** | Unicode EAW = "A" characters (kaomoji symbols, `©`, `®`, `™`, Greek letters, etc.) are stripped at two points: (1) `stripAmbiguousRunes` in `internal/ui/markdown/renderer.go` strips non-letter ones from post/reply/cIRC content at render time; (2) `filterAmbiguousKeyMsg` in `internal/ui/screens/shared.go` intercepts `tea.KeyRunes` messages before they reach any `textarea` or `textinput` component (compose, topics, profile fields, C-Mail, chatrooms). Their column width is undefined and varies by terminal/font, causing border overflow and cursor misalignment. Wide (CJK), halfwidth, zero-width, and *letter* characters (`unicode.IsLetter`) are unaffected even if ambiguous-width — this is why the icon picker's kaomoji corpus (`internal/emoji/kaomoji_data.go`) was curated to prefer letters and ASCII lookalikes (`v`, `>`/`<`, `o`, `^`, `Ɐ`, `ღ`, `口`, etc.) over the raw symbols they visually resemble: those symbols displayed fine in the picker itself (its bordered box auto-sizes to content, so a width-1/2 mismeasurement is invisible) but were silently blanked to spaces once the same text passed through `stripAmbiguousRunes` on post/cIRC render. |
| **Globe — no global user directory, first-page-only marker lists** | The API has no endpoint listing all users, so the globe can only ever plot the caller's own location plus the members of every guild they belong to (`docs/55-globe.md`). Each guild's member list uses the API's default first page only — a guild larger than one page shows a subset of members until this is revisited with auto-pagination. Follow-network markers were tried and removed: `GET /v1/follows` doesn't return usernames, and unlike the profile Following/Followers tabs there's no by-ID fallback for resolving a location (`docs/00-api-backlog.md`). |
| **C-Mail detail viewport height has no floor — potential panic on a very short terminal** | `CMailModel`'s `tea.WindowSizeMsg` handler computes `detailH := msg.Height - theme.ChromeHeight - cmailDetailChrome` with no `if detailH < 1 { detailH = 1 }` clamp, unlike `ChatroomsModel.viewportHeight()`'s equivalent. A short enough terminal height drives it negative, and bubbles' `viewport.Model.visibleLines()`/`GotoBottom()` panics on a negative `Height` (slice bounds out of range). Not hit by any real terminal size — found via an overly-aggressive test height (5 rows) while testing the inline-images sticky-bottom fix (`docs/45-inline-images-everywhere.md`) — but worth a one-line fix (mirror `ChatroomsModel`'s clamp) next time `cmail.go` is touched. |

---

## Code & Security Reviews

Periodic full-repository audits, tracked as dated snapshots so successive reviews can be diffed against each other. Findings are actioned separately (see each report's Actionable Recommendations table); this doc's Deferred/Known Limitations table above tracks accepted long-term gaps.

| Date | Commit | Report |
|---|---|---|
| 2026-07-24 | `8835173` | [`docs/reviews/2026-07-24-code-security-review.md`](reviews/2026-07-24-code-security-review.md) |
