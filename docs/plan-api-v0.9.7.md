# Plan: API v0.9.7 alignment

Branch: `feature/api-v0.9.7` off `dev`.

## Goal

Close the gap between the client (complete up to v0.9.5, see
`docs/00-api-backlog.md`) and API v0.9.7. Changes are in
`docs/api-diff-v0.9.5-to-v0.9.7.diff` (committed on `chore/api-docs-v0.9.7`).

v0.9.7 adds three things:

1. Account-state `403`s on login, refresh and every authenticated endpoint:
   - `403 BANNED`: account banned or disabled
   - `403 FORBIDDEN`, `Account is deleted`
   - `403 FORBIDDEN`, `Account is scheduled for deletion. Sign in again to keep it.`
     (the server could not cancel the pending deletion)
2. Logging in during the 30-day grace period after a deletion request
   cancels the deletion. Server-side only; no client change.
3. `GET /v1/posts` filters: `audio=1` (jukebox, only entries with an audio
   attachment) and `genre=<slug>` (implies `audio=1`; case-insensitive,
   spaces count as hyphens).

## Current behaviour (traced)

- Login (`Login`, `internal/api/client.go:1372`): the 403 arrives as an
  `*APIError`. The login screen prints it raw
  (`internal/ui/screens/login.go:190`), for example
  `error: API error BANNED (403): ...`. Works, but reads badly.
- Refresh (`refresh`, `internal/api/client.go:917`): any error envelope or
  non-200 response becomes `ErrUnauthorized`, so the account state is lost:
  - mid-session: `handleUnauthorized` (`internal/ui/app.go:3044`) signs out
    and shows "session expired, please log in again"
  - at startup (`tokenLoginCmd`, `internal/ui/app.go:4913`): the login screen
    shows the generic 401 text, and the saved refresh token is not cleared,
    so every launch retries it
- Any other endpoint mid-session (`doRequest`, `internal/api/client.go:832`):
  a 403 only triggers a refresh on 401, so a ban shows up as a generic error
  banner per failed request (`handleErr`, `friendlyErr`). Background polls
  (feed, notifications) keep firing and keep failing, and RTDB streams stay
  open until the idToken expires.

## Phases

Each phase is tested and shown before the next starts.

### Phase 1: account-state errors in the API layer

- Add `AccountBlocked(err) (reason string, ok bool)` to `internal/api`. It is
  true for `BANNED` (any endpoint), and for `FORBIDDEN` only when the message
  is one of the two documented account messages. `FORBIDDEN` is also the
  code for ordinary permission errors (for example editing someone else's
  post), so matching on the code alone would sign people out wrongly.
- `refresh()`: when the error envelope is account-blocked, return that
  `*APIError` instead of `ErrUnauthorized`. All other failures keep
  returning `ErrUnauthorized`.
- `doRequest`: no change. A 403 from a regular endpoint already surfaces as
  an `*APIError`.
- Mock client: a way to make login/refresh/any call return each of the three
  403s, for tests and manual checks.
- Tests (httptest): `AccountBlocked` for each documented case, an ordinary
  `FORBIDDEN` returns false, `refresh` passes account errors through and still
  maps other failures to `ErrUnauthorized`.

### Phase 2: account-state errors in the UI

- `friendlyErr`: plain text for each case:
  - banned: "This account is banned or disabled."
  - deleted: "This account has been deleted."
  - scheduled for deletion: "Couldn't cancel the pending account deletion. Try again, or sign in on the website."
- Login screen (`Login` and `tokenLoginCmd`): show that text instead of the
  raw error. At startup, an account-blocked refresh also clears the saved
  refresh token, like `handleUnauthorized` does.
- Mid-session: treat an account-blocked error like `ErrUnauthorized` in
  `handleUnauthorized`: sign out, cancel RTDB subscriptions, clear the refresh
  token, bump `sessionGen` so polls stop, then show the specific message
  instead of "session expired".
- Tests: login screen text per case; an account-blocked error mid-session
  ends on the login screen with the right banner, the refresh token cleared,
  and no further polls.
- Manual check with the mock client. A real banned/deleted account is not
  available for a live check.

### Phase 3: honour `hideAudioInFeed`

Not new in v0.9.7, but found while checking the feed filters. The setting is
in the API, and the TUI dropped it in `6a67f21` (2026-06-01) as web-only. The
TUI has rendered audio attachments since then, so the setting now has an
effect here.

Live check (2026-12-14, `apifetch`, `hideAudioInFeed: true`): the server does
not filter. 32 of 199 `GET /v1/posts` entries had an audio attachment, and
all 32 also appear in `GET /v1/posts?audio=1`. The client must hide them.

- API and model: `HideAudioInFeed` in `model.Settings`, `wireSettings` and
  `wirePatchSettings`. Round-tripped like the other fields, so a save from the
  TUI sends back the value it read and does not reset the website's value.
- Settings screen: a toggle next to "show guild posts in feed", included in
  the dirty check (`internal/ui/screens/settings.go:499`).
- Feed: `visiblePosts` (`internal/ui/screens/feed.go:410`) also skips posts
  with an audio attachment when the setting is on. Picked up from
  `SharedConfigMsg` like `FilterNSFW`, with the same reset and redraw on change.
- Main feed only, matching the setting's name. Topic, profile, search and
  bookmark lists are not filtered.
- Tests: round trip (read true, PATCH sends true untouched), toggle flips the
  PATCH value, feed hides audio posts when on and shows them when off.

### Phase 4: Jukebox tab

