# Plan: copy a link from a post body

Branch: `feature/copy-body-link` off `dev`.

## Problem

`o` opens the links of the focused item (post body, music, images, the
selected chat message). There is no way to copy one of those links to the
clipboard instead; `l` only copies the post's own permalink.

## Design

1. `O` (shift+o), global, next to `o`: collects the same links as `o`
   (`getFocusedURLs`).
   - None: nothing happens, as with `o`.
   - One: copied straight away, notice "Copied link to clipboard".
   - More: the URL picker opens titled "copy url"; `enter` copies the
     highlighted link and closes the picker.
2. In the picker opened with `o` ("open url"), `y` copies the highlighted
   link and closes the picker. In the "copy url" picker `y` does the same as
   `enter`.
3. SSH sessions (`a.ephemeral`): "Copying links is disabled in SSH
   sessions", as for `l`. The picker still opens, so the user sees the
   notice on copy rather than a silent no-op.
4. Picker footer: "open url" picker shows `↑↓ select   enter open   y copy
   esc cancel`; "copy url" picker shows `↑↓ select   enter copy   esc
   cancel`.
5. `?` help, global section: `O  copy url` under `o  open url`.

## Implementation

- `App.urlPickerCopy bool`: set by `O`, cleared whenever the picker closes.
- `copyURL(u string)` helper on App: SSH gate, `termenv.Copy`, notice.
  `CopyLinkMsg` keeps its own permalink handling but shares the gate text.
- `handleOpenURL` gets a sibling for `O`, or a `copy bool` parameter.
- `handleURLPickerKey`: `y` copies; `enter` copies when `urlPickerCopy`.
- `renderURLPicker`: title and footer from `urlPickerCopy`.

## Tests

- `O` with one link: no picker, copy notice (clipboard write itself is
  not observable in tests; assert the notice and that nothing opened).
- `O` with two links: picker open in copy mode; `enter` closes it with the
  copy notice and does not route the URL.
- `o` picker: `y` closes it with the copy notice; `enter` still opens.
- SSH session: `O` with one link gives the SSH notice.
- Help lists `O`.

## Out of scope

- Copying the post's own link (already `l`).
- A separate copy key per screen.

## Review notes (folded in)

- Every picker close path (`enter`, `y`, `esc`) clears `urlPickerCopy`, so
  a cancelled `O` picker never turns the next `o` into a copy.
- In copy mode `enter` copies before the inline-image check, so an image
  link is copied, not opened in the viewer.
- `O` is a plain key: with a text input focused (cIRC/C-Mail compose) it is
  typed into the input. There `ctrl+o` then `y` in the picker copies; a
  single link still opens directly with `ctrl+o`. No `ctrl+O` twin, since
  terminals do not tell it apart from `ctrl+o`.
- SSH notice: "Copying links is disabled in SSH sessions" (the `l` text).
- Tests assert `urlPickerCopy` is false after each close and read the
  notice from `notifyText`.
