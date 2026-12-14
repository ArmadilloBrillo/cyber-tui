# Plan: API v0.9.7 alignment

Branch: `feature/api-v0.9.7` off `dev`.

## Status (2026-12-14)

All five phases done. Differences from the plan below:

- Phase 1: `APIError` got an `Account` field. Matching on the message alone
  could not tell the caller's deleted account from another user's; the field
  is set only once doRequest or refresh has decided it is the caller's.
- Phase 3/4: the "load the next page when the list is short" check runs in
  `App.step` for the active screen (feed, Jukebox) rather than in the
  screens' `SharedConfigMsg` handlers. `broadcastConfig` drops the commands
  screens return, which left the feed stuck in "loading more" after a filter
  change.
- Phase 4: `routeURL` for `cyberspace.online/jukebox` was not done (optional).
  The Jukebox viewport uses `viewport.New`; if `fix/viewport-default-keys`
  merges, switch it to `newViewport`.

## Goal

Close the gap between the client (complete up to v0.9.5, see
`docs/00-api-backlog.md`) and API v0.9.7. Changes are in
`docs/api-diff-v0.9.5-to-v0.9.7.diff` (commit `2caeffb` on
`chore/api-docs-v0.9.7`).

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

Also in scope: honouring the `hideAudioInFeed` setting (not new in v0.9.7)
and a Jukebox tab.

## Current behaviour (traced, checked by review)

- Login (`Login`, `internal/api/client.go:1372`): the 403 arrives as an
  `*APIError`. The login screen prints it raw
  (`internal/ui/screens/login.go:190`), for example
  `error: API error BANNED (403): ...`.
- Refresh (`refresh`, `internal/api/client.go:918`): an error envelope or a
  non-200 JSON response becomes `ErrUnauthorized`; a non-JSON non-200 body and
  network errors come back as other errors (`client.go:938-945`). The account
  state is lost either way.
- `doRequest` on a 401 discards the refresh error and always returns
  `ErrUnauthorized` (`client.go:898-901`). So once the idToken has expired, a
  ban mid-session also shows up as `ErrUnauthorized`.
- `handleUnauthorized` (`internal/ui/app.go:3044`) signs out: tears down RTDB
  subscriptions, clears the saved refresh token, bumps `sessionGen` so poll
  chains stop. It only sees `errMsg`, `actionErrMsg` and
  `notifPostLoadErrMsg`. Its "session expired" banner is never visible: on
  `screenLogin`, `view()` draws only `a.login.View()` (`app.go:3171`), which
  does not draw `notifyText`.
- Five call sites route to sign-out on `errors.Is(err, api.ErrUnauthorized)`
  themselves: `app.go:5775`, `5886`, `5914`, `6854`, `6869`.
- Startup (`tokenLoginCmd`, `app.go:4913`): any failure goes to the login
  screen with raw text, and the saved refresh token is not cleared.
- A 403 from a regular endpoint mid-session surfaces as an `*APIError`: as a
  generic banner via `handleErr`/`friendlyErr` for `errMsg`, or through one of
  several screen-specific failure messages.
- The background polls swallow errors: `fetchFeedPeekCmd` (`app.go:5418`) and
  `fetchUnreadCountCmd` (`app.go:6994`) return nil. A banned user idling on a
  tab is never signed out and the polls keep firing.
- RTDB: when a stream dies, `attemptReconnect` calls `RefreshSession`
  (`internal/ui/screens/reconnect.go:40`), gives up after 6 attempts and shows
  "reconnect failed" in the screen (`cmail.go:1063-1072`). It never signs out.

## Phases

Each phase is tested and shown before the next starts.

### Phase 1: account-state errors in the API layer

- `AccountBlocked(err) (reason string, ok bool)` in `internal/api`: true when
  `Status == 403` and either `Code == "BANNED"`, or `Code == "FORBIDDEN"` and
  the message starts with `Account is deleted` or
  `Account is scheduled for deletion`. Prefix match, so a punctuation change
  on the server does not break it; ordinary `FORBIDDEN` permission errors
  never match.
- `*APIError` gets an `Is` method so an account-blocked error matches
  `ErrUnauthorized`. Every existing `errors.Is(err, api.ErrUnauthorized)`
  site (handleUnauthorized, the five call sites above) then signs out
  without changes. The reason text is read with `AccountBlocked` only where
  the message is shown.
- `refresh()`: when the error envelope is account-blocked, return that
  `*APIError`. All other failures keep their current errors.
- `doRequest`: on a 401, return the refresh error when it is account-blocked,
  instead of always `ErrUnauthorized`.
