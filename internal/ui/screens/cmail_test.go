package screens

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
)

func TestCMailTotalUnread(t *testing.T) {
	m := NewCMailModel("me", "", nil)

	if got := m.TotalUnread(); got != 0 {
		t.Fatalf("TotalUnread() on empty model = %d, want 0", got)
	}

	m = m.SetConversations([]model.Conversation{
		{ID: "1", UnreadCount: 3},
		{ID: "2", UnreadCount: 0},
		{ID: "3", UnreadCount: 2},
	})

	if got := m.TotalUnread(); got != 5 {
		t.Fatalf("TotalUnread() = %d, want 5", got)
	}
}

// TestOtherParticipant_EmptyUsernameFallsBackToUnknown guards against a stale
// RTDB conversation entry with a blank otherUsername rendering as "@" instead
// of the "unknown" fallback.
func TestOtherParticipant_EmptyUsernameFallsBackToUnknown(t *testing.T) {
	m := NewCMailModel("me", "", nil)
	conv := model.Conversation{ID: "c1", Participants: []model.User{{Username: ""}}}

	if got := m.OtherParticipant(conv); got != "unknown" {
		t.Fatalf("OtherParticipant() with blank username = %q, want %q", got, "unknown")
	}
}

// TestRenderConvCards_EpochZeroLastMessageAtHidesDate guards against a stale
// conversation with a missing lastMessageAt (converted to epoch 1970-01-01,
// not Go's zero time.Time) rendering a bogus "01-Jan-1970" date.
func TestRenderConvCards_EpochZeroLastMessageAtHidesDate(t *testing.T) {
	m := NewCMailModel("me", "", nil)
	m.width = 80
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: ""}}, LastMessageAt: time.UnixMilli(0)},
	})

	out := m.renderConvCards()
	if strings.Contains(out, "1970") {
		t.Fatalf("renderConvCards() rendered epoch-0 date, want it hidden:\n%s", out)
	}
	if !strings.Contains(out, "@unknown") {
		t.Fatalf("renderConvCards() = %q, want it to contain %q", out, "@unknown")
	}
}

// TestCMailDetailView_HeaderHasDividerBeforeMessages guards against the
// divider row (mirrors the same fix in chatrooms.go — the header shouldn't
// float with no visual bottom edge, unlike the bordered input box below it)
// being dropped in a future edit.
func TestCMailDetailView_HeaderHasDividerBeforeMessages(t *testing.T) {
	conv := model.Conversation{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}}
	m := NewCMailModel("neo", "", api.NewMockClient())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.activeConvID = "c1"
	m.activeConv = &conv
	m.mode = cmailModeDetail
	m = m.SetConversationMessages("c1", []model.Message{{From: model.User{Username: "trinity"}, Body: "hi"}})

	lines := strings.Split(m.View(), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected at least a header, divider, and message line, got %d lines: %q", len(lines), lines)
	}
	if !strings.Contains(lines[0], "trinity") {
		t.Fatalf("expected line 0 to be the conversation header, got: %q", lines[0])
	}
	if !strings.Contains(lines[1], "─") {
		t.Errorf("expected line 1 to be the divider rule, got: %q", lines[1])
	}
	if strings.Contains(lines[0], "─") {
		t.Errorf("did not expect the divider character on the header line itself, got: %q", lines[0])
	}
}

// TestVisibleMessageIDs_CMailModel mirrors
// TestVisibleMessageIDs_ChatroomsModel — only messages whose offset/height
// span overlaps [YOffset, YOffset+Height) should come back.
func TestVisibleMessageIDs_CMailModel(t *testing.T) {
	conv := model.Conversation{
		ID: "c1",
		Messages: []model.Message{
			{ID: "offscreen1"}, {ID: "visible1"}, {ID: "offscreen2"},
		},
	}
	m := NewCMailModel("neo", "", api.NewMockClient())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	m.activeConvID = "c1"
	m.activeConv = &conv
	m.mode = cmailModeDetail
	m.msgOffsets = []int{0, 5, 10}
	m.msgHeights = []int{1, 1, 1}
	m.viewport.YOffset = 5
	m.viewport.Height = 1

	ids := m.visibleMessageIDs()

	if len(ids) != 1 || ids[0] != "visible1" {
		t.Errorf("visibleMessageIDs() = %v, want [visible1]", ids)
	}
}

// TestRefreshRelativeTimestamps_CMail_OnlyTouchesVisibleCacheEntries mirrors
// TestRefreshRelativeTimestamps_OnlyTouchesVisibleCacheEntries in
// chatrooms_test.go — see RefreshRelativeTimestamps' doc comment for why
// this must stay bounded to the visible range.
func TestRefreshRelativeTimestamps_CMail_OnlyTouchesVisibleCacheEntries(t *testing.T) {
	conv := model.Conversation{
		ID: "c1",
		Messages: []model.Message{
			{ID: "offscreen1", Body: "hello", From: model.User{Username: "neo"}, CreatedAt: time.Now()},
			{ID: "visible1", Body: "world", From: model.User{Username: "neo"}, CreatedAt: time.Now()},
		},
	}
	m := NewCMailModel("neo", "", api.NewMockClient())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	m.activeConvID = "c1"
	m.activeConv = &conv
	m.mode = cmailModeDetail
	m.timeDisplayFormat = "relative"
	m.msgOffsets = []int{0, 5}
	m.msgHeights = []int{1, 1}
	m.viewport.YOffset = 5
	m.viewport.Height = 1

	seed := func(msg model.Message, rendered string) cmailBodyCacheEntry {
		return cmailBodyCacheEntry{
			rendered: rendered, width: m.viewport.Width, currentUser: m.currentUser,
			timeDisplayFormat: "relative", body: msg.Body, themeName: theme.CurrentName(),
		}
	}
	m.chatBodyCache = map[string]cmailBodyCacheEntry{
		"offscreen1": seed(conv.Messages[0], "STALE_OFFSCREEN"),
		"visible1":   seed(conv.Messages[1], "STALE_VISIBLE"),
	}

	m = m.RefreshRelativeTimestamps()

	if e, ok := m.chatBodyCache["offscreen1"]; !ok || e.rendered != "STALE_OFFSCREEN" {
		t.Errorf("expected the off-screen cache entry untouched (still a hit), got %+v, ok=%v", e, ok)
	}
	if e, ok := m.chatBodyCache["visible1"]; !ok || e.rendered == "STALE_VISIBLE" {
		t.Errorf("expected the visible cache entry recomputed with a fresh timestamp, got %+v, ok=%v", e, ok)
	}
}

// TestCMailInputBox_WidthConstantBetweenEmptyAndTyped guards the compose
// box against widening once typing starts (the placeholder and typed
// renders take different paths). Reuses inputBoxLines from
// chatrooms_test.go (same package).
func TestCMailInputBox_WidthConstantBetweenEmptyAndTyped(t *testing.T) {
	conv := model.Conversation{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}}
	m := NewCMailModel("neo", "", api.NewMockClient())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	m.activeConvID = "c1"
	m.activeConv = &conv
	m.mode = cmailModeDetail
	m.input.Focus()

	top, content, bottom := inputBoxLines(t, m.View())
	for name, l := range map[string]string{"top (empty)": top, "content (empty)": content, "bottom (empty)": bottom} {
		if w := lipgloss.Width(l); w != m.width {
			t.Errorf("%s line width = %d, want %d (m.width)", name, w, m.width)
		}
	}

	m.input.SetValue("hello world")
	m.input.SetCursor(11)
	top, content, bottom = inputBoxLines(t, m.View())
	for name, l := range map[string]string{"top (typed)": top, "content (typed)": content, "bottom (typed)": bottom} {
		if w := lipgloss.Width(l); w != m.width {
			t.Errorf("%s line width = %d, want %d (m.width) — box must not widen once typing starts", name, w, m.width)
		}
	}
}

// --- typing indicator ---

func cmailInConversation(client api.Client, convID string) CMailModel {
	conv := model.Conversation{ID: convID, Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}}
	m := NewCMailModel("neo", "", client)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	// Matches production default (App.typingIndicatorsEnabled, hydrated true
	// unless the user opted out) — tests that specifically exercise the
	// toggle-off path set this false explicitly.
	m.typingIndicatorsEnabled = true
	m.activeConvID = convID
	m.activeConv = &conv
	m.mode = cmailModeDetail
	m.input.Focus() // real usage always focuses on conversation open; without this,
	// textarea.Update() no-ops (it early-returns when unfocused), silently
	// breaking any test that types through the normal forwarding path.
	return m
}

func TestCMail_NewlineKey_InsertsLineBreak(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("one")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("two")})

	if got := m.input.Value(); got != "one\ntwo" {
		t.Errorf("input = %q, want %q", got, "one\ntwo")
	}
}

// --- slash commands ---

func TestCMail_Send_UnknownCommandIsRejected(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("/bogus")

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("expected no command for an unknown slash command")
	}
	if view := m.View(); !strings.Contains(view, "unknown command: /bogus") {
		t.Errorf("expected an unknown-command notice in the view, got: %q", view)
	}
}

func TestCMail_Send_LocaltimeIsCircOnly(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("/localtime 09:30")

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("expected no command: /localtime is cIRC-only")
	}
	if view := m.View(); !strings.Contains(view, "unknown command: /localtime") {
		t.Errorf("expected an unknown-command notice in the view, got: %q", view)
	}
}

func TestCMail_Send_KnownCommandStillSends(t *testing.T) {
	cases := []string{
		"/me waves",
		"/comic+rainbow hi",
		"/spoiler secret",
		"/gif https://example.com/a.gif",
		"/song https://youtu.be/x | artist | title",
		"/dice 4d6kh3",
		"/dice:20:2",
		"/spin",
		"/tarot will it ship?",
	}
	for _, body := range cases {
		t.Run(body, func(t *testing.T) {
			m := cmailInConversation(api.NewMockClient(), "c1")
			m.input.SetValue(body)

			m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil {
				t.Fatalf("expected a send command for known slash command %q", body)
			}
			msg, ok := cmd().(SendCMailMsg)
			if !ok {
				t.Fatalf("expected SendCMailMsg, got %T", cmd())
			}
			if msg.Body != body {
				t.Errorf("Body = %q, want %q", msg.Body, body)
			}
		})
	}
}

