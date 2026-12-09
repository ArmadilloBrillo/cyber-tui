# Events: how the website displays them

Reference notes for a future events feature. Source: the cyberspace.online
Nuxt bundle read on 2026-12-09 (components `PostEventBox`, helpers in the same
chunk as the event (de)serialisers; chunk hashes change per deploy, so search
by identifier, not filename). API side: `docs/00-latest-api-reference.md`
(v0.9.5), section "Events".

## Where it appears

- `PostCard` (feed and post detail) and `PublicPostCard` (logged out).
- Shown only when the post has an `event` and is not being edited.
- With a content warning, the box stays hidden until the CW is revealed.
- `NotificationItem` uses the event helpers for its text; whether it also
  renders the box was not confirmed.
- No `/events` route or page was found. The topic editor filters out the
  `events` topic so users cannot add or remove it by hand.

## The box

A bordered box below the post body, top to bottom:

1. Header row: calendar icon and bold title on the left. On the right a
   status:
   - upcoming: countdown to start, `HH:MM:SS` or `Nd HH:MM:SS`
   - live (between start and end): `Live` then a countdown to the end
   - started (no end time, start has passed): `Started`
   - ended: `Ended`
2. Date, collapsed by default; clicking the title toggles it.
   - Start at the author's offset, e.g. `Thu, 24 Dec 2026, 19:00 UTC+1`
     (en-GB format, 24h). Offset label is `UTC`, `UTC+1`, `UTC+5:30`.
   - Duration when there is an end time: `3h`, `1d 2h 30m`.
   - `You: <start in local time>` only when the viewer's offset differs
     from the author's.
3. Location (pin icon). Link (link icon), shown without `https://` and
   trailing `/`, opens in a new tab. For logged-in viewers an attendee count
   on the right (`99+` above 99); clicking it lists up to 200 attendees as
   `@username`, earliest first.
4. Actions, logged-in only:
   - `Attend` / `Attending` toggle (filled when attending). Hidden for the
     author, for users the author blocked, and once attendance has closed;
     after close an attendee sees plain `Attending` text.
   - When attending: "Add to calendar (.ics)". With no end time, the file
     uses start + 1 hour.
   - On failure: `Could not update attendance.`

Attendance is open while now < `endAt`, or < `startAt` when there is no end.

## Notification text

| Type | Text |
| --- | --- |
| `event_starting` | started <title> |
| `event_attending` | is attending <title> |
| `event_rescheduled` | moved <title> to <new start, local time> |
| `event_cancelled` | cancelled <title> |

Title falls back to "an event". The new start comes from
`metadata.eventStartAt` (epoch ms).

## API coverage (v0.9.5)

Covered: `event` on create/edit entry and create guild thread, `event` in
entry responses, attend status / attend / stop attending / list attendees,
the four notification types and their settings toggles.

Differences from the website:

- The website reads and writes attendance directly in Firebase
  (`posts/{id}/attendees`). We use the REST endpoints.
- Entries do not carry `attendeesCount` or the viewer's attendance. Those
  come from `GET /v1/posts/:id/attend` (30/min), one post per call, so a
  count on every feed card is not feasible. Fetch on post open instead.
- The website countdown ticks every second. A per-second re-render costs
  battery in the TUI; a coarser tick, or ticking only on the detail view,
  is likely enough.

## Unknown

- Whether replies can carry an event, or only entries and guild threads.
- Whether `.ics` export is worth porting (the web builds it client-side).
