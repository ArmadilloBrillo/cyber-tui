# Plan: Jukebox track cards

Branch: `feature/jukebox-cards`, stacked on `feature/api-v0.9.7` (not yet
merged into `dev`; it holds the Jukebox tab this builds on).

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

## Card layout (agreed: cover beside the text)

```
╭──────────────────────────────────────────────╮
│ ┌──────────────────┐  Merry Christmas (I Don't│
│ │                  │  Wanna Fight Tonight)    │
│ │     [cover]      │  Ramones                 │
│ │                  │                          │
│ │                  │  punk · from @hal · 3 ↩  │
│ └──────────────────┘                          │
╰──────────────────────────────────────────────╯
```

- Cover column: fixed `jukeboxCoverCols` wide (about 22: a 16:9 image at
  `inlineImageEncodeMaxRows` rows, cells being about twice as tall as wide),
  plus a 2-column gap. Fixed rather than measured, for the same reason inline
  image bands are fixed (`inlineimage.go`): the real size is only known after
  the async fetch.
- Text column: title in bold, wrapped to at most 2 lines with `…`; artist on
  one line, truncated; a blank line; a dim meta line
  `<genre> · from @<author> · <n> ↩` (reply part omitted at 0), truncated.
  `[nsfw]` is added to the meta line for NSFW posts (shown only when the
  NSFW filter is off).
- Card height: the cover band when images are on, so every card is the same
  height. Text only otherwise (3 or 4 lines).
- Not shown: post body, post title, topics, event line, badges row, date.

## Phases

Each phase is tested and shown before the next starts.

### Phase 1: data

- `model.Attachment.Cover` and `wireAttachment.Cover` (`json:"cover,omitempty"`),
  read only. `wireAttachmentFromModel` does not send it: the API accepts
  YouTube tracks only, and a cover belongs to website `latex` tracks.
- `youtube.ExtractVideoID` accepts `music.youtube.com` (14 of 50 live links).
- `youtube.ThumbnailURL(videoID)` returns the `mqdefault.jpg` URL.
- `jukeboxCover(a model.Attachment) string` in `internal/ui/screens`:
  `a.Cover`, else the YouTube thumbnail when the source has a video ID, else "".
- Tests: `ExtractVideoID` for each live link form (including `?si=` and
  `&drli=` query noise); cover choice table (cover set, YouTube, music
  YouTube, latex without cover, unknown host); `cover` decodes from JSON.

### Phase 2: card rendering

- `renderJukeboxCard(p, selected, width, imagesOn, revealCW) (string, []postImageSlot)`
  in a new `internal/ui/screens/jukeboxcard.go`. Uses the first audio
  attachment, as the website does.
- With images on and a cover URL: returns one `postImageSlot` at the cover's
  top row (card-local line, inside the border). With images off, no cover
  URL, or a width too narrow for both columns (below about 60 columns): the
  text-only card, no slot.
- Content warning not revealed: the card shows the `CW:` label and the
  existing hidden bar instead of the track, and no cover is fetched.
- Missing metadata: no title falls back to the track URL; no artist leaves
  the line out.
- Tests: card contains title, artist, genre, author and reply count, and not
  the post content or post title; CW gating hides the track and returns no
  slot; text-only fallback when images are off or the terminal is narrow;
  title wraps to 2 lines then `…`; every card with a cover has the same height.

### Phase 3: wire into the Jukebox screen

- `JukeboxModel.renderPostItem` calls `renderJukeboxCard`.
- `VisibleInlineImages`: `ColIndent` 2 (border plus one space),
  `MaxCols` = `jukeboxCoverCols`, `MaxRows` = `inlineImageEncodeMaxRows`,
  `Key` `jukebox:<postID>:cover`.
- `ensureSelectedVisible` keeps working from the rendered card heights.
- Tests: view shows the track and not the post text; `VisibleInlineImages`
  returns the cover URL with the narrow column for each fully visible card;
  a CW-gated card contributes no slot.

### Phase 4: live check on a real terminal

Before polishing anything else, check on real hardware (Kitty protocol in
Ghostty, and a sixel terminal if available):

- covers sit in the left column and never cover the text
- moving the selection (border recolour repaints the row) keeps covers drawn
- scrolling, theme switch, dithering and image colour settings
- a removed YouTube video (thumbnail 404) leaves a blank cover area and the
  card stays readable

Expect adjustments from this step (cover width, spacing).

### Phase 5: docs

- `docs/63-jukebox.md`: card layout, cover rule, fallback.
- `docs/00-project-reference.md`: `jukeboxcard.go`, `youtube.ThumbnailURL`,
  `Attachment.Cover`.
- `docs/00-api-backlog.md`: note that audio attachments carry an
  undocumented-for-posts `cover` on `latex` tracks (documented only for
  message `audioAttachment` and in the Create Entry note).

## Out of scope

- Playback.
- Covers in the feed or post detail.
- Grid layout (several cards per row).
- The genre chip as a link: it is plain text here; `f` filters by genre.

## Edge cases to check

- Terminal narrower than cover plus a readable text column: text-only cards.
- Very long title or artist: wrapped or truncated, card height unchanged.
- Track without title or artist.
- `latex` track with a webp cover (imgview decodes webp).
- YouTube video removed: thumbnail fetch fails; the existing failure cooldown
  applies and the cover area stays blank.
- Inline images off, unsupported terminal or SSH session: text-only cards,
  nothing fetched.
- CW-gated post: no cover fetched before reveal.
- Relaxed density: spacing between cards, not inside them.
- Privacy: thumbnails come from `img.youtube.com`, as on the website and as
  any inline image from another host already does.