// TestCMail_Send_CircOnlyCommandsRejected guards against C-Mail accepting
// /mute-family or /localtime commands — the server only supports those in
// CIRC (docs/00-latest-api-reference.md).
func TestCMail_Send_CircOnlyCommandsRejected(t *testing.T) {
	for _, body := range []string{"/mute someone", "/localtime 12:00"} {
		t.Run(body, func(t *testing.T) {
			m := cmailInConversation(api.NewMockClient(), "c1")
			m.input.SetValue(body)

			m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd != nil {
				t.Fatalf("expected no command for CIRC-only command %q in C-Mail", body)
			}
			cmdWord := strings.Fields(body)[0]
			if view := m.View(); !strings.Contains(view, "unknown command: "+cmdWord) {
				t.Errorf("expected an unknown-command notice in the view, got: %q", view)
			}
		})
	}
}

func TestCMail_Send_ArtIsSent(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	body := "/art\n /\\_/\\\n( o.o )"
	m.input.SetValue(body)

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected a send command for /art")
	}
	msg, ok := cmd().(SendCMailMsg)
	if !ok || msg.Body != body {
		t.Errorf("cmd() = %#v, want SendCMailMsg with the art body unchanged", cmd())
	}
}

func TestCMail_Send_BorkRewritesBody(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("/bork the nation")

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected a send command for /bork")
	}
	msg, ok := cmd().(SendCMailMsg)
	if !ok {
		t.Fatalf("expected SendCMailMsg, got %T", cmd())
	}
	if want := "zee nashun Bork Bork Bork!"; msg.Body != want {
		t.Errorf("Body = %q, want %q", msg.Body, want)
	}
}

func TestCMail_Send_BorkRejectsNothingOrCommand(t *testing.T) {
	cases := []struct{ in, notice string }{
		{"/bork", "/bork: nothing to send"},
		{"/bork /me waves", "/bork: cannot wrap another command"},
	}
	for _, tt := range cases {
		t.Run(tt.in, func(t *testing.T) {
			m := cmailInConversation(api.NewMockClient(), "c1")
			m.input.SetValue(tt.in)

			m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd != nil {
				t.Fatalf("expected no command for %q", tt.in)
			}
			if view := m.View(); !strings.Contains(view, tt.notice) {
				t.Errorf("expected notice %q in the view, got: %q", tt.notice, view)
			}
		})
	}
}

// TestCMail_Send_SpoilerCannotChain mirrors the same CIRC fix — /spoiler is
// a known style but the server rejects it chained with any other style.
func TestCMail_Send_SpoilerCannotChain(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("/spoiler+rainbow hi")

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("expected no command for /spoiler+rainbow (spoiler cannot be chained)")
	}
	if view := m.View(); !strings.Contains(view, "unknown command: /spoiler+rainbow") {
		t.Errorf("expected an unknown-command notice in the view, got: %q", view)
	}
}

// --- background-tab persistence ---

// TestDMReceived_DoesNotBumpUnreadWhileUnfocused confirms dmReceivedMsg alone
// never writes UnreadCount, even while the tab is unfocused — that field has
// a single writer, the account-wide userConvsReceivedMsg/SetConversations
// push (see docs/09-rtdb-cmail.md), so a local bump here would double-count
// against it.
func TestDMReceived_DoesNotBumpUnreadWhileUnfocused(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversations([]model.Conversation{{ID: "c1"}})
	m = m.SetFocused(false)

	m, _ = m.Update(dmReceivedMsg{msg: model.Message{Body: "hey"}})
	m, _ = m.Update(dmReceivedMsg{msg: model.Message{Body: "hey again"}})

	if got := m.TotalUnread(); got != 0 {
		t.Errorf("TotalUnread() = %d, want 0 (dmReceivedMsg alone must not write UnreadCount)", got)
	}
}

func TestDMReceived_DoesNotBumpUnreadWhileFocused(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversations([]model.Conversation{{ID: "c1"}})
	m = m.SetFocused(true)

	m, _ = m.Update(dmReceivedMsg{msg: model.Message{Body: "hey"}})

	if got := m.TotalUnread(); got != 0 {
		t.Errorf("TotalUnread() = %d, want 0 (actively viewing the conversation)", got)
	}
}

func TestSetFocusedCMail_ClearsUnreadOnReturn(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetFocused(false)
	m = m.SetConversations([]model.Conversation{{ID: "c1", UnreadCount: 1}}) // mirrors the account-wide push reporting a new message
	if got := m.TotalUnread(); got != 1 {
		t.Fatalf("setup: expected TotalUnread 1, got %d", got)
	}

	m = m.SetFocused(true)
	if got := m.TotalUnread(); got != 0 {
		t.Errorf("TotalUnread() = %d, want 0 after refocusing the tab", got)
	}
}

func TestHasLiveConv(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	if m.HasLiveConv() {
		t.Error("expected no live conversation before any conversation is opened")
	}

	m = cmailInConversation(api.NewMockClient(), "c1")
	if !m.HasLiveConv() {
		t.Error("expected HasLiveConv() once a conversation is open in detail mode")
	}
}

func TestIsDMStreamMsg(t *testing.T) {
	streamMsgs := []tea.Msg{
		dmReceivedMsg{},
		dmStreamClosedMsg{},
		typingHeartbeatTickMsg{},
		dmTypingReceivedMsg{},
	}
	for _, msg := range streamMsgs {
		if !IsDMStreamMsg(msg) {
			t.Errorf("IsDMStreamMsg(%T) = false, want true", msg)
		}
	}
	if IsDMStreamMsg(tea.KeyMsg{Type: tea.KeyEnter}) {
		t.Error("IsDMStreamMsg(tea.KeyMsg) = true, want false — key input must not be routed to a backgrounded conversation")
	}
}

func TestDMReceived_KeepsStreamingWhileUnfocused(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.dmSub = &dmSubscription{ConvID: "c1", C: make(chan model.Message)}
	m = m.SetFocused(false)

	_, cmd := m.Update(dmReceivedMsg{msg: model.Message{Body: "hey"}})
	if cmd == nil {
		t.Error("expected waitForDM to be re-issued so the stream keeps running in the background")
	}
}

func TestComposeEmptyCMail(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	if !m.ComposeEmpty() {
		t.Error("expected ComposeEmpty() true on a freshly opened conversation")
	}

	m.input.SetValue("hi")
	if m.ComposeEmpty() {
		t.Error("expected ComposeEmpty() false once text has been typed")
	}
}

func TestTypingAnnounced_StoresCadenceAndSchedulesHeartbeat(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m, cmd := m.Update(typingAnnouncedMsg{convID: "c1", heartbeatMs: 3000, staleAfterMs: 9000})
	if m.typingHeartbeatMs != 3000 {
		t.Errorf("typingHeartbeatMs = %d, want 3000", m.typingHeartbeatMs)
	}
	if cmd == nil {
		t.Fatal("expected a scheduled heartbeat command")
	}
}

func TestTypingAnnounced_StaleConvIDIgnored(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m2, cmd := m.Update(typingAnnouncedMsg{convID: "old-abandoned-conv", heartbeatMs: 3000, staleAfterMs: 9000})
	if cmd != nil {
		t.Error("expected no command for a stale announce response")
	}
	if m2.typingHeartbeatMs != 0 {
		t.Errorf("expected typingHeartbeatMs to remain unset, got %d", m2.typingHeartbeatMs)
	}
}

func TestTypingHeartbeatTick_StaleConvIDIgnored(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.announcingTyping = true
	m.typingHeartbeatMs = 3000

	_, cmd := m.Update(typingHeartbeatTickMsg{convID: "old-abandoned-conv"})
	if cmd != nil {
		t.Error("expected no command for a heartbeat tick from a conversation the user already left")
	}
}

func TestTypingHeartbeatTick_NotAnnouncingIgnored(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.typingHeartbeatMs = 3000

	_, cmd := m.Update(typingHeartbeatTickMsg{convID: "c1"})
	if cmd != nil {
		t.Error("expected no command for a heartbeat tick after typing already stopped")
	}
}

func TestTypingHeartbeatTick_ActiveReschedules(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.announcingTyping = true
	m.typingHeartbeatMs = 3000

	_, cmd := m.Update(typingHeartbeatTickMsg{convID: "c1"})
	if cmd == nil {
		t.Fatal("expected a batch command (send heartbeat + reschedule tick)")
	}
}

func TestTypingSubscribed_StaleConvIDCancelsAndIgnores(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	cancelled := false
	sub := &dmTypingSubscription{ConvID: "old-abandoned-conv", cancel: func() { cancelled = true }}

	m2, cmd := m.Update(dmTypingSubscribedMsg{convID: "old-abandoned-conv", sub: sub})
	if !cancelled {
		t.Error("expected the stale subscription to be cancelled")
	}
	if cmd != nil {
		t.Error("expected no command for a stale subscribe response")
	}
	if m2.typingSub != nil {
		t.Error("expected typingSub to remain nil for a stale subscribe response")
	}
}

func TestTypingStreamClosed_ResubscribesWhileConvStillOpen(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m2, cmd := m.Update(dmTypingStreamClosedMsg{convID: "c1"})
	if m2.typingSub != nil {
		t.Error("expected typingSub to be cleared")
	}
	if cmd == nil {
		t.Error("expected an immediate resubscribe command")
	}
}

func TestTypingStreamClosed_StaleConvIDIgnored(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	_, cmd := m.Update(dmTypingStreamClosedMsg{convID: "old-abandoned-conv"})
	if cmd != nil {
		t.Error("expected no command for a stale stream-closed event")
	}
}

