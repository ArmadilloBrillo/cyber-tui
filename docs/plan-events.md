# Plan: events

Branch: `feature/events` off `dev`.

## Goal

Support API v0.9.5 events end to end: show them on post cards and in post
detail, attend and stop attending, handle the four `event_*` notifications,
and create, edit and remove events from the compose panel (posts and guild
threads).

References: `docs/00-latest-api-reference.md` (Events section),
`docs/62-events-website-display.md` (website behaviour).

## UI decisions (agreed)

- Create/edit/remove via a modal opened with `ctrl+e` from the compose
  panel, modelled on the song modal (`SongPromptModel`, `ctrl+j`). Compose
  shows an `event` row when one is attached, like the `song` row.
- `ctrl+e` is taken from the compose textarea's LineEnd binding (End still
  works). It stays in `hardBreakReserved`.
- Modal fields: title, date (`YYYY-MM-DD`), start (`HH:MM`), end (optional,
  `HH:MM`, same day or next day if earlier than start), offset (left/right
  through the website's fixed list, defaults to the local offset), location,
  link. Digit-masked date/time inputs. A live preview line shows the
  formatted start, duration and status, or the validation error.
- `ctrl+x` in the modal removes the event. An edit sends `"event": null`
  only when the event was removed; an edit that never opened the modal
  omits `event`.
- Feed, profile, search, bookmarks, topics, guilds cards: `◷` header icon
  plus one line under the title:
  `◷ Thu 24 Dec 19:00 UTC+1 · in 15d 4h · cIRC #music`. The event title is
  included only when it differs from the post title. Behind a CW only the
  header icon shows.
- Post detail: bordered box between body and replies: title and status in
  the top border, start at author offset and duration, `You:` line when the
  local offset differs, `⌖` location, `↗` link, and an action line
  `[a] attend · 12 going · [A] who`. Attending: `[a] attending ✓`
  highlighted. Closed: `attendance closed · 12 went`. Hidden behind a CW
  until revealed.
- Keys in post detail: `a` attend/stop, `A` toggle attendee list (inside the
  box).
- Status strings: `in 15d 4h`, `live · 1h left`, `started`, `ended`. No
  per-second countdown; values refresh on existing redraws.

## Phases

Each phase is tested and shown before the next starts.

1. Model and API
   - `model.Event` (Title, Location, Link, StartAt, EndAt zero-able,
     UTCOffsetMinutes) and `Post.Event *model.Event`.
   - Parse `event` in `wirePost` (both `Z` and offset ISO times).
   - `CreatePost`, `EditPost`, `CreateGuildPost` accept an event. Edit needs
     three states: untouched (omit), set, removed (`null`).
   - Client: `GetAttendance`, `Attend`, `Unattend`, `GetAttendees` plus mock.
   - Live check done 2026-12-09: real posts in topic `events` parse as
     expected (ISO `Z` times; `endAt`, `link`, `location` omitted when
     empty). Event title can differ from the post title.
2. Display
   - Pure helpers: status (upcoming/live/started/ended), relative duration,
     offset label (`UTC`, `UTC+1`, `UTC+5:30`), start formatting at an
     offset. Unit tests.
   - Card line in `renderPostBody`; header icon; feed body cache key must
     include the event (it currently lists every rendered field).
   - Post detail box.
3. Attend
   - Fetch attendance on post-detail open when the post has an event.
   - `a` toggles, optimistic update, revert plus notify on error (409
     closed, 403 blocked, 400 no event).
   - `A` loads attendees (first page) and lists them in the box.
   - Hidden for the author and when the API reports `open: false`.
4. Notifications
   - Parse `metadata.eventTitle`, `metadata.eventStartAt`.
   - Text as on the website: started / is attending / moved ... to <local
     start> / cancelled, fallback "an event". Icon `◷`. New filter category
     "events". Enter opens the post.
5. Create, edit, remove
   - `EventPromptModel` modal, App wiring like the song prompt, compose
     `event` row, edit-state handling, guild thread compose.
6. Notification settings
   - Add the four `event_*` toggles to the alerts group.
   - Verify live first whether `PATCH /v1/settings` with a partial
     `notifications` object resets omitted keys; today the client sends only
     bookmark/reply/poke.

## Out of scope

- `.ics` export.
- Attendee counts on feed cards (would need one `GET /attend` per card,
  30/min limit).

## Edge cases to check

- Event post behind a CW, revealed and unrevealed, in every card screen.
- Editing via the API is supporters only, within 5 minutes of publishing
  (403 otherwise). Rescheduling or removing an event is limited the same
  way; the modal must surface the 403 rather than fail silently.
- Topics on edit: the server strips and re-adds `events`; the compose topics
  field must not show or send it.
- Start time in the past on edit is accepted only if unchanged.
- Offsets with :30/:45 minutes; viewer offset equal to author offset.
- Events with no end: attendance closes at start.

## Review notes (folded in)

- Phase 1 already covers: `event: null` on removal (pre-encoded
  `json.RawMessage`), `eventTitle` / `eventStartAt` (epoch ms) on
  notifications.
- Shared helpers live in `internal/ui/screens/events.go` (status, status
  text, duration, offset label, event time formats, `EventOffsets`). Phases
  reuse them instead of re-implementing.
- Feed body cache: status text is time-dependent. Render the event line
  outside the cached body, or add a minute bucket to the cache key for
  posts with an event. Same for any other screen cache.
- `OpenForEdit` must drop `events` from the topics it loads; submit must not
  send it.
- `PanelHeight()` must count the compose `event` row, as it does for `song`.
- `event_rescheduled` text needs the viewer location; `notifSummary` takes
  only the notification today.
- Event notifications may lack `targetId`; fall back to `PostSlug` +
  `PostAuthorUsername` via `GetPostBySlug`.
- Attend 409: re-fetch attendance and show the closed state instead of
  reverting to `[a] attend`.
- Settings PATCH sends only bookmark/reply/poke. Phase 6 round-trips every
  key of the `notifications` object (known and unknown) so a TUI save can
  never reset toggles set on the website, whatever the server's merge
  semantics. No live PATCH needed to verify.