- Guard against a target-account false positive: a `FORBIDDEN` "Account is
  deleted" from a non-auth endpoint could in theory refer to another account
  (a C-Mail to a deleted user). On such a match, `doRequest` calls `refresh()`
  once; only if refresh returns the same account-blocked 403 is the error
  passed on as account-blocked. Otherwise it stays a plain `*APIError`.
  `BANNED` is always the caller's own state and needs no check.
- Mock client: magic emails in `MockClient.Login` (`mock.go:88`) for the
  three cases, for manual checks. Tests override single methods by embedding
  `*MockClient`, as `app_test.go:2327` and `reconnect_test.go:61` do.
- Tests (httptest): `AccountBlocked` for each documented case and an ordinary
  `FORBIDDEN`; `errors.Is(blocked, ErrUnauthorized)` is true; `refresh` passes
  account errors through; `doRequest` on 401 plus blocked refresh returns the
  blocked error; the target-account guard keeps a non-own "Account is
  deleted" as a plain error.

### Phase 2: account-state errors in the UI

- Message text, in `friendlyErr`:
  - banned: "This account is banned or disabled."
  - deleted: "This account has been deleted."
  - scheduled for deletion: "Couldn't cancel the pending account deletion. Try again, or sign in on the website."
- The login screen shows it. `friendlyErr` lives in package `ui`, so the app
  passes the finished text in: `LoginErrMsg` gets the friendly text, and
  `EmailNotVerified`/`IDToken` stay as they are so the resend flow
  (`login.go:98-103`, `app.go:4856-4862`) keeps working.
- `handleUnauthorized`: after building the new login model, feed it a
  `LoginErrMsg` with the account text when the error is account-blocked, or
  "session expired, please log in again" otherwise. This replaces the
  invisible `notify` call, so the expired-session message becomes visible
  too.
- Startup and login: in `tokenLoginCmd` and `loginCmd` (`app.go:4885`), an
  account-blocked error from either the refresh or the follow-up
  `GetOwnProfile` shows the friendly text, and `tokenLoginCmd` clears the
  saved refresh token.
- Idle sign-out: `fetchFeedPeekCmd` and `fetchUnreadCountCmd` return
  `actionErrMsg{err}` when `errors.Is(err, api.ErrUnauthorized)` (which now
  includes account-blocked), and keep swallowing everything else.
- Late errors after sign-out: requests still in flight return after the
  first sign-out and reach `handleErr` on the login screen. Skip `notify`
  when `a.active == screenLogin`, so nothing flashes after the next login.
- RTDB reconnect: no change. Once sign-out runs, subscriptions are cancelled.
- Tests: login screen text per case (login, startup, profile fetch);
  `EMAIL_NOT_VERIFIED` still offers resend; a blocked error mid-session ends
  on the login screen with the text, the refresh token cleared and
  `sessionGen` bumped; a blocked error from the peek poll signs out; a second
  late error on the login screen sets no notification.
- Manual check with the mock magic emails. A real banned/deleted account is
  not available for a live check.

### Phase 3: honour `hideAudioInFeed`

Not new in v0.9.7, but found while checking the feed filters. The TUI dropped
the setting in `6a67f21` (2026-06-01) as web-only; the TUI has rendered audio
attachments since then.

Live check (2026-12-14, `apifetch`, `hideAudioInFeed: true`): the server does
not filter. 32 of 199 `GET /v1/posts` entries had an audio attachment, and
all 32 also appear in `GET /v1/posts?audio=1`. The client must hide them.

- API and model: `HideAudioInFeed` in `model.Settings`, `wireSettings` and
  `wirePatchSettings`. Both PATCH sites (`app.go:2042`, `2780`) send a full
  `model.Settings`, so the field round-trips.
- Guard: do not PATCH settings before `GetSettings` has succeeded. Today a
  Topics mute before settings load (or after it failed, `app.go:5466`)
  PATCHes a zero `a.settings`, resetting every field on the server, the new
  one included. One check fixes it for all fields.
- Settings screen: a toggle next to "show guild posts in feed", and the field
  added to `settingsEqual` (`internal/ui/screens/settings.go:494-505`) so
  `RemoteChanged` (`settings.go:667`) sees the change.
- Feed: `visiblePosts` (`internal/ui/screens/feed.go:410`) skips posts with
  an audio attachment when the setting is on. The fast path at `feed.go:411`
  and the reset condition at `feed.go:558` include the new flag. Expect the
  selection to reset to the top when settings arrive after login with the
  flag on, as it does for `FilterNSFW`.