// TestKeystroke_NonEmptyInput_AnnouncesTypingOnceAcrossMultipleKeys types "h"
// then "i" and expects announcingTyping to flip false→true exactly once, not
// re-announce on every keystroke.
func TestKeystroke_NonEmptyInput_AnnouncesTypingOnceAcrossMultipleKeys(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h")})
	if !m.announcingTyping {
		t.Fatal("expected announcingTyping to be true after the first keystroke")
	}
	if cmd == nil {
		t.Fatal("expected an announce+idle-check command on the first keystroke")
	}
	firstKeystrokeAt := m.lastKeystrokeAt

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	if !m.announcingTyping {
		t.Fatal("expected announcingTyping to remain true after the second keystroke")
	}
	if !m.lastKeystrokeAt.After(firstKeystrokeAt) && !m.lastKeystrokeAt.Equal(firstKeystrokeAt) {
		t.Error("expected lastKeystrokeAt to advance on the second keystroke")
	}
	if m.input.Value() != "hi" {
		t.Fatalf("input.Value() = %q, want hi", m.input.Value())
	}
}

// TestKeystroke_EmptyInput_ClearsTypingImmediately backspaces to empty while
// announcing and expects an immediate clear, not a wait for the idle tick.
func TestKeystroke_EmptyInput_ClearsTypingImmediately(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("h")
	m.input.SetCursor(1)
	m.announcingTyping = true

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if m.input.Value() != "" {
		t.Fatalf("input.Value() = %q, want empty after backspace", m.input.Value())
	}
	if m.announcingTyping {
		t.Error("expected announcingTyping to flip false immediately on emptying the input")
	}
	if cmd == nil {
		t.Fatal("expected a clear-typing command")
	}
}

// TestTypingAnimTick_IdleClearsTyping mirrors the old, now-deleted
// TestIdleCheck_NoRecentKeystroke_ClearsTyping — idle-clearing was merged
// into typingAnimTickMsg's handler (audit item #6: two independent 500ms
// tea.Tick chains coalesced into one). The merged handler's cmds batch has
// 2 entries (clear-typing + reschedule) exactly when idle-clearing fires;
// calling the returned tea.Cmd here is safe (tea.Batch with 2+ valid cmds
// returns BatchMsg immediately) but must not be done in the
// single-cmd (reschedule-only) case below, since tea.Batch collapses to
// the bare cmd itself then — calling *that* would block on tea.Tick's
// internal sleep.
func TestTypingAnimTick_IdleClearsTyping(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.announcingTyping = true
	m.lastKeystrokeAt = time.Now().Add(-5 * time.Second)

	m2, cmd := m.Update(typingAnimTickMsg{convID: "c1"})
	if m2.announcingTyping {
		t.Error("expected announcingTyping to flip false after the idle threshold")
	}
	if cmd == nil {
		t.Fatal("expected a batch command (clear-typing + reschedule)")
	}
	result := cmd() // call exactly once — a collapsed single-cmd result can be a tea.Tick, safe to invoke only once
	batch, ok := result.(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Errorf("expected a 2-cmd batch (clear-typing + reschedule), got %#v", result)
	}
}

// TestTypingAnimTick_RecentKeystrokeKeepsAnnouncing mirrors the old, now-
// deleted TestIdleCheck_RecentKeystroke_Reschedules.
func TestTypingAnimTick_RecentKeystrokeKeepsAnnouncing(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.announcingTyping = true
	m.lastKeystrokeAt = time.Now()

	m2, cmd := m.Update(typingAnimTickMsg{convID: "c1"})
	if !m2.announcingTyping {
		t.Error("expected announcingTyping to remain true with a recent keystroke")
	}
	if cmd == nil {
		t.Fatal("expected a rescheduled command")
	}
}

// --- typing-indicators toggle (audit item #6) ---

func TestConvOpenCmds_TypingIndicatorsDisabled_OmitsTypingSubscriptionAndTick(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.typingIndicatorsEnabled = false

	cmd := m.ConvOpenCmds("c1")
	if cmd == nil {
		t.Fatal("expected a batch command")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Errorf("expected a 2-cmd batch (load history + open DM subscription only), got %#v", cmd())
	}
}

func TestConvOpenCmds_TypingIndicatorsEnabled_IncludesTypingSubscriptionAndTick(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.typingIndicatorsEnabled = true

	cmd := m.ConvOpenCmds("c1")
	if cmd == nil {
		t.Fatal("expected a batch command")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 4 {
		t.Errorf("expected a 4-cmd batch (+ typing subscription + merged anim/idle tick), got %#v", cmd())
	}
}

func TestCMailEnterOpensConversation_TypingIndicatorsDisabled_OmitsTypingCmds(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.typingIndicatorsEnabled = false
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}},
	})

	m2, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m2.IsShowingDetail() {
		t.Fatal("setup: expected detail mode after Enter")
	}
	if cmd == nil {
		t.Fatal("expected a batch command")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 3 {
		t.Errorf("expected a 3-cmd batch (load history + open DM subscription + CMailConvSelectedMsg only), got %#v", cmd())
	}
}

func TestCMailEnterOpensConversation_TypingIndicatorsEnabled_IncludesTypingCmds(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.typingIndicatorsEnabled = true
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}},
	})

	m2, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m2.IsShowingDetail() {
		t.Fatal("setup: expected detail mode after Enter")
	}
	if cmd == nil {
		t.Fatal("expected a batch command")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 5 {
		t.Errorf("expected a 5-cmd batch (+ typing subscription + merged anim/idle tick), got %#v", cmd())
	}
}

// TestCMailEnter_EmitsOtherUsernameWhenNotCached confirms opening a
// conversation includes the other participant's username in
// CMailConvSelectedMsg.OtherUsername when their profile hasn't been fetched
// yet, so App knows to fetch it (see OtherProfileFetchTarget).
func TestCMailEnter_EmitsOtherUsernameWhenNotCached(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}},
	})

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected a batch command opening the conversation")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 3 {
		t.Fatalf("expected a batch of at least 3 commands, got %T", cmd())
	}
	selected, ok := batch[2]().(CMailConvSelectedMsg)
	if !ok {
		t.Fatalf("batch[2]() = %T, want CMailConvSelectedMsg", batch[2]())
	}
	if selected.OtherUsername != "trinity" {
		t.Errorf("OtherUsername = %q, want %q", selected.OtherUsername, "trinity")
	}
}

// TestCMailEnter_OmitsOtherUsernameWhenAlreadyCached confirms no fetch is
// requested for a conversation partner whose profile is already cached.
func TestCMailEnter_OmitsOtherUsernameWhenAlreadyCached(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}},
	})
	m = m.SetOtherProfile("trinity", model.User{Username: "trinity"})

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 3 {
		t.Fatalf("expected a batch of at least 3 commands, got %T", cmd())
	}
	selected, ok := batch[2]().(CMailConvSelectedMsg)
	if !ok {
		t.Fatalf("batch[2]() = %T, want CMailConvSelectedMsg", batch[2]())
	}
	if selected.OtherUsername != "" {
		t.Errorf("expected empty OtherUsername for an already-cached profile, got %q", selected.OtherUsername)
	}
}

func TestHandleTypingInputChanged_DisabledIsNoop(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.typingIndicatorsEnabled = false

	m2, cmd := m.handleTypingInputChanged("hello")
	if m2.announcingTyping {
		t.Error("expected announcingTyping to stay false when typing indicators are disabled")
	}
	if cmd != nil {
		t.Error("expected no cmd when typing indicators are disabled")
	}
}

// TestSharedConfigMsg_TypingIndicatorsLiveDisable_CancelsSubscriptionAndClearsAnnouncing
// guards the live-toggle path: the merged tick's own typingIndicatorsEnabled
// guard stops the animation side within one 500ms tick on its own, but the
// RTDB subscription is push-based (nothing else would close it) and the
// SharedConfigMsg handler must cancel it explicitly, or it — and the
// "@x is typing" render it feeds — would keep running until the
// conversation closes.
func TestSharedConfigMsg_TypingIndicatorsLiveDisable_CancelsSubscriptionAndClearsAnnouncing(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.typingIndicatorsEnabled = true
	m.typingSub = &dmTypingSubscription{ConvID: "c1", C: make(chan []model.TypingUser), cancel: func() {}}
	m.typingUsers = []model.TypingUser{{Username: "trinity"}}
	m.announcingTyping = true

	m2, cmd := m.Update(SharedConfigMsg{TypingIndicatorsEnabled: false})

	if m2.typingIndicatorsEnabled {
		t.Error("expected typingIndicatorsEnabled to flip false")
	}
	if m2.typingSub != nil {
		t.Error("expected typingSub to be cancelled and cleared")
	}
	if m2.announcingTyping {
		t.Error("expected announcingTyping to clear on live-disable")
	}
	if len(m2.typingUsers) != 0 {
		t.Error("expected typingUsers to be cleared so the indicator stops rendering")
	}
	if cmd == nil {
		t.Fatal("expected a clear-typing command")
	}
}

func TestSharedConfigMsg_TypingIndicatorsLiveEnable_ReopensSubscription(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.typingIndicatorsEnabled = false

	m2, cmd := m.Update(SharedConfigMsg{TypingIndicatorsEnabled: true})

	if !m2.typingIndicatorsEnabled {
		t.Error("expected typingIndicatorsEnabled to flip true")
	}
	if cmd == nil {
		t.Fatal("expected a batch reopening the subscription and tick")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Errorf("expected a 2-cmd batch (open typing subscription + schedule merged tick), got %#v", cmd())
	}
}

