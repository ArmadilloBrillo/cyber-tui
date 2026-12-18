# Plan: C-Mail message delete (API v0.9.8)

## Context

API v0.9.8 adds two C-Mail changes:

1. `DELETE /v1/cmail/:conversationId/messages/:messageId` deletes a message the caller sent. It is the same soft delete as cIRC: `content` becomes `[DELETED]`, `deleted: true` is set, attachments/style/command results are stripped, sender and timestamp stay. If it was the latest message, `lastMessage` in the conversation list becomes `[DELETED]` for both participants. Errors: 409 already deleted, 403 not your message, 404 unknown id. Rate limit 5/min, 30/day.
2. `GET /v1/cmail/:conversationId` messages now carry `deleted: true` on a deleted message.

cIRC already has the full flow (`DeleteRoomMessage`, `d` + y/n confirm in browsing mode, `ApplyMessageDeleted`, RTDB patch handling, `renderDeletedTombstone`). C-Mail reuses that pattern.

## Unknowns to verify live

- How a C-Mail delete reaches the RTDB `dm_messages/<convId>` stream. The docs only describe the cIRC patch (`{"content":"[DELETED]","deleted":true}`). Assumption, based on "same soft delete as cIRC": a `patch` on `/<msgId>`. `SubscribeDMs` currently ignores every event other than `put`, so a delete from the other participant or another session would be invisible until reload.
- Whether the `user_conversations` stream updates `lastMessage` to `[DELETED]` on its own (expected per the docs; no client work if so).

Step 1 includes a live check of both before the UI work.

## Steps

### Step 1: API client

- `wireCMailMessage` and `wireRTDBMessage`: add `Deleted bool json:"deleted"`.
- `wireCMailMessageToModel` and `wireRTDBMessageToModel`: map `Deleted`.
- `SubscribeDMs`: accept `patch` events. A patch with `deleted: true` emits `model.Message{ID, Deleted: true}` only, mirroring `SubscribeRoom`; other patches are skipped. The existing `d.Path == "/"` skip must stay in front of the patch branch, so a root-level patch never emits a message with an empty ID.
- New `DeleteMessage(conversationID, messageID string) error` on the `Client` interface, `HTTPClient` (DELETE with path-escaped ids) and `MockClient` (mark the stored message deleted, 409 on repeat, 403 when not the caller's).
- `model.Message.Deleted` comment: drop "CIRC only".
- Live check with apifetch: delete one of our own test DMs, observe the REST response, the RTDB event shape, and the conversation list `lastMessage`.

Tests: wire mapping of `deleted` (REST and RTDB), `SubscribeDMs` patch handling (delete patch emits ID+Deleted, non-delete patch skipped, put unchanged), mock delete semantics, HTTP method/path.

### Step 2: Render deleted messages in C-Mail

- `renderChatMessagesStyled`: a `Deleted` message renders as a muted `[DELETED]` bubble keeping the `@username` + timestamp header and the left/right alignment of the sender. No attachments or style. The cIRC `renderDeletedTombstone` is single-line IRC layout, so it is not reused as-is. The `Deleted` branch goes right after the `IsSystem` branch and before the `IsAction` branch, as in `renderCircMessagesStyled`; otherwise a deleted `/me` message still renders as an action line.
- `chatInlineImageURL` (`internal/ui/screens/shared.go`): return "" when `msg.Deleted`. This is the one function both C-Mail and cIRC go through for the inline image band. It also fixes an existing cIRC bug: `ChatroomsModel.ApplyMessageDeleted` does not clear `ImageUrl`/`GifUrl`, so a tombstoned cIRC message received live still gets an image band under it. (cIRC side-fix approved.)
- The cmail body cache already keys on `deleted`; no change needed.
- Conversation-list keyword alerts (`userConvsReceivedMsg`, `markdown.MatchKeywords(c.LastMessage, ...)`): skip when `c.LastMessage == "[DELETED]"`, so a keyword like "deleted" does not alert on every delete. Whether the delete also bumps `lastMessageAt` is unknown; the Step 1 live check covers it.

Tests: tombstone render for own and other's message, a deleted action message renders as a tombstone, no inline image slot for a deleted message that still has an image URL (C-Mail and cIRC), no conversation-list keyword alert for `[DELETED]`.

### Step 3: Delete from browsing mode

- `CMailModel`: add `confirmingDeleteMsg`; in `updateCMailBrowsingKey`, `d` on an own, non-deleted message (system messages are never selectable) opens the same y/n confirm box as cIRC (`Delete this message?`), and the viewport height accounts for the box.
- `y` emits new `DeleteCMailMessageMsg{ConversationID, MessageID}`; `n`/`esc` close.
- `app.go`: `deleteCMailMessageCmd` calls `client.DeleteMessage`; success returns `cmailMessageDeletedMsg` which calls new `CMailModel.ApplyMessageDeleted(convID, msgID)`. It sets `Deleted`, sets `Body` to `[DELETED]`, and clears `ImageUrl`, `GifUrl`, `AudioAttachment`, `Style` and `IsAction`, as the server does. It is a no-op if that conversation is no longer active or the message is not loaded. Errors go through the existing `actionErrMsg` path.
- `dmReceivedMsg`: check `msg.msg.Deleted` first. When set, call `ApplyMessageDeleted` and go straight to re-arming `waitForDM`, without `AppendMessage` and without the keyword check. Otherwise a bare `{ID, Deleted}` would be appended as a new, blank message.
- Update the browsing-mode help/hint text and the doc comment that says C-Mail has no delete endpoint.

Tests: `d` ignored on other's / already-deleted / system message; confirm y emits the msg, n/esc cancel; `ApplyMessageDeleted` from both the optimistic path and the RTDB path; stale conversation id is a no-op.

### Step 4: Live validation

Run against the real API: delete own message, see the tombstone locally, see it arrive in a second session, confirm the conversation list preview, confirm a repeat delete shows the 409 error.

## Out of scope

- Flagging C-Mail messages (no endpoint).
- Client-side rate-limit tracking for the 5/min, 30/day limit; the server's 429 goes through the existing error path.
