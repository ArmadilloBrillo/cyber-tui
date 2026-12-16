# Plan: track blocks with covers in the feed and post detail

Branch: `feature/feed-track-covers`, stacked on `feature/jukebox-cards`
(which builds on the unmerged `feature/api-v0.9.7`).

## Status

All phases done (2026-12-15). Changes from the plan after the live check:

- Posts always leave exactly one blank row above the track block, also
  when there is no text (the website leaves a gap too).
- The genre is on its own line under the artist, in Jukebox cards and post
  track blocks alike (the plan had `Artist [genre]`).
- Jukebox cards no longer show content warnings and leave out posts
  without an audio attachment.
- `postImageSlot` gained only a `Cover` flag; the cover box is fixed
  (27x6), so no separate `Cols`/`Rows`.

Final description: `docs/63-jukebox.md`, "Track blocks in posts".

## Goal

Show a post's audio attachment as a track block with its cover, like the
website does, instead of the one-line `[AUDIO] Artist – Title (genre)`
entry. Reuse the Jukebox card's cover rule, placeholders and sizing.

## Website reference (Nuxt bundle, 2026-12-14)

`PostCard` renders `JukeboxCard` in `mode: "post"` after the post's text
and before its image attachments.

- Feed (`showJukeboxCover` off, the default): a bordered box, at most about
  384 px wide. Small square cover on the left (100 px, dithered; the 16:9
  thumbnail is cropped square), beside it the title (bold), artist (dim) and
  a genre chip linking to `/jukebox/genre/<slug>`. A Jukebox icon in the
  bottom right corner. No "From @author" line: the post header has it.
  Without a cover the box is the text alone.
- Post detail (both post pages pass `show-jukebox-cover`): a large square
  cover (200 px, box at most 250 px wide) with the text under it, the genre
  chip in the cover's top right corner and a favourite (heart) button top
  left, plus the genre chip under the artist again.
- The feed shows the box only when a condition `yr` holds; not traced,
  probably the attachment visibility setting.

## Current TUI

- `renderAttachments` (`internal/ui/screens/render.go`) prints one line per
  attachment; audio is `[AUDIO] Artist – Title (genre)`.
- Posts render through `renderPostBody`, used by `RenderPost` (Guilds,
  Topics, Search, guild threads) and directly by the feed
  (`FeedModel.renderPost`, with a per-post body cache). Post detail has its
  own `renderFullPost` (attachments come before the event box there; the
  feed shows an event line above the body instead); replies use
  `renderReply`. All call `renderAttachments` (`render.go:154`,
  `postdetail.go:1222`, `:1386`); chat calls it for messages (out of scope).
- Bookmarks and Profile list posts as compact rows with only the ♫ icon;
  Search reply hits and Journal, Notifications and Events show no
  attachments. These stay as they are.
- Every screen's `VisibleInlineImages` builds slots with fixed values:
  `ColIndent 2`, `MaxCols width-4`, `MaxRows inlineImageEncodeMaxRows`, and a
  visibility check of `inlineImageMaxRows` (8) rows. `postImageSlot` carries
  only `URL` and `Line`.
- The Jukebox card (`renderJukeboxCard`) already builds the cover column,
  title lines, `Artist [genre]` line, text-art note and cover modes.

## Proposed layout

Inside a post card the order is: header, badges, post title, body text,
then the track block in place of the `[AUDIO]` line, then other attachment
lines, then topics. In post detail the event box follows the block, as
attachments do today.

```
│ @hal  2h                                         3 replies │
│ Listening to this all week.                                │
│                                                            │
│ [cover, 6 rows]               Merry Christmas (I Don't     │
│                               Wanna Fight Tonight)         │
│                               Ramones [punk]               │
│                                                            │
│                                                            │
│                                                            │
│ #music                                                     │
```

- Same block in the feed, Guilds, Topics, Search and post detail: one
  renderer, `renderTrackBlock(audio, width, mode) (lines, slot)`, split out
  of `renderJukeboxCard`. The Jukebox card becomes the track block plus its
  meta line.
- No poster line (the post header has it), no reply count.
- Text only (images off, SSH, narrow terminal): `Title` (bold, up to 2
  lines) and `Artist [genre]`, replacing the `[AUDIO]` line.
- Sixel without a known cell size: the text-art note, as in the Jukebox.
- Content warning not revealed: hidden as today (no block, no fetch).

## Decisions (agreed 2026-12-14)

1. Cover shape: 16:9 everywhere (uncropped), as in the Jukebox.
2. Cover size: 6 rows everywhere; content first, then the block.
3. No border around the block; the post card has one.
4. Replies with audio in post detail: same block, indented with the reply.

## Phases

Each phase is tested and shown before the next starts.

### Phase 1: shared track block and per-slot geometry