// TestSendMessage_ClearsAnnouncingTypingWithoutNetworkCall presses enter
// while announcing and expects the local flag to clear, but no ClearTyping
// call bundled in — the server auto-clears typing on send.
func TestSendMessage_ClearsAnnouncingTypingWithoutNetworkCall(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("hello")
	m.input.SetCursor(5)
	m.announcingTyping = true

	m2, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m2.announcingTyping {
		t.Error("expected announcingTyping to flip false on send")
	}
	if cmd == nil {
		t.Fatal("expected a SendCMailMsg command")
	}
	if msg := cmd(); msg == nil {
		t.Fatal("expected the command to produce a message")
	} else if _, ok := msg.(SendCMailMsg); !ok {
		t.Errorf("expected SendCMailMsg, got %T", msg)
	}
}

func TestEsc_SendsClearTypingWhenAnnouncing(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.announcingTyping = true

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("expected a batch command including clearTypingCmd")
	}
}

func TestEsc_NoClearTypingWhenNotAnnouncing(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil {
		t.Error("expected no command when leaving a conversation without an active typing announce")
	}
}

// TestTypingReceived_ShowsIndicatorForOtherParticipant confirms the
// indicator appears right after the header's own "@other" title (not
// repeating the username a second time) so it reads as one sentence.
func TestTypingReceived_ShowsIndicatorForOtherParticipant(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m, _ = m.Update(dmTypingReceivedMsg{users: []model.TypingUser{{UserID: "u2", Username: "trinity", Timestamp: time.Now()}}})
	view := m.View()
	if !strings.Contains(view, "@trinity is typing") {
		t.Errorf("expected the header to read '@trinity is typing...', got: %q", view)
	}
	if strings.Count(view, "trinity") != 1 {
		t.Errorf("expected trinity's name to appear exactly once (not repeated in the indicator), got: %q", view)
	}
}

func TestTypingReceived_IgnoresEntryForSelf(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m, _ = m.Update(dmTypingReceivedMsg{users: []model.TypingUser{{UserID: "u1", Username: "neo", Timestamp: time.Now()}}})
	if strings.Contains(m.View(), "is typing") {
		t.Errorf("did not expect a typing indicator for the current user, got: %q", m.View())
	}
}

func TestTypingAnimTick_AdvancesFrameAndReschedules(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m, cmd := m.Update(typingAnimTickMsg{convID: "c1"})
	if m.typingAnimFrame != 1 {
		t.Errorf("typingAnimFrame = %d, want 1", m.typingAnimFrame)
	}
	if cmd == nil {
		t.Fatal("expected a rescheduled animation tick command")
	}
}

func TestTypingAnimTick_StaleConvIDIgnored(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m2, cmd := m.Update(typingAnimTickMsg{convID: "old-abandoned-conv"})
	if cmd != nil {
		t.Error("expected no command for a stale animation tick")
	}
	if m2.typingAnimFrame != 0 {
		t.Errorf("expected typingAnimFrame to remain unchanged, got %d", m2.typingAnimFrame)
	}
}

func TestTypingIndicator_DotsCycleThroughZeroOneTwoThree(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.typingUsers = []model.TypingUser{{UserID: "u2", Username: "trinity", Timestamp: time.Now()}}

	want := []int{0, 1, 2, 3, 0, 1, 2, 3}
	for frame, wantDots := range want {
		m.typingAnimFrame = frame
		got := strings.Count(m.typingIndicator(), ".")
		if got != wantDots {
			t.Errorf("frame %d: dot count = %d, want %d", frame, got, wantDots)
		}
	}
}

// --- style animation ticker (coarse-scoped, see maybeStartStyleAnim) ---

func TestCMailUpdate_StartsStyleAnimTickerWhenAnimatedMessageArrives(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	m, cmd := m.Update(dmReceivedMsg{msg: model.Message{ID: "m1", Body: "hi", Style: []string{"blink"}}})

	if !m.styleAnimRunning {
		t.Error("expected styleAnimRunning = true after an animated-style message arrived")
	}
	if cmd == nil {
		t.Error("expected a non-nil tea.Cmd to start the animation ticker")
	}
}

func TestCMailUpdate_StyleAnimTick_AdvancesFrameAndRearms(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(dmReceivedMsg{msg: model.Message{ID: "m1", Body: "hi", Style: []string{"wave"}}})
	if !m.styleAnimRunning {
		t.Fatal("setup: expected styleAnimRunning = true")
	}

	m, cmd := m.Update(styleAnimTickMsg{})

	if m.styleAnimFrame != 1 {
		t.Errorf("styleAnimFrame = %d, want 1", m.styleAnimFrame)
	}
	if cmd == nil {
		t.Error("expected a non-nil tea.Cmd to rearm the ticker")
	}
}

// TestCMailUpdate_StyleAnimTick_PausedSkipsRerenderButKeepsTicking guards the
// image-modal fix: while animPaused is set, a styleAnimTickMsg must not
// change the rendered viewport content, but the ticker chain must keep
// rearming so the animation resumes immediately once animPaused is cleared.
func TestCMailUpdate_StyleAnimTick_PausedSkipsRerenderButKeepsTicking(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(dmReceivedMsg{msg: model.Message{ID: "m1", Body: "hi", Style: []string{"wave"}}})
	if !m.styleAnimRunning {
		t.Fatal("setup: expected styleAnimRunning = true")
	}
	m = m.SetAnimPaused(true)
	before := m.viewport.View()

	m, cmd := m.Update(styleAnimTickMsg{})

	if m.viewport.View() != before {
		t.Error("expected the viewport to be unchanged by a styleAnimTickMsg while animPaused")
	}
	if cmd == nil {
		t.Error("expected a non-nil tea.Cmd to rearm the ticker even while paused")
	}
}

func TestSetFocusedCMail_ResumesStyleAnimAfterBackgroundedTickIsDropped(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(dmReceivedMsg{msg: model.Message{ID: "m1", Body: "hi", Style: []string{"wave"}}})
	if !m.styleAnimRunning {
		t.Fatal("setup: expected styleAnimRunning = true")
	}

	// Simulate switching away: the in-flight styleAnimTickMsg is dropped by
	// App's message routing (it's not an IsDMStreamMsg), so updateInner
	// never runs to clear styleAnimRunning. Switching back must still be
	// able to restart the ticker.
	m = m.SetFocused(false)
	m = m.SetFocused(true)

	m, cmd := m.maybeStartStyleAnim()
	if !m.styleAnimRunning {
		t.Error("expected styleAnimRunning = true after resuming")
	}
	if cmd == nil {
		t.Error("expected a non-nil tea.Cmd restarting the ticker after refocusing")
	}
}

// --- VisibleInlineImages ---

// TestCMail_VisibleInlineImages_DisabledByDefault mirrors Feed's equivalent:
// a message with an eligible image URL in its body reports no slots until
// InlineImagesEnabled arrives via SharedConfigMsg.
func TestCMail_VisibleInlineImages_DisabledByDefault(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, Body: "check this out https://example.com/pic.png", CreatedAt: time.Now()},
	})

	if slots := m.VisibleInlineImages(); slots != nil {
		t.Errorf("expected no slots while disabled, got %+v", slots)
	}
}

// TestCMail_VisibleInlineImages_AttachmentAndBodyURL confirms both image
// sources chatInlineImageURL recognizes (the ImageUrl attachment field, and a
// plain image URL typed in the body) produce a slot once enabled, without
// disturbing the other's existing text/badge.
func TestCMail_VisibleInlineImages_AttachmentAndBodyURL(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 80}) // tall enough that both messages' image bands stay fully in view
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/attach.png", CreatedAt: time.Now()},
		{ID: "m2", From: model.User{Username: "trinity"}, Body: "look at https://example.com/pic.png", CreatedAt: time.Now().Add(time.Minute)},
	})

	slots := m.VisibleInlineImages()
	if len(slots) != 2 {
		t.Fatalf("expected 2 slots (attachment + body URL), got %d: %+v", len(slots), slots)
	}
	if slots[0].URL != "https://example.com/attach.png" {
		t.Errorf("slots[0].URL = %q, want the attachment URL", slots[0].URL)
	}
	if slots[1].URL != "https://example.com/pic.png" {
		t.Errorf("slots[1].URL = %q, want the body URL", slots[1].URL)
	}
}

// TestCMail_VisibleInlineImages_RowAccountsForHeader mirrors Chatrooms'
// equivalent regression test: View() stacks a 1-line header and a 1-line
// divider above the message viewport (cmailDetailHeaderRows), so a slot's
// screen-relative Row must include that offset or an image near the top of
// the viewport lands on the header/divider instead of its message.
func TestCMail_VisibleInlineImages_RowAccountsForHeader(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 80})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/a.png", CreatedAt: time.Now()},
	})
	m.viewport.SetYOffset(0)

	slots := m.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("expected 1 slot, got %d: %+v", len(slots), slots)
	}
	wantRow := m.msgOffsets[0] + m.msgImages[0][0].Line + cmailDetailHeaderRows
	if slots[0].Row != wantRow {
		t.Errorf("Row = %d, want %d (viewport-relative position + cmailDetailHeaderRows) — a message near the top of the viewport must not land on the header/divider lines above it", slots[0].Row, wantRow)
	}

	lines := strings.Split(m.View(), "\n")
	if slots[0].Row >= len(lines) {
		t.Fatalf("Row %d is out of range of View()'s %d lines", slots[0].Row, len(lines))
	}
	if strings.Contains(lines[slots[0].Row], "@trinity") || strings.Contains(ansi.Strip(lines[slots[0].Row]), "─") {
		t.Errorf("Row %d lands on the header/divider line: %q", slots[0].Row, lines[slots[0].Row])
	}
}

