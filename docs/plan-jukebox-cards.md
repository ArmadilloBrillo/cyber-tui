# Plan: Jukebox track cards

Branch: `feature/jukebox-cards`, stacked on `feature/api-v0.9.7` (not yet
merged into `dev`; it holds the Jukebox tab this builds on).

## Status

All phases done (2026-12-14). Changes from the plan after the live check
in Ghostty (Kitty) and Konsole (Sixel):

- Cards are 6 rows inside, not 8, and the cover column is 27 wide with no
  sixel margin. Covers are drawn only where their size is exact; Sixel
  without a reported cell size gets a text-art note instead.
- Covers scale up to fill their box: YouTube's 320x180 thumbnail filled
  only about 15x3 cells in Ghostty on a HiDPI screen.
- The slot flag is `InlineImageSlot.Cover` (scale up and note placeholder),
  not a separate `NoteOnFail`.
- The Jukebox no longer receives bookmark, watch or time settings; the card
  does not show them.

Final description: `docs/63-jukebox.md`.

## Goal

Render Jukebox entries like the website's Jukebox cards: only the track, not
the post. A cover image sits on the left with the track details beside it.
`enter` still opens the full post in post detail, where you can reply. No
reply key in the Jukebox itself (agreed 2026-12-14).

## Website reference (Nuxt bundle, 2026-12-14)

