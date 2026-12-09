# Plan: help modal fits the terminal

Branch: `fix/help-modal-resize` off `dev`.

## Problem

The `?` modal renders at a fixed size (97 x 44-46 on the feed). The overlay
only centers it (`overlayCenter`, `layout.go`), so on an 80x24 terminal the
right border and about 20 rows are cut off, including the footer. Any key
closes it, so scrolling is impossible. Reported by a user.

## Design

1. Width: cap the modal at the terminal width. Keys keep their 14-column
   column; a description that does not fit wraps under itself (hanging
   indent).
2. Height: cap the modal at the terminal height. The title stays on top,
   the footer at the bottom, the rows in between scroll:
   `up/down`, `j/k`, `pgup/pgdown`, `space`, `g/G`, `home/end`.
   Footer: `esc close · ↑↓ scroll · 12-30/44` when scrolling, `esc close`
   when everything fits.
3. Resize: the modal is built from the current `a.width`/`a.height` on
   every render; the scroll offset is clamped to the content, so a
   shrink or grow never leaves it past the end.
4. Closing: `esc`, `?` and `q` close it (`q` kept so existing habits do not
   quit the app). `ctrl+c`/`ctrl+q` also close it, as they do today. Every
   other key is ignored.
5. Size zero (tests, before the first WindowSizeMsg): no cap, render as
   today.

## Implementation

- `App.helpScroll int`, reset to 0 when the modal opens.
- `layout_tabs.go`: split `renderHelpModal` into a content builder
  (title, scrollable lines, footer) used by both the renderer and the key
  handler, so the handler can clamp the offset to the real content height.
- `app.go` `handleHelpModalKey`: close keys and scroll keys as above.

## Tests

- At 60x20: modal no wider or taller than the terminal, footer visible,
  long rows wrapped with keys aligned.
- Scroll keys move the window and stop at both ends; `G` reaches the end.
- `esc`, `?`, `q` close; `j`, `x`, `enter` do not.
- Existing help-content tests keep passing (no size set = no cap).

## Out of scope

- Two-column layout on wide terminals.

## Review notes (folded in)

- Caps subtract the frame: 4 columns (border and padding) and 7 rows
  (border, title, blank lines, footer, version line).
- The key handler rebuilds the rows (`helpMaxScroll`) to clamp the offset;
  the footer count comes from the same rows the modal renders.
- At least one scrolling row is always shown on tiny terminals.
- `width`/`height` 0 (tests, before the first resize) means no cap.