// TestCMail_VisibleInlineImages_HeaderBadge confirms the other participant's
// supporter badge renders next to the "@username" detail header (row 0)
// once their full profile has been fetched and cached (SetOtherProfile) —
// and only the header, not the conversation list card or per-message.
// Conversation data (Participants) is deliberately left as the real thin
// shape (no badge fields) here — TestCMail_VisibleInlineImages_NoHeaderBadgeBeforeFetch
// covers the pre-fetch state. Also confirms no second (guild) badge slot —
// GuildIcon isn't a resolvable badge code even once a full profile is cached.
func TestCMail_VisibleInlineImages_HeaderBadge(t *testing.T) {
	conv := model.Conversation{ID: "c1", Participants: []model.User{
		{Username: "neo"},
		{Username: "trinity"},
	}}
	m := NewCMailModel("neo", "", api.NewMockClient())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	m.activeConvID = "c1"
	m.activeConv = &conv
	m.mode = cmailModeDetail
	m = m.SetOtherProfile("trinity", model.User{
		Username: "trinity", IsSupporter: true, SupporterIcon: "pi", GuildIcon: "ph:crown",
	})

	slots := m.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("expected exactly 1 badge slot (supporter only), got %d: %+v", len(slots), slots)
	}
	if !strings.HasSuffix(slots[0].Key, "badge:0") {
		t.Errorf("Key = %q, want a suffix of badge:0", slots[0].Key)
	}
	if slots[0].URL != "badge:pi" {
		t.Errorf("URL = %q, want badge:pi", slots[0].URL)
	}
	if slots[0].Row != 0 {
		t.Errorf("expected the header badge on row 0, got %d", slots[0].Row)
	}
}

// TestCMail_VisibleInlineImages_NoHeaderBadgeBeforeFetch confirms no header
// badge shows before the other participant's profile has been fetched —
// conversation data (Participants) never carries SupporterIcon on its own.
func TestCMail_VisibleInlineImages_NoHeaderBadgeBeforeFetch(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})

	for _, s := range m.VisibleInlineImages() {
		if strings.Contains(s.Key, "badge:") {
			t.Errorf("expected no badge slots before the profile fetch completes, got %+v", s)
		}
	}
}

// TestCMail_InlineImages_SuppressesRedundantTextOnceEnabled mirrors
// Chatrooms' equivalent: the attachment badge and a body that's nothing but
// the image URL disappear once inline images are enabled, reappear when
// disabled, and a URL embedded alongside other text is left alone either way.
func TestCMail_InlineImages_SuppressesRedundantTextOnceEnabled(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 80})
	msgs := []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/attach.png", CreatedAt: time.Now()},
		{ID: "m2", From: model.User{Username: "trinity"}, Body: "https://example.com/pic.png", CreatedAt: time.Now().Add(time.Minute)},
		{ID: "m3", From: model.User{Username: "trinity"}, Body: "check this out: https://example.com/mixed.png", CreatedAt: time.Now().Add(2 * time.Minute)},
	}

	disabled, _, _, _ := renderChatMessagesWithSelection(msgs, m.currentUser, m.location(), m.timeDisplayFormat, m.viewport.Width, m.styleAnimFrame, "", false, nil, nil)
	if !strings.Contains(disabled, "https://example.com/attach.png") || !strings.Contains(disabled, "https://example.com/pic.png") {
		t.Fatalf("setup: expected both URLs visible while disabled, got: %q", disabled)
	}

	enabled, _, _, _ := renderChatMessagesWithSelection(msgs, m.currentUser, m.location(), m.timeDisplayFormat, m.viewport.Width, m.styleAnimFrame, "", true, nil, nil)
	if strings.Contains(enabled, "https://example.com/attach.png") {
		t.Errorf("expected the attachment URL suppressed once enabled, got: %q", enabled)
	}
	if strings.Contains(enabled, "[image]") {
		t.Errorf("expected the [image] badge suppressed once enabled, got: %q", enabled)
	}
	if strings.Contains(enabled, "https://example.com/pic.png") {
		t.Errorf("expected the body-only URL suppressed once enabled, got: %q", enabled)
	}
	if !strings.Contains(enabled, "https://example.com/mixed.png") {
		t.Errorf("expected a URL embedded alongside other text to stay visible (known scope limit), got: %q", enabled)
	}
}

// TestCMail_SetImageRealRows_ShrinksBandAndMovesLaterMessages mirrors
// Chatrooms' equivalent: once the real fetched row count is known, a later
// message must move up to sit right after the now much shorter band.
func TestCMail_SetImageRealRows_ShrinksBandAndMovesLaterMessages(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 200})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/a.png", CreatedAt: time.Now()},
		{ID: "m2", From: model.User{Username: "trinity"}, Body: "after the image", CreatedAt: time.Now().Add(time.Minute)},
	})
	if len(m.msgOffsets) != 2 {
		t.Fatalf("setup: expected 2 message offsets, got %d", len(m.msgOffsets))
	}
	beforeOffset := m.msgOffsets[1]

	m = m.SetImageRealRows(cmailMsgImageKey("m1"), 2)
	afterOffset := m.msgOffsets[1]

	if afterOffset >= beforeOffset {
		t.Errorf("expected m2's offset to move up once m1's image band shrank: before=%d, after=%d", beforeOffset, afterOffset)
	}
}

// TestCMail_SetImageRealRows_StaysAtBottomWhenAlreadyThere mirrors
// Chatrooms' equivalent regression test for the conversation-open scroll gap.
func TestCMail_SetImageRealRows_StaysAtBottomWhenAlreadyThere(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/a.png", CreatedAt: time.Now()},
		{ID: "m2", From: model.User{Username: "trinity"}, Body: "one", CreatedAt: time.Now().Add(time.Minute)},
		{ID: "m3", From: model.User{Username: "trinity"}, Body: "two", CreatedAt: time.Now().Add(2 * time.Minute)},
		{ID: "m4", From: model.User{Username: "trinity"}, Body: "three", CreatedAt: time.Now().Add(3 * time.Minute)},
	})
	if !m.viewport.AtBottom() {
		t.Fatal("setup: expected SetConversationMessages to land at the bottom")
	}

	m = m.SetImageRealRows(cmailMsgImageKey("m1"), 2)

	if !m.viewport.AtBottom() {
		t.Error("expected the viewport to still be at the bottom after the band shrank, not settle above it")
	}
}

// TestCMail_SetImageRealRows_DoesNotYankScrolledUpView mirrors Chatrooms'
// equivalent: a user reading history shouldn't be pulled back to the bottom.
func TestCMail_SetImageRealRows_DoesNotYankScrolledUpView(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/a.png", CreatedAt: time.Now()},
		{ID: "m2", From: model.User{Username: "trinity"}, Body: "one", CreatedAt: time.Now().Add(time.Minute)},
		{ID: "m3", From: model.User{Username: "trinity"}, Body: "two", CreatedAt: time.Now().Add(2 * time.Minute)},
		{ID: "m4", From: model.User{Username: "trinity"}, Body: "three", CreatedAt: time.Now().Add(3 * time.Minute)},
	})
	m.viewport.SetYOffset(0)
	if m.viewport.AtBottom() {
		t.Fatal("setup: expected scrolling to top to leave the bottom")
	}

	m = m.SetImageRealRows(cmailMsgImageKey("m1"), 2)

	if m.viewport.AtBottom() {
		t.Error("expected the scrolled-up view to stay put, not get yanked back to the bottom")
	}
}

// --- Always-sticky scroll + unread-while-scrolled-up ---

// manyPlainCMailMessages returns n one-line messages, enough to overflow a
// small test viewport so AtBottom()/scrolling are actually meaningful.
func manyPlainCMailMessages(n int) []model.Message {
	msgs := make([]model.Message, n)
	for i := range msgs {
		msgs[i] = model.Message{
			ID:        fmt.Sprintf("m%d", i),
			From:      model.User{Username: "trinity"},
			Body:      fmt.Sprintf("message %d", i),
			CreatedAt: time.Now().Add(time.Duration(i) * time.Minute),
		}
	}
	return msgs
}

// TestCMail_AppendMessage_DoesNotScrollWhenScrolledUp mirrors Chatrooms'
// equivalent: any live message must never auto-scroll a scrolled-up view.
func TestCMail_AppendMessage_DoesNotScrollWhenScrolledUp(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m = m.SetConversationMessages("c1", manyPlainCMailMessages(10))
	m.viewport.SetYOffset(0)
	if m.viewport.AtBottom() {
		t.Fatal("setup: expected scrolling to top to leave the bottom")
	}
	yOffsetBefore := m.viewport.YOffset

	m = m.AppendMessage(model.Message{ID: "new", From: model.User{Username: "trinity"}, Body: "just arrived", CreatedAt: time.Now()})

	if m.viewport.YOffset != yOffsetBefore {
		t.Errorf("expected YOffset to stay at %d, got %d — a new message scrolled a scrolled-up view", yOffsetBefore, m.viewport.YOffset)
	}
	if m.viewport.AtBottom() {
		t.Error("expected the scrolled-up view to stay scrolled up after a new message arrives")
	}
}

// TestCMail_AppendMessage_FollowsWhenAlreadyAtBottom confirms the existing
// "caught up" behavior still auto-follows new messages.
func TestCMail_AppendMessage_FollowsWhenAlreadyAtBottom(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m = m.SetConversationMessages("c1", manyPlainCMailMessages(10))
	if !m.viewport.AtBottom() {
		t.Fatal("setup: expected SetConversationMessages to land at the bottom")
	}

	m = m.AppendMessage(model.Message{ID: "new", From: model.User{Username: "trinity"}, Body: "just arrived", CreatedAt: time.Now()})

	if !m.viewport.AtBottom() {
		t.Error("expected the view to keep following once caught up")
	}
}