- Hidden pages: `triggerLoadMore` (`feed.go:901`) only runs on a keypress at
  the bottom, and `buildContent` checks `len(m.posts)`, not the visible list
  (`feed.go:921`). A page that is all hidden posts shows a blank list. When
  the visible list is shorter than the viewport and a cursor remains, load the
  next page automatically. This also fixes the same case for NSFW and muted
  topics.
- Pending-new count: `SetPendingNew` (`feed.go:251`) and the peek's keyword
  alerts (`app.go:5993`) count posts that `visiblePosts` hides. Count only
  visible posts, so the badge and "load N new entries" match what appears.
- Main feed only, matching the setting's name.
- Tests: round trip (read true, PATCH sends true untouched); toggle flips the
  PATCH value; no PATCH before settings load; feed hides audio posts when on
  and shows them when off; an all-audio page auto-loads the next one; the
  pending-new count ignores hidden posts.
- Mock: `MockClient.GetFeed` (`mock.go:177`) gets a few audio posts.

### Phase 4: Jukebox tab

A new tab listing jukebox entries (`GET /v1/posts?audio=1`), like the
website's Jukebox tab, with a typed genre filter. No playback: a track opens
in the browser, as from the feed. Playback
(`docs/00-youtube-audio-player-idea.md`) and a genre picker (needs an API
genre list) go in the backlog.

API:

- `GetJukebox(genre, cursor string)` on the client interface, HTTP client and
  mock. Sends `audio=1`, or `genre=<url.QueryEscape(trimmed genre)>`. Same
  `limit=20` and cursor paging as `GetFeed`. No lower-casing; the server
  ignores case.

Screen:

- `screenJukebox` with a `JukeboxModel` built with `newViewport` (from the
  `fix/viewport-default-keys` fix; if Jukebox merges first, that fix covers
  this viewport too). Post cards from `render.go` (they show `♫`, artist,
  title and genre), selection, paging, `enter` opens post detail via
  `screens.ShowPostMsg` (return to Jukebox is generic through
  `postDetailReturn`), `o`/`O` open links.
- Genre filter: `f` emits a message; the app opens the existing
  `PathPromptModel` as a modal prompt, the way `attachURLPrompt` does
  (`app.go:190`, `1171`, `4603-4620`). Modals get keys before anything else,
  so typing "techno" cannot trigger `t` (theme) or other global keys.
  `enter` applies it and reloads from page one, an empty value clears it. The
  active genre shows in the header, for example `jukebox · genre: ambient`.
- Stale pages: loaded/page messages carry the genre they were fetched for and
  are dropped when it no longer matches, as Guilds does (`app.go:2638`,
  `2648`).
- Empty states: "no tracks yet", and "no tracks in genre <genre>" with a
  filter. Only when the cursor is empty; if client filters hid a whole page
  and a cursor remains, load the next page (same rule as the feed).
- Applies NSFW and muted-topic filtering, never `hideAudioInFeed`.
- Loads on first visit. No background polling.
- Wiring, every per-screen switch needs a `screenJukebox` case:
  - screen const block `app.go:37-52`
  - `updateAll` `app.go:1072`
  - `broadcastBookmarkedIDs` / `broadcastWatchedIDs` `app.go:1101`, `1114`
  - `handleErr` `app.go:3085` (otherwise a failed load stays on "loading")
  - `refreshViewports` `app.go:3297`
  - `getFocusedURLs` `app.go:3365`
  - `activeInlineImageSlots` `app.go:3584`, `activeSelectionKey` `app.go:3630`
  - `activateScreen` lazy load, `delegateScreenUpdate` (`layout.go:~700-801`)
  - `renderActiveScreen`, `screenHints`, help local section (`layout_tabs.go`)
- Optional: `routeURL` sends `cyberspace.online/jukebox` to the tab, as for
  `topics`/`guilds` (`jukebox` is in `reservedTopLevelPaths`, `app.go:3433`).

Tab and setting:

- `menuTabs` entry `{label: "jukebox", mnemonic: 'k', s: screenJukebox}`
  between `circ` and `journal`. Of the letters in "jukebox", `j`, `e` and `b`
  are taken; `k` reads best. `g k` opens it and shows in the help legend.
- Client-only setting "show jukebox tab", built like "show globe tab":
  `HideJukeboxTab` in `config.Config` (`omitempty`), `showJukeboxTab: true` in
  `NewApp` (like `app.go:688`, so SSH mode and tests default to shown), load
  in `WithSavedPreferences` (`app.go:750`), save at `app.go:2133`,
  `ShowJukeboxTab` in `SharedConfigMsg` and the settings local prefs, a row
  next to "show globe tab".