- `renderTrackBlock(audio, innerWidth, mode, extra []string) (string, []postImageSlot)`
  split out of `renderJukeboxCard`. `extra` carries rows added to the text
  column (the Jukebox's CW label above and meta line below); posts pass
  none. The cover-column check uses the width the block is drawn in (a
  reply's card shrinks by `Depth*3`). Blank rows stay padded with spaces so
  no `TrimRight` shortens the block. Jukebox output unchanged (its tests
  stay green).
- `coverMode` becomes a free function of (images enabled, size uncertain),
  used by the Jukebox and every post screen.
- `postImageSlot` gains the cover geometry it needs (`Cols`, `Rows`,
  `Cover`; zero means today's full-width band). One helper turns a
  `postImageSlot` plus the screen's indent and width into an
  `InlineImageSlot`, and the visibility check uses the slot's own row count
  (6 for a cover, `inlineImageMaxRows` otherwise). A cover slot is Cols 27,
  Rows 6 (no encode margin: safe only because Sixel without a known cell
  size gets the text-art note), `ColIndent` 2 plus any reply indent, and
  `Cover` set. Every `VisibleInlineImages` that serves posts switches to it:
  Feed, Guilds, Topics, Search, Post Detail (post and replies), Jukebox.
- Cover slot keys are named, `post:<id>:cover` and `reply:<id>:cover`, not
  a new `:n` index: the feed caps body images at one but post detail shows
  all, so `post:<id>:1` would mean different images on the two screens.
  `selectionTouchesSlot` still matches on `:<id>:`.
- `ImageSizeUncertain` already reaches every screen through
  `broadcastConfig`; Feed, Guilds, Topics, Search and Post Detail store it
  and re-render when it changes (today they re-render only on
  `InlineImagesEnabled` changes).
- Tests: helper output for a cover slot (Cols, Rows, ColIndent, Cover) and
  a body-image slot; Jukebox unchanged.

### Phase 2: track block in posts

- `renderPostBody`, `renderFullPost` and `renderReply` render the first
  audio attachment as the track block (with a cover slot when images are
  on); `renderAttachments` skips exactly that attachment, so further audio
  attachments keep their `[AUDIO]` lines.
- Slot `Line` rule: decide the trailing-newline trim from the body-image
  slots only and trim the body first; then the cover's `Line` is
  `lineBase + lipgloss.Height(body)`, which already counts spliced image
  bands and the "▼ n more lines" row. Append the block after that and add
  the cover slot last. Today attachments are appended before the trim, so
  adding a cover slot first would stop trimming and misplace the cover.
  `renderFullPost` never trims and computes its `lineBase` inline; replies
  use `lineBase` 2. Same rule for each.
- Post detail hides content with `cwRevealed || revealCW`; reuse its
  `gated` value, not `revealCW` alone.
- Feed body cache key gains `imageSizeUncertain` (`inlineImagesEnabled` is
  already in it; attachments are covered by `editedAt`).
- Tests:
  - feed post with audio shows the block and no `[AUDIO]` line
  - cover slot row equals the block's first row: with a body image above
    it, with a truncated body, and for an audio-only post with no text
  - post detail: same row check, block before the event box
  - reply with audio: block indented, slot `ColIndent` includes the indent
  - CW-gated post: no block, no slot
  - text-only block when images are off or the width is narrow
  - two audio attachments: one block, one `[AUDIO]` line
  - Guilds/Topics/Search slots carry the cover geometry

### Phase 3: live check

Ghostty (Kitty) and Konsole (Sixel): placement beside text in a post card,
scrolling with mixed body images and covers, selection repaint, post detail
with replies, resize, theme and dithering, a 404 thumbnail.

### Phase 4: docs

`docs/63-jukebox.md` (shared block), a feed/post detail section where
attachments are described, `docs/00-project-reference.md`.

## Out of scope

- cIRC and C-Mail `/song` attachments (`messageAttachments`).
- Playback, favourites (the website's heart button).
- The Jukebox icon in the block's corner.
- Making the genre a link; `f` in the Jukebox filters by genre.

## Edge cases to check

- Post with audio and an inline body image: two slots, distinct keys, rows
  correct after the image band.
- Post body truncated in the feed (`postMaxBodyLines`, "▼ n more lines"):
  the block sits after the truncation line.
- Several audio attachments: first one as a block, the rest as `[AUDIO]`
  lines (the website shows only the first).
- `hideAudioInFeed` on: audio posts are hidden from the feed; Guilds,
  Topics, Search and post detail still show the block.
- Event post with audio: in the feed the event line is above the body and
  the block follows the body; in post detail the block comes before the
  event box.
- Audio-only post (empty content): the empty body still takes one row.
- Narrow terminal (< 60 columns): text-only block.