// TestCMail_TotalUnread_UnaffectedByDMReceivedWhileScrolledUp confirms a
// live dmReceivedMsg never touches UnreadCount by itself, even while
// scrolled up away from the bottom — UnreadCount has a single writer, the
// account-wide userConvsReceivedMsg/SetConversations push (see
// docs/09-rtdb-cmail.md), so a second local writer here would double-count
// against that push.
func TestCMail_TotalUnread_UnaffectedByDMReceivedWhileScrolledUp(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.conversations = []model.Conversation{{ID: "c1"}} // TotalUnread reads from here, not activeConv
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m = m.SetFocused(true)
	m = m.SetConversationMessages("c1", manyPlainCMailMessages(10))
	m.viewport.SetYOffset(0)
	if m.viewport.AtBottom() {
		t.Fatal("setup: expected scrolling to top to leave the bottom")
	}

	m, _ = m.Update(dmReceivedMsg{msg: model.Message{ID: "new", From: model.User{Username: "trinity"}, Body: "hi", CreatedAt: time.Now()}})

	if m.TotalUnread() != 0 {
		t.Errorf("TotalUnread() = %d, want 0 (dmReceivedMsg alone must not write UnreadCount)", m.TotalUnread())
	}

	// The account-wide push is what actually reflects the new unread state.
	m, _ = m.Update(userConvsReceivedMsg{convs: []model.Conversation{{ID: "c1", UnreadCount: 1}}})

	if m.TotalUnread() != 1 {
		t.Errorf("TotalUnread() = %d, want 1 after the account-wide push", m.TotalUnread())
	}
}

// TestCMail_TotalUnread_NoIncrementWhileFocusedAndAtBottom confirms a
// message you're actively watching arrive never marks itself unread.
func TestCMail_TotalUnread_NoIncrementWhileFocusedAndAtBottom(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.conversations = []model.Conversation{{ID: "c1"}}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m = m.SetFocused(true)
	m = m.SetConversationMessages("c1", manyPlainCMailMessages(10))
	if !m.viewport.AtBottom() {
		t.Fatal("setup: expected SetConversationMessages to land at the bottom")
	}

	m, _ = m.Update(dmReceivedMsg{msg: model.Message{ID: "new", From: model.User{Username: "trinity"}, Body: "hi", CreatedAt: time.Now()}})

	if m.TotalUnread() != 0 {
		t.Errorf("TotalUnread() = %d, want 0 (caught up, no reason to mark unread)", m.TotalUnread())
	}
}

// --- message buffer cap ---
// Mirrors TestAppendMessage_TrimsOldestWhenOverByteCap /
// TestAppendMessage_ClearsSelectionOnEviction /
// TestPrependMessages_NotSubjectToByteCap in chatrooms_test.go — CMail's
// AppendMessage is meant to behave identically, just scoped to
// m.activeConv.Messages instead of m.messages.

func TestCMailAppendMessage_TrimsOldestWhenOverByteCap(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	big := chatMessageBufferMaxBytes / 3
	m = m.SetConversationMessages("c1", []model.Message{
		bigMessage("old1", big),
		bigMessage("old2", big),
	})

	m = m.AppendMessage(bigMessage("new1", big))
	m = m.AppendMessage(bigMessage("new2", big))

	msgs := m.activeConv.Messages
	if len(msgs) == 0 {
		t.Fatal("expected at least one message to remain")
	}
	if msgs[len(msgs)-1].ID != "new2" {
		t.Errorf("expected newest message to survive, got last ID %q", msgs[len(msgs)-1].ID)
	}
	for _, msg := range msgs {
		if msg.ID == "old1" {
			t.Error("expected oldest message to be evicted, found old1 still present")
		}
	}
	total := 0
	for _, msg := range msgs {
		total += estimatedMessageSize(msg)
	}
	if total > chatMessageBufferMaxBytes {
		t.Errorf("total estimated size = %d, want <= %d", total, chatMessageBufferMaxBytes)
	}
}

// TestCMailTrimMessageBuffer_EvictsStaleBodyCache mirrors
// TestTrimMessageBuffer_EvictsStaleBodyCache (chatrooms_test.go) — an entry
// for a message evicted from activeConv.Messages by the byte cap must be
// dropped too, or it sits in memory forever keyed by an ID nothing will ever
// look up again.
func TestCMailTrimMessageBuffer_EvictsStaleBodyCache(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	big := chatMessageBufferMaxBytes
	m = m.SetConversationMessages("c1", []model.Message{bigMessage("old1", big), bigMessage("old2", big)})
	m.chatBodyCache = map[string]cmailBodyCacheEntry{
		"old1": {rendered: "stale"},
		"old2": {rendered: "kept"},
	}

	m = m.trimMessageBuffer()

	if _, ok := m.chatBodyCache["old1"]; ok {
		t.Error("expected chatBodyCache entry for the evicted message to be removed")
	}
	if _, ok := m.chatBodyCache["old2"]; !ok {
		t.Error("expected chatBodyCache entry for the surviving message to remain")
	}
}

// TestCMailSetConversationMessages_EvictsStaleBodyCache mirrors
// TestSetMessages_EvictsStaleBodyCache (chatrooms_test.go) —
// SetConversationMessages wholesale-replacing activeConv.Messages
// (conversation open/switch, or a fresh history load) is the other point a
// message can permanently drop out of the loaded history, so it needs the
// same cache cleanup as trimMessageBuffer.
func TestCMailSetConversationMessages_EvictsStaleBodyCache(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.chatBodyCache = map[string]cmailBodyCacheEntry{
		"gone": {rendered: "stale"},
		"kept": {rendered: "fresh"},
	}

	m = m.SetConversationMessages("c1", []model.Message{{ID: "kept", From: model.User{Username: "trinity"}, CreatedAt: time.Now()}})

	if _, ok := m.chatBodyCache["gone"]; ok {
		t.Error("expected chatBodyCache entry for a message no longer in activeConv.Messages to be evicted")
	}
	if _, ok := m.chatBodyCache["kept"]; !ok {
		t.Error("expected chatBodyCache entry for a message still in activeConv.Messages to survive")
	}
}

func TestCMailAppendMessage_ClearsSelectionOnEviction(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	big := chatMessageBufferMaxBytes / 2
	m = m.SetConversationMessages("c1", []model.Message{bigMessage("old1", big)})
	m.selectedMsgID = "old1"

	m = m.AppendMessage(bigMessage("new1", big))
	m = m.AppendMessage(bigMessage("new2", big))

	if m.selectedMsgID != "" {
		t.Errorf("expected selectedMsgID cleared after its message was evicted, got %q", m.selectedMsgID)
	}
}

func TestCMailPrependMessages_NotSubjectToByteCap(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	big := chatMessageBufferMaxBytes
	m = m.SetConversationMessages("c1", []model.Message{bigMessage("recent", 10)})

	m = m.PrependMessages("c1", []model.Message{bigMessage("history", big)})

	msgs := m.activeConv.Messages
	if len(msgs) != 2 {
		t.Fatalf("expected prepend to keep both messages regardless of byte cap, got %d messages", len(msgs))
	}
	if msgs[0].ID != "history" {
		t.Errorf("expected prepended message first, got %q", msgs[0].ID)
	}
}

// TestCMailSetActiveConversation_ClearsImageRealRows guards against
// imageRealRows (keyed per image-bearing message) accumulating one entry per
// image ever viewed across every conversation opened in a session — it must
// reset when switching conversations, same as selectedMsgID does.
func TestCMailSetActiveConversation_ClearsImageRealRows(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.imageRealRows = map[string]int{"c1:msg1:0": 3}

	m = m.SetActiveConversation(model.Conversation{ID: "c2", Participants: []model.User{{Username: "neo"}, {Username: "morpheus"}}})

	if len(m.imageRealRows) != 0 {
		t.Errorf("expected imageRealRows cleared on conversation switch, got %v", m.imageRealRows)
	}
}

// TestCMail_TotalUnread_ClearsWhenScrolledBackToBottom confirms the badge
// clears once the user scrolls back down themselves.
func TestCMail_TotalUnread_ClearsWhenScrolledBackToBottom(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.conversations = []model.Conversation{{ID: "c1"}}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m = m.SetFocused(true)
	m = m.SetConversationMessages("c1", manyPlainCMailMessages(10))
	m.viewport.SetYOffset(0)
	m = m.SetConversations([]model.Conversation{{ID: "c1", UnreadCount: 1}}) // mirrors the account-wide push reporting a new message
	if m.TotalUnread() == 0 {
		t.Fatal("setup: expected TotalUnread > 0 while scrolled up")
	}

	m.viewport.GotoBottom()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 12}) // drive a Update turn so the outer post-check runs

	if m.TotalUnread() != 0 {
		t.Errorf("TotalUnread() = %d, want 0 after scrolling back to the bottom", m.TotalUnread())
	}
}

// --- Last-message image visibility regression ---

// TestCMail_VisibleInlineImages_LastMessageImage_FallbackStage mirrors
// Chatrooms' equivalent regression test: with nothing posted below it, an
// image on the very last message must still be reported visible at the
// fallback-max band stage — the visibility check must use the actual
// reserved clearance for that message, not the old fixed
// inlineImageMaxRows, which over-required room that isn't there when
// there's no later message to push the viewport's bottom edge out further.
func TestCMail_VisibleInlineImages_LastMessageImage_FallbackStage(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	// Height must be tall enough to fit the image's own band but shorter
	// than the total content, so GotoBottom actually clamps "bottom" to
	// the true content end — see Chatrooms' equivalent test for why.
	// actual viewport.Height = 18 - theme.ChromeHeight(3) - header(2) - 1-row input box(3) = 10
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 18})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	msgs := manyPlainCMailMessages(5)
	msgs = append(msgs, model.Message{ID: "last", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/a.png", CreatedAt: time.Now()})
	m = m.SetConversationMessages("c1", msgs)

	slots := m.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("expected the last message's image to be visible at the fallback stage, got %d slots: %+v", len(slots), slots)
	}
}

// TestCMail_VisibleInlineImages_LastMessageImage_AfterRealRowsKnown confirms
// the same holds once SetImageRealRows shrinks the band to a real size.
func TestCMail_VisibleInlineImages_LastMessageImage_AfterRealRowsKnown(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 18})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	msgs := manyPlainCMailMessages(5)
	msgs = append(msgs, model.Message{ID: "last", From: model.User{Username: "trinity"}, ImageUrl: "https://example.com/a.png", CreatedAt: time.Now()})
	m = m.SetConversationMessages("c1", msgs)
	m = m.SetImageRealRows(cmailMsgImageKey("last"), 2)

	slots := m.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("expected the last message's image to stay visible after its band shrank, got %d slots: %+v", len(slots), slots)
	}
}