- `JukeboxCard` (chunk `CW9zLJjf.js`), list mode: cover (`JukeboxCover`,
  drawn through the site's dither shader), title in bold, artist, and
  `From @<author> (<repliesCount>) →` linking to the post. The genre chip
  links to `/jukebox/genre/<slug>` and shows only in single-post mode.
- `coverFor(attachment)`: `attachment.cover` if set, else for a YouTube
  source `https://img.youtube.com/vi/<videoId>/mqdefault.jpg`, else nothing.
- A `latex` source is `https://latex.gg/share/<id>.mp3`.

Live data (`GET /v1/posts?audio=1&limit=50`, 2026-12-14): 49 YouTube tracks,
1 `latex` track with a `cover` on `bunker.cyberspace.online` (webp). Link
forms: 20 `www.youtube.com/watch`, 1 `youtube.com/watch`, 14
`music.youtube.com/watch`, 14 `youtu.be`. Both `mqdefault.jpg` and
`hqdefault.jpg` returned 200 for a live video ID; `mqdefault` is 320x180, 16:9.

## Pipeline check (review, 2026-12-14)

An image in a left column with text on the same rows already works: badge
icons share rows with text in Profile and C-Mail (`docs/48-badge-icons.md`,
`badgeSlot` in `internal/ui/screens/inlineimage.go`). `injectInlineImages`
(`internal/ui/layout.go`) only positions the cursor and writes the image; no
erase or blank-fill. Kitty and iTerm2 size the image in cells, bounded by
`fitBox`, so they cannot spill. The selection repaint redraws the image
through `selectionTouchesSlot`, as in the feed.

Sixel is the exception: it draws `cols x cellPxW` real pixels
(`imgview/scale.go`), and when the terminal does not report its cell size
`EffectiveCellPx` assumes 10 px. On a terminal with narrower cells a cover
can run a few columns past its box. Rows already carry a 2-row margin for
this (`inlineImageEncodeMaxRows`); the cover column gets the same.

## Card layout (agreed: cover beside the text)

```
╭──────────────────────────────────────────────╮
│                                              │
│ [cover, up to 6 rows]     Merry Christmas (I │
│                           Don't Wanna Fight… │
│                           Ramones            │
│                                              │
│                           punk · from @hal · 3 ↩
│                                              │
│                                              │
╰──────────────────────────────────────────────╯
```

- Inner height: `inlineImageMaxRows` (8) rows whenever images are on and the
  width allows, for every card, with or without a cover. A uniform list, and
  the existing `VisibleInlineImages` check (`abs + inlineImageMaxRows <=
  bottom`) stays correct unchanged.
- Cover slot: card-local `Line` 1 (first row inside the top border),
  `ColIndent` 2, `MaxRows` `inlineImageEncodeMaxRows` (6), `MaxCols`
  `jukeboxCoverCols - 2` (the column margin for sixel).
- `jukeboxCoverCols` about 24 plus a 2-column gap before the text: a 16:9
  image at 6 rows is about 21 columns with 2:1 cells.
- No inner frame around the cover: it would sit under the image and rarely
  match the fitted size.
- Placeholder covers (agreed 2026-12-14), both built in, 16:9, a black music
  note on white:
  - plain note: no cover URL, or the fetch failed with a network error or
    timeout (unknown cause). A failed fetch is retried after the existing
    60 s cooldown; a later success replaces the note.
  - struck note (red diagonal line, corner to corner): the server answered
    404, so the image is gone. Not retried.
  - They go through dithering and the image colour settings like any cover;
    whether the red survives is checked in Phase 3.
- Text column: title in bold, wrapped to at most 2 lines with `…`; artist on
  one line, truncated; a blank line; a dim meta line
  `<genre> · from @<author> · <n> ↩` (reply part omitted at 0), truncated.
  `[nsfw]` is added for NSFW posts (shown only with the NSFW filter off).
  Card height must not depend on `selected`: `ensureSelectedVisible`
  measures the card unselected.
- Text-only card (3 or 4 lines, no cover column): images off, unsupported
  terminal, SSH session, or a width below about 60 columns.
- Not shown: post body, post title, topics, event line, badges row, date.

## Phases

Each phase is tested and shown before the next starts.

### Phase 1: data

- `model.Attachment.Cover`; `wireAttachment.Cover` (`json:"cover,omitempty"`)
  mapped in `wireAttachmentsToModel`. Not sent by `wireAttachmentFromModel`
  (sends only): the API accepts YouTube tracks only.
- `jukeboxCover(a model.Attachment) string` in `internal/ui/screens`:
  `a.Cover`, else `https://img.youtube.com/vi/<id>/mqdefault.jpg` when the
  source has a YouTube video ID, else the plain note `builtin:music-note`.
  - `music.youtube.com` is handled here (host rewritten to `www.youtube.com`
    before `youtube.ExtractVideoID`), not by widening `ExtractVideoID`: that
    function also gates `/song` and the oEmbed lookup, which this change
    should not touch.
  - The ID must match `[A-Za-z0-9_-]{11}`; `ExtractVideoID` accepts any
    `youtu.be/<path>`.
- Built-in images in `imgview`: `builtin:music-note` and
  `builtin:music-note-gone`, SVG constants rasterised with `oksvg` (already
  used for badge icons) onto a white 16:9 canvas. `Fetch` dispatches on the
  `builtin:` prefix as it does on `badge:`; no network.
- Tests: cover choice table (cover set, `www.youtube.com`, `youtu.be` with
  `?si=`, `music.youtube.com` with `&si=&drli=`, latex without cover, unknown
  host, bad ID; the last three give `builtin:music-note`); `cover` decodes
  from JSON; both built-in URLs decode to a 16:9 image without a network
  call.

### Phase 2: card rendering and screen wiring

- `renderJukeboxCard(p, selected, width, imagesOn, revealCW) (string, []postImageSlot)`
  in `jukebox.go`. Uses the first audio attachment, as the website does; a
  post without one renders a one-line card with the post title or a short
  content preview, and no slot.
- Content warning not revealed: the `CW:` label and the existing hidden bar
  instead of the track; no slot, so no cover is fetched.
- Failed cover fetches:
  - `imgview` returns a typed HTTP status error (`errors.As`) instead of
    the plain text error from `openImageResponse`.
  - In the app's inline image failure handling, a Jukebox cover slot shows
    the struck note on a 404 (recorded so it is not refetched) and the
    plain note on any other error (the 60 s cooldown retry stays).
  - Other screens' inline images keep their current behaviour.
- `JukeboxModel.renderPostItem` calls it. `VisibleInlineImages` uses the slot
  values above; the cache key keeps its current form `jukebox:<id>:<n>`.
- Tests:
  - view shows title, artist, genre, author and reply count, and not the
    post content (`audioPost` has `Content: "track a1"`) or post title
  - `VisibleInlineImages` returns the cover URL with `ColIndent` 2,
    `MaxCols` `jukeboxCoverCols - 2`, `MaxRows` 6 for fully visible cards
  - CW-gated card: no slot
  - text-only fallback when images are off or the width is narrow
  - title wraps to 2 lines then `…`
  - card height equal selected and unselected, and equal with and without
    a cover
  - `imgview` returns the status error for a 404 from an `httptest` server
  - app: a 404 on a cover shows the struck note and is not refetched; a
    network error shows the plain note and is refetched after the cooldown

### Phase 3: live check on a real terminal

Before polishing anything else, check on real hardware (Kitty protocol in
Ghostty, and a sixel terminal if available):

- covers sit in the left column and never cover the text
- sixel with an unknown cell size (the 10 px fallback): the margin holds
- moving the selection keeps covers drawn
- scrolling, resize with covers visible, theme switch, dithering and image
  colour settings
- a removed YouTube video (thumbnail 404) shows the struck note; a track
  with no cover shows the plain note
- both notes under dithering and each image colour setting: is the red
  strike still visible

Expect adjustments from this step (cover width, gap, spacing).

### Phase 4: docs

- `docs/63-jukebox.md`: card layout, cover rule, fallback.
- `docs/00-project-reference.md`: `renderJukeboxCard`, `jukeboxCover`,
  `Attachment.Cover`.
- `docs/00-api-backlog.md`: entry `audio` attachments can carry `cover` on
  `latex` tracks (the docs mention it in the Create Entry note and for
  message `audioAttachment`).

## Out of scope

- Playback.
- Covers in the feed or post detail.
- `cover` on cIRC/C-Mail message `audioAttachment`.
- Grid layout (several cards per row).
- The genre chip as a link: it is plain text here; `f` filters by genre.
- Accepting `music.youtube.com` links in `/song`.

## Edge cases to check

- Terminal narrower than cover plus a readable text column: text-only cards.
- Very long title or artist: wrapped or truncated, card height unchanged.
- Track without title or artist; post without an audio attachment.
- `latex` track with a webp cover (imgview decodes webp).
- YouTube video removed: thumbnail 404, struck note, no refetch.
- Network down: plain note, real cover appears after a later retry.
- Inline images off, unsupported terminal or SSH session: text-only cards,
  nothing fetched.
- CW-gated post: no cover fetched before reveal.
- Relaxed density: spacing between cards only (`buildContent`).
- Privacy: thumbnails come from `img.youtube.com`, as on the website and as
  any inline image from another host already does.