A new tab that lists jukebox entries (`GET /v1/posts?audio=1`), like the
website's Jukebox tab, with a typed genre filter. No playback: the TUI has no
audio output, so a track is opened in the browser the same way as from the
feed. Playback (`docs/00-youtube-audio-player-idea.md`) and a genre picker
(needs an API endpoint that lists genres) are follow-ups for the backlog.

API:

- `GetJukebox(genre, cursor string)` on the client interface, HTTP client and
  mock. Sends `audio=1`, or `genre=<genre>` when a genre is set (it implies
  `audio=1`). Same `limit=20` and cursor paging as `GetFeed`.
- The genre is sent as typed, lower-cased and trimmed. The server ignores
  case and treats spaces as hyphens, so no further normalising on the client.

Screen:

- `screenJukebox` with a `JukeboxModel`, modelled on the Topics screen's post
  list (`internal/ui/screens/topics.go`): post cards from `render.go` (they
  already show `♫`, artist and title), selection, paging on scroll, `enter`
  opens post detail, the existing open-link key opens the track.
- Genre filter: `f` opens a one-line input (same key as the Notifications
  and Topics filters). Handled before the viewport fallthrough, so it does not
  also page down. `enter` applies it and reloads
  from the first page, an empty value clears it. The active genre shows in the
  screen header, for example `jukebox · genre: ambient`.
- Empty states: "no tracks yet" for no results, and "no tracks in genre
  <genre>" when a filter is set.
- Applies the same client-side filters as Topics (NSFW, muted topics), but
  never `hideAudioInFeed` (Phase 3).
- Loads on first visit, like the other tabs. No background polling.

Tab and setting:

- `menuTabs` entry `{label: "jukebox", mnemonic: 'k', s: screenJukebox}`
  between `circ` and `journal`. Of the letters in "jukebox", `j`, `e` and `b`
  are taken; `u`, `k`, `o` and `x` are free. `k` reads best as "jukebox".
- Client-only setting "show jukebox tab", built like "show globe tab":
  `HideJukeboxTab` in `config.Config` (`omitempty`, so the default is shown),
  `showJukeboxTab` on App, `ShowJukeboxTab` in `SharedConfigMsg` and the
  settings screen's local prefs, a row next to "show globe tab".
- Leader chord `g k` opens Jukebox (derived from `menuTabs`, so it also shows
  in the help modal's leader legend).
- Hidden means: not in `visibleTabs`, and `g k` does nothing (as `g l` does
  for a hidden Globe, `internal/ui/app.go:1236`). Hiding it while it is the
  active tab moves to Feed.

Number keys (agreed 2026-12-14): disabled, not removed. With Jukebox
inserted fifth they would shift every tab after `circ`, and they already
cover only nine of the tabs. So:

- `HandleNav` (`internal/ui/layout_tabs.go:64`) stops calling
  `screenForNumber`, behind a `numberKeysEnabled = false` constant, so it can
  be switched back on. `screenForNumber` and its tests stay.
- The help modal's `1-9` row (`internal/ui/layout_tabs.go:555`) is hidden
  behind the same constant.
- Comments that describe the numeric aliases as active (`menuTabs`,
  `HandleNav`) say they are disabled.

Tests: query string for no genre and a genre; the tab is in the right place;
hidden tab is skipped by arrow cycling and `g k`; number keys no longer
switch tabs; genre input reloads from page one; `hideAudioInFeed` on does not
hide jukebox entries.

### Phase 5: docs

- `docs/00-api-backlog.md`: header to v0.9.7, add a `docs.md` resolved row
  and an "API v0.9.7" section with each change and its status, plus a row
  for `hideAudioInFeed`. Backlog rows for the follow-ups: jukebox playback
  and a genre picker (needs an API genre list).
- `docs/02-menu-bar-navigation.md`: the new tab, `g k`, and number keys
  disabled.
- `docs/17-settings.md`: add `hideAudioInFeed` back.
- Merge or cherry-pick the v0.9.7 snapshot from `chore/api-docs-v0.9.7`.

## Out of scope

- Telling the user that logging in cancelled a pending deletion: the login
  response doesn't say whether that happened.
- Account deletion itself: web-only.

## Edge cases to check

- An ordinary `403 FORBIDDEN` (permission error) must not sign the user out.
- The server can change the wording of the `FORBIDDEN` messages. If it does,
  matching fails safe: the error shows as a generic banner, the same as
  today.
- Several requests in flight when a ban hits mid-session: only one sign-out
  and one banner (`handleUnauthorized` already returns early on the login
  screen).
- `EMAIL_NOT_VERIFIED` is also a 403 and must keep its current
  resend-verification flow.
- A refresh token cleared at startup: the next launch opens the plain login
  form with the email prefilled.
- `hideAudioInFeed` on and a feed page that is all audio posts: the visible
  list can be empty or short. Check that paging still loads the next page,
  as it must already for NSFW and muted topics.
- `hideAudioInFeed` must not hide posts in the Jukebox tab.
- A genre with no tracks returns an empty page with a null cursor: show the
  empty state, do not keep paging.
- Genre typed with spaces or capitals (`Hip Hop`): sent lower-cased, the
  server maps spaces to hyphens.
- Hiding the Jukebox tab while it is the active tab.
- Help modal leader legend lists `g k` (derived from `menuTabs`).
- With number keys off, `1` to `9` now reach the active screen instead of
  being swallowed. Check that no screen reacts to a bare digit by accident.
- `staticcheck` must not flag `screenForNumber` as unused once `HandleNav`
  stops calling it (its tests in `layout_test.go`, package `ui`, should keep
  it used; confirm).
- Post detail opened from Jukebox returns to Jukebox (`postDetailReturn`).
- Older settings responses without `hideAudioInFeed` decode as `false`, which
  then gets PATCHed. Only a risk if the server ever omits the field; the live
  response includes it.