// --- view profile (see updateCMailBrowsingKey's "p" case) ---

func TestCMailBrowsing_P_EmitsShowUserProfileMsg(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, Body: "hi", CreatedAt: time.Now()},
	})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedMsgID != "m1" {
		t.Fatalf("setup: selectedMsgID = %q, want m1", m.selectedMsgID)
	}

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	sp, ok := cmd().(ShowUserProfileMsg)
	if !ok {
		t.Fatalf("expected ShowUserProfileMsg, got %T", cmd())
	}
	if sp.Username != "trinity" {
		t.Errorf("Username = %q, want trinity", sp.Username)
	}
}

func TestCMailBrowsing_P_NoSelectedMessage_IsNoop(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", nil)

	_, cmd := m.updateCMailBrowsingKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if cmd != nil {
		t.Error("expected no-op when nothing is selected")
	}
}

func TestCMailBrowsing_CtrlP_EmitsShowUserProfileMsg(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, Body: "hi", CreatedAt: time.Now()},
	})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedMsgID != "m1" {
		t.Fatalf("setup: selectedMsgID = %q, want m1", m.selectedMsgID)
	}

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	sp, ok := cmd().(ShowUserProfileMsg)
	if !ok {
		t.Fatalf("expected ShowUserProfileMsg, got %T", cmd())
	}
	if sp.Username != "trinity" {
		t.Errorf("Username = %q, want trinity", sp.Username)
	}
}

// --- view profile from the compose box, no message selected (ctrl+p) ---

func TestCMailDetail_CtrlP_ComposeFocused_EmitsShowUserProfileMsg(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	if m.selectedMsgID != "" {
		t.Fatalf("setup: expected no message selected, got %q", m.selectedMsgID)
	}

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	sp, ok := cmd().(ShowUserProfileMsg)
	if !ok {
		t.Fatalf("expected ShowUserProfileMsg, got %T", cmd())
	}
	if sp.Username != "trinity" {
		t.Errorf("Username = %q, want trinity", sp.Username)
	}
}

// --- view profile from the conversation list (p/ctrl+p) ---

func TestCMailList_P_EmitsShowUserProfileMsg(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}},
	})

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	sp, ok := cmd().(ShowUserProfileMsg)
	if !ok {
		t.Fatalf("expected ShowUserProfileMsg, got %T", cmd())
	}
	if sp.Username != "trinity" {
		t.Errorf("Username = %q, want trinity", sp.Username)
	}
}

func TestCMailList_CtrlP_EmitsShowUserProfileMsg(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}},
	})

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	sp, ok := cmd().(ShowUserProfileMsg)
	if !ok {
		t.Fatalf("expected ShowUserProfileMsg, got %T", cmd())
	}
	if sp.Username != "trinity" {
		t.Errorf("Username = %q, want trinity", sp.Username)
	}
}

func TestCMailList_P_NoConversations_IsNoop(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if cmd != nil {
		t.Error("expected no-op with no conversations")
	}
}

// --- deleted-account participants (v0.8.10 otherUser.deleted) ---

func TestCMailList_P_DeletedOtherUser_IsNoop(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity", Deleted: true}}},
	})

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if cmd != nil {
		t.Error("expected no-op for a deleted-account participant")
	}
}

func TestCMailDetail_CtrlP_DeletedOtherUser_IsNoop(t *testing.T) {
	client := api.NewMockClient()
	conv := model.Conversation{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity", Deleted: true}}}
	m := NewCMailModel("neo", "", client)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	m.activeConvID = "c1"
	m.activeConv = &conv
	m.mode = cmailModeDetail
	m.input.Focus()

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	if cmd != nil {
		t.Error("expected no-op for a deleted-account participant")
	}
}

func TestCMail_OtherProfileFetchTarget_DeletedOtherUser_ReturnsEmpty(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	conv := model.Conversation{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity", Deleted: true}}}

	if got := m.OtherProfileFetchTarget(conv); got != "" {
		t.Errorf("OtherProfileFetchTarget() = %q, want empty for a deleted account", got)
	}
}

func TestCMail_RenderConvCards_DeletedOtherUser_ShowsMarker(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = m.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity", Deleted: true}}},
	})

	if got := m.renderConvCards(); !strings.Contains(got, "(deleted)") {
		t.Errorf("renderConvCards() = %q, want it to contain \"(deleted)\"", got)
	}
}

func TestCMail_RenderConvCards_MultiLinePreviewStaysOneLine(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = m.SetConversations([]model.Conversation{{
		ID:           "c1",
		Participants: []model.User{{Username: "neo"}, {Username: "trinity"}},
		Messages:     []model.Message{{ID: "m1", Body: "line one\nline two"}},
	}})

	if got := m.renderConvCards(); !strings.Contains(got, "line one line two") {
		t.Errorf("renderConvCards() = %q, want the preview joined onto one line", got)
	}
}

// --- copy message text (see updateCMailBrowsingKey's "y" case) ---

func TestCMailBrowsing_Y_EmitsCopyMessageTextMsg(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "trinity"}, Body: "hi there", CreatedAt: time.Now()},
	})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedMsgID != "m1" {
		t.Fatalf("setup: selectedMsgID = %q, want m1", m.selectedMsgID)
	}

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	cp, ok := cmd().(CopyMessageTextMsg)
	if !ok {
		t.Fatalf("expected CopyMessageTextMsg, got %T", cmd())
	}
	if cp.Text != "hi there" {
		t.Errorf("Text = %q, want %q", cp.Text, "hi there")
	}
}

func TestCMailBrowsing_Y_NoSelectedMessage_IsNoop(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", nil)

	_, cmd := m.updateCMailBrowsingKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if cmd != nil {
		t.Error("expected no-op when nothing is selected")
	}
}

// TestCMailModel_SetComposeValueMsg_ReplacesInput mirrors the same check in
// chatrooms_test.go — see its doc comment.
func TestCMailModel_SetComposeValueMsg_ReplacesInput(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("some typed text")

	m, _ = m.Update(SetComposeValueMsg{Value: "/gif https://example.com/pic.gif"})

	if got := m.input.Value(); got != "/gif https://example.com/pic.gif" {
		t.Errorf("input.Value() = %q, want the replaced /gif command", got)
	}
}

// --- keyword alert detection on live DM messages ---

func TestDMReceived_EmitsKeywordMatch(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.keywordAlerts = []string{"cyberdeck"}

	_, cmd := m.Update(dmReceivedMsg{msg: model.Message{
		From: model.User{Username: "trinity"},
		Body: "check out this cyberdeck build",
	}})

	var found bool
	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			found = true
			if km.Keyword != "cyberdeck" || km.From != "trinity" || km.ConvID != "c1" {
				t.Errorf("DMKeywordMsg = %+v, unexpected fields", km)
			}
		}
	}
	if !found {
		t.Error("expected a DMKeywordMsg for a keyword match")
	}
}

func TestDMReceived_NoKeywordMatch_WhenNoKeywordConfigured(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")

	_, cmd := m.Update(dmReceivedMsg{msg: model.Message{
		From: model.User{Username: "trinity"},
		Body: "check out this cyberdeck build",
	}})

	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			t.Errorf("expected no keyword match with an empty keyword list, got %+v", km)
		}
	}
}

func TestDMReceived_NoKeywordMatch_FromSelf(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.keywordAlerts = []string{"cyberdeck"}

	_, cmd := m.Update(dmReceivedMsg{msg: model.Message{
		From: model.User{Username: "Neo"}, // case variant of the current user
		Body: "check out this cyberdeck build",
	}})

	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			t.Errorf("expected no self-notification for own keyword match, got %+v", km)
		}
	}
}

// --- keyword alert detection on the account-wide conversation-list stream ---

func keywordConv(id, lastMessage string, at time.Time) model.Conversation {
	return model.Conversation{
		ID:            id,
		Participants:  []model.User{{Username: "neo"}, {Username: "trinity"}},
		LastMessage:   lastMessage,
		LastMessageAt: at,
	}
}

func TestUserConvsReceived_FirstEventSeedsBaseline_NoAlert(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.keywordAlerts = []string{"cyberdeck"}

	_, cmd := m.Update(userConvsReceivedMsg{convs: []model.Conversation{
		keywordConv("c1", "check this cyberdeck", time.Now()),
	}})

	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			t.Errorf("expected no alert on the first (baseline) event, got %+v", km)
		}
	}
}

func TestUserConvsReceived_EmitsKeywordMatch_OnNewerMessage(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.keywordAlerts = []string{"cyberdeck"}
	base := time.Now()

	m, _ = m.Update(userConvsReceivedMsg{convs: []model.Conversation{keywordConv("c1", "hello", base)}})

	_, cmd := m.Update(userConvsReceivedMsg{convs: []model.Conversation{
		keywordConv("c1", "check this cyberdeck", base.Add(time.Minute)),
	}})

	var found bool
	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			found = true
			if km.Keyword != "cyberdeck" || km.ConvID != "c1" || km.From != "trinity" {
				t.Errorf("DMKeywordMsg = %+v, unexpected fields", km)
			}
		}
	}
	if !found {
		t.Error("expected a DMKeywordMsg for a newer keyword-matching last message")
	}
}

func TestUserConvsReceived_NoAlert_WhenLastMessageAtUnchanged(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.keywordAlerts = []string{"cyberdeck"}
	base := time.Now()

	m, _ = m.Update(userConvsReceivedMsg{convs: []model.Conversation{keywordConv("c1", "hello", base)}})

	// Same LastMessageAt as the baseline — not a genuinely new message.
	_, cmd := m.Update(userConvsReceivedMsg{convs: []model.Conversation{
		keywordConv("c1", "check this cyberdeck", base),
	}})

	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			t.Errorf("expected no alert when LastMessageAt hasn't advanced, got %+v", km)
		}
	}
}