- One `tabHidden(a, s)` helper for Globe and Jukebox, used by `visibleTabs`
  (`layout.go:456`), `leaderRows` (`layout.go:646`) and the leader gate
  (`app.go:1236`), instead of repeating the condition.
- Hiding the tab happens on the Settings screen, so the active tab is never
  the hidden one. No redirect needed.
- Tab bar width: already about 119 columns plus the logo with no truncation
  (`layout_tabs.go:170`); Jukebox adds about 10. Check rendering at 80 to 120
  columns.

Number keys (agreed 2026-12-14): disabled, not removed.

- `HandleNav` (`layout_tabs.go:60`) stops calling `screenForNumber` (line
  64), behind a `numberKeysEnabled = false` constant. The help modal's `1-9`
  row (`layout_tabs.go:555`) is hidden behind the same constant.
- `screenForNumber` stays. CI runs staticcheck with tests included
  (`ci.yml:30`), so its test use keeps it from being flagged.
- Tests to rewrite: `TestScreenForNumber_1Through9_MatchMenuTabsOrder`
  (`layout_test.go:452`, index 5 becomes Jukebox),
  `TestHandleKeys_Leader_NumericAliasAndLeaderAgree` (`app_test.go:507`) and
  the two cycle tests using number keys (`app_test.go:123`, `137`).
- No screen reacts to a bare digit (checked), so digits reaching screens is
  harmless.
- Stale comments to fix while there: `layout.go:598` ("11 entries"), test
  names saying "Eleven" (`layout_test.go:470`, `488`), the `menuTabs` and
  `HandleNav` comments.

Tests: query string with and without a genre, and with `&` in the genre; tab
position; hidden tab skipped by arrow cycling and `g k`; number keys no
longer switch tabs; genre prompt reloads from page one; a stale page for an
old genre is dropped; `hideAudioInFeed` on does not hide jukebox entries.

### Phase 5: docs

- Cherry-pick `2caeffb` (the v0.9.7 snapshot) from `chore/api-docs-v0.9.7`.
  Do not merge the branch: it is based on `main` and carries unrelated
  merges relative to `dev`.
- `docs/00-api-backlog.md`: header to v0.9.7, a `docs.md` resolved row, an
  "API v0.9.7" section, a `hideAudioInFeed` row, and backlog rows for
  jukebox playback and a genre picker.
- `docs/17-settings.md`: `hideAudioInFeed` and "show jukebox tab".
- New `docs/63-jukebox.md` (CONTRIBUTING.md:58-59 asks for a feature doc for
  a new screen).
- `docs/00-project-reference.md`: screen enum (319), numeric table and
  "12 screens" text (833-854), leader table (862-868), config table (793,
  `hideJukeboxTab`), "no numeric alias" lines (595, 610).
- `docs/02-menu-bar-navigation.md`: lines 14, 77, 80, 98 (new tab, `g k`,
  number keys disabled).
- `README.md`: features list (83), config table (175).
- `docs/55-globe.md:8` ("12th tab").

## Out of scope

- Telling the user that logging in cancelled a pending deletion: the login
  response doesn't say whether that happened.
- Account deletion itself: web-only.
- Jukebox playback and a genre picker (backlog).

## Edge cases to check

- An ordinary `403 FORBIDDEN` (permission error) must not sign the user out.
- A `FORBIDDEN` "Account is deleted" about another account must not sign the
  caller out (refresh check in Phase 1).
- Changed server wording for the `FORBIDDEN` messages fails safe: a generic
  error, as today.
- Several requests in flight when a ban hits: one sign-out, no notification
  left over on the login screen.
- `EMAIL_NOT_VERIFIED` keeps its resend flow.
- Startup with a banned account: friendly text, saved refresh token cleared,
  next launch opens the login form with the email prefilled.
- `hideAudioInFeed` on and a page of only audio posts: the next page loads by
  itself.
- `hideAudioInFeed` never hides posts in the Jukebox tab.
- A genre with no tracks: empty state, no endless paging.
- Genre with spaces, capitals or `&`: trimmed and URL-escaped; the server
  handles case and spaces.
- A page for an old genre arriving after the filter changed: dropped.
- Help modal leader legend lists `g k` and hides `1-9`.
- Post detail opened from Jukebox returns to Jukebox.
- Theme switch recolours the Jukebox list (`refreshViewports`).
- Tab bar at narrow widths with Jukebox and Globe shown.
