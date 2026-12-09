# Plan: /art in C-Mail

Branch: `fix/cmail-art` off `dev`.

## Goal

API v0.9.5 allows `/art` in C-Mail (before: cIRC only). Let the TUI send it
and draw received art without mangling it.

Reference: `docs/api-diff-v0.9.4-to-v0.9.5.diff` (Commands section).

## Current state

- Sending: `/art` is in `circOnlySlashCommands`
  (`internal/ui/screens/chatrooms.go`); C-Mail checks only the shared set
  (`cmail.go`), so `/art` gives "unknown command" and is never sent.
- Compose: already fine. `updateChatInput` (`shared.go`) is shared and allows
  26 lines for an `/art` body in both screens.
- Decoding: already fine. `wireCMailMessageToModel` runs `decodeArtBody`, so
  `msg.Style` holds `art` and `msg.Body` the decoded picture.
- Rendering: `renderChatMessagesStyled` (`render.go`, the single C-Mail
  renderer; the selection/cache path calls it per message) has no art case.
  Art goes through markdown, wrapping and the 3/4-width bubble cap, which
  breaks the picture.

## Steps

1. Sending: move `/art` from `circOnlySlashCommands` to `baseSlashCommands`.
   `TestCMail_Send_CircOnlyCommandsRejected` (`cmail_test.go`) asserts
   `/art` is rejected; drop `/art` from it and add a test that it is sent.
2. Rendering: an `art` case in `renderChatMessagesStyled`:
   - body verbatim: no markdown, no hard-break or style processing;
   - kept in the normal bubble (header, left/right alignment);
   - bubble width = widest art line, allowed past the 3/4 cap up to the
     viewport width minus the border;
   - lines wider than that are cut, never wrapped;
   - the art cap (`viewportWidth-4`) replaces the `min(naturalW,
     maxContentW)` cap for art only;
   - own art at full width gets `leftPad` 0 (left-aligned): there is no room
     to right-align it;
   - update the "no spoiler or art handling" doc comment.
   Tests: verbatim lines (markdown characters, leading spaces kept), no
   wrapping, own and other alignment, narrow viewport cuts.
3. Mock: `mockHelpReply` (shared by cIRC and C-Mail) says
   `/8ball [question]` and lists `/art`.

## Review notes

- Decoding is in place on both C-Mail paths: REST history
  (`wireCMailMessageToModel`) and the RTDB live stream
  (`wireRTDBMessageToModel`) both run `decodeArtBody`.
- No local echo: a sent C-Mail message appears via the live stream, already
  decoded, so the sender never sees raw `/art ...` text.
- C-Mail messages cannot be deleted; no tombstone case.

## Open

- Live check: one real `/art` C-Mail message to confirm the body arrives
  base64-encoded with `style: art`, as in cIRC.