func TestUserConvsReceived_SkipsActiveConversation(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.keywordAlerts = []string{"cyberdeck"}
	m.activeConvID = "c1" // covered live by the open-conversation hook instead
	base := time.Now()

	m, _ = m.Update(userConvsReceivedMsg{convs: []model.Conversation{keywordConv("c1", "hello", base)}})

	_, cmd := m.Update(userConvsReceivedMsg{convs: []model.Conversation{
		keywordConv("c1", "check this cyberdeck", base.Add(time.Minute)),
	}})

	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			t.Errorf("expected no cross-conversation alert for the currently open conversation, got %+v", km)
		}
	}
}

// --- multi-line compose box ---

func TestCMail_NewlineKey_GrowsBoxAndShrinksViewport(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	before := m.viewport.Height

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("one")})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})

	if got := m.input.Height(); got != 2 {
		t.Errorf("input height = %d, want 2", got)
	}
	if m.viewport.Height != before-1 {
		t.Errorf("viewport height = %d, want %d", m.viewport.Height, before-1)
	}
}

func TestCMail_Enter_SendsMultiLineBodyAndResetsBox(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	before := m.viewport.Height
	m.input.SetValue("one\n\n\ntwo\n")

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("expected a send command")
	}
	send, ok := cmd().(SendCMailMsg)
	if !ok || send.Body != "one\n\ntwo" {
		t.Errorf("sent %#v, want SendCMailMsg with body %q", send, "one\n\ntwo")
	}
	if m.input.Height() != 1 || m.viewport.Height != before {
		t.Errorf("after send: input height %d, viewport %d; want 1 and %d", m.input.Height(), m.viewport.Height, before)
	}
}

func TestCMail_Up_MovesCursorBeforeEnteringBrowsing(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", manyPlainCMailMessages(3))
	m.input.SetValue("one\ntwo")

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedMsgID != "" || m.input.Line() != 0 {
		t.Fatalf("first up: selectedMsgID %q, input line %d; want no selection and line 0", m.selectedMsgID, m.input.Line())
	}

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedMsgID == "" {
		t.Error("second up from the first row should enter message browsing")
	}
}

func TestCMail_NewlineKey_AnnouncesTyping(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.input.SetValue("hi")

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})

	if !m.announcingTyping {
		t.Error("expected a newline to count as typing")
	}
}

func TestUserConvsReceived_NoKeywordMatch_OnDeletedPreview(t *testing.T) {
	m := NewCMailModel("neo", "", api.NewMockClient())
	m.keywordAlerts = []string{"deleted"}
	base := time.Now()

	m, _ = m.Update(userConvsReceivedMsg{convs: []model.Conversation{keywordConv("c1", "hello", base)}})
	_, cmd := m.Update(userConvsReceivedMsg{convs: []model.Conversation{
		keywordConv("c1", "[DELETED]", base.Add(time.Minute)),
	}})

	for _, msg := range resolveRoomMsgs(cmd) {
		if km, ok := msg.(DMKeywordMsg); ok {
			t.Errorf("unexpected DMKeywordMsg for a [DELETED] preview: %+v", km)
		}
	}
}

// --- delete own message (updateCMailBrowsingKey's "d" case) ---

func cmailBrowsingAt(t *testing.T, msgs []model.Message) CMailModel {
	t.Helper()
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", msgs)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedMsgID != msgs[len(msgs)-1].ID {
		t.Fatalf("setup: selectedMsgID = %q, want %q", m.selectedMsgID, msgs[len(msgs)-1].ID)
	}
	return m
}

func pressRune(m CMailModel, r string) (CMailModel, tea.Cmd) {
	return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(r)})
}

func TestCMailBrowsing_D_IgnoredOnOthersOrDeletedMessage(t *testing.T) {
	for name, msg := range map[string]model.Message{
		"other's":         {ID: "m1", From: model.User{Username: "trinity"}, Body: "hi", CreatedAt: time.Now()},
		"already deleted": {ID: "m1", From: model.User{Username: "neo"}, Body: "[DELETED]", Deleted: true, CreatedAt: time.Now()},
	} {
		m := cmailBrowsingAt(t, []model.Message{msg})
		m, cmd := pressRune(m, "d")
		if m.confirmingDeleteMsg || cmd != nil {
			t.Errorf("%s: d should do nothing, got confirming=%v cmd=%v", name, m.confirmingDeleteMsg, cmd != nil)
		}
	}
}

func TestCMailBrowsing_D_ConfirmYesEmitsDelete(t *testing.T) {
	m := cmailBrowsingAt(t, []model.Message{{ID: "m1", From: model.User{Username: "neo"}, Body: "oops", CreatedAt: time.Now()}})
	h := m.viewport.Height
	m, _ = pressRune(m, "d")
	if !m.confirmingDeleteMsg {
		t.Fatal("d on own message should open the confirm")
	}
	if m.viewport.Height != h-confirmBoxHeight {
		t.Errorf("viewport height = %d, want %d", m.viewport.Height, h-confirmBoxHeight)
	}
	if !strings.Contains(m.View(), "Delete this message?") {
		t.Error("confirm prompt not rendered")
	}
	if m.ComposeEmpty() {
		t.Error("ComposeEmpty must be false while confirming, so arrows don't escape to tabs")
	}

	m, cmd := pressRune(m, "y")
	if m.confirmingDeleteMsg || m.viewport.Height != h {
		t.Errorf("confirm not closed: confirming=%v height=%d", m.confirmingDeleteMsg, m.viewport.Height)
	}
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	got, ok := cmd().(DeleteCMailMessageMsg)
	if !ok || got.ConversationID != "c1" || got.MessageID != "m1" {
		t.Errorf("cmd() = %+v, want DeleteCMailMessageMsg{c1, m1}", got)
	}
}

func TestCMailBrowsing_D_ConfirmNoOrEscCancels(t *testing.T) {
	for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("n")}, {Type: tea.KeyEsc}} {
		m := cmailBrowsingAt(t, []model.Message{{ID: "m1", From: model.User{Username: "neo"}, Body: "oops", CreatedAt: time.Now()}})
		m, _ = pressRune(m, "d")
		m, cmd := m.Update(key)
		if m.confirmingDeleteMsg || cmd != nil {
			t.Errorf("%s: expected cancel with no cmd, got confirming=%v cmd=%v", key, m.confirmingDeleteMsg, cmd != nil)
		}
		if m.selectedMsgID != "m1" {
			t.Errorf("%s: selection lost on cancel: %q", key, m.selectedMsgID)
		}
	}
}

func TestCMail_ApplyMessageDeleted_StripsMessage(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", []model.Message{
		{ID: "m1", From: model.User{Username: "neo"}, Body: "pic", ImageUrl: "https://example.com/a.png", Style: []string{"rainbow"}, IsAction: true, CreatedAt: time.Now()},
	})
	m = m.ApplyMessageDeleted("c1", "m1")
	got := m.activeConv.Messages[0]
	if !got.Deleted || got.Body != "[DELETED]" || got.ImageUrl != "" || got.Style != nil || got.IsAction || got.From.Username != "neo" {
		t.Errorf("message after delete = %+v", got)
	}
}

func TestCMail_ApplyMessageDeleted_OtherConversationIsNoOp(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m = m.SetConversationMessages("c1", []model.Message{{ID: "m1", From: model.User{Username: "neo"}, Body: "keep", CreatedAt: time.Now()}})
	m = m.ApplyMessageDeleted("c2", "m1")
	if m.activeConv.Messages[0].Deleted {
		t.Error("delete for another conversation must not touch the open one")
	}
}

// TestCMail_DMReceived_DeletePatchMergesNotAppends: a live delete patch is
// {ID, Deleted} only; it must tombstone the loaded message, not add a blank
// one, and must not run keyword alerts.
func TestCMail_DMReceived_DeletePatchMergesNotAppends(t *testing.T) {
	m := cmailInConversation(api.NewMockClient(), "c1")
	m.keywordAlerts = []string{"deleted"}
	m = m.SetConversationMessages("c1", []model.Message{{ID: "m1", From: model.User{Username: "trinity"}, Body: "hi", CreatedAt: time.Now()}})

	m, cmd := m.Update(dmReceivedMsg{msg: model.Message{ID: "m1", Deleted: true}})
	if len(m.activeConv.Messages) != 1 {
		t.Fatalf("len(Messages) = %d, want 1 (patch must not append)", len(m.activeConv.Messages))
	}
	if got := m.activeConv.Messages[0]; !got.Deleted || got.From.Username != "trinity" {
		t.Errorf("message after patch = %+v, want tombstone keeping sender", got)
	}
	for _, msg := range resolveRoomMsgs(cmd) {
		if _, ok := msg.(DMKeywordMsg); ok {
			t.Error("delete patch must not trigger a keyword alert")
		}
	}

	m, _ = m.Update(dmReceivedMsg{msg: model.Message{ID: "unknown", Deleted: true}})
	if len(m.activeConv.Messages) != 1 {
		t.Errorf("patch for an unloaded message must be ignored, got %d messages", len(m.activeConv.Messages))
	}
}

func TestCMailBrowsing_D_ConfirmClosedWhenConversationSwitches(t *testing.T) {
	m := cmailBrowsingAt(t, []model.Message{{ID: "m1", From: model.User{Username: "neo"}, Body: "oops", CreatedAt: time.Now()}})
	m, _ = pressRune(m, "d")
	h := m.viewport.Height
	m = m.SetActiveConversation(model.Conversation{ID: "c2", Participants: []model.User{{Username: "neo"}, {Username: "morpheus"}}})
	if m.confirmingDeleteMsg {
		t.Error("confirm must close when the conversation changes")
	}
	if m.viewport.Height != h+confirmBoxHeight {
		t.Errorf("viewport height = %d, want %d", m.viewport.Height, h+confirmBoxHeight)
	}
}
