package screens

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/ragnar/cyber-tui/internal/model"
)

// initNotifs creates a ready NotificationsModel with the given notifications loaded.
func initNotifs(notifs []model.Notification) NotificationsModel {
	m := NewNotificationsModel()
	// Initialise viewport via WindowSizeMsg.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = m.SetNotifs(notifs, "")
	return m
}

func makeNotif(id, typ, targetID string, read bool) model.Notification {
	return model.Notification{
		ID:        id,
		Type:      typ,
		Read:      read,
		CreatedAt: time.Now(),
		Actor:     model.NotificationActor{ID: "u1", Username: "testuser"},
		TargetID:  targetID,
	}
}

// runKey sends a single key to the model and returns the updated model + resolved message.
func runKey(m NotificationsModel, key string) (NotificationsModel, tea.Msg) {
	var msg tea.KeyMsg
	switch key {
	case "enter", "\r":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
	m2, cmd := m.Update(msg)
	if cmd == nil {
		return m2, nil
	}
	return m2, cmd()
}

// runKeyAll sends a single key and returns all resolved messages (handles tea.Batch).
func runKeyAll(m NotificationsModel, key string) (NotificationsModel, []tea.Msg) {
	m2, first := runKey(m, key)
	if first == nil {
		return m2, nil
	}
	if batch, ok := first.(tea.BatchMsg); ok {
		var msgs []tea.Msg
		for _, cmd := range batch {
			if cmd != nil {
				msgs = append(msgs, cmd())
			}
		}
		return m2, msgs
	}
	return m2, []tea.Msg{first}
}

// --- navigation ---

func TestNotifs_CursorDown_Increments(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false), makeNotif("n2", "poke", "", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "j")
	if m2.selectedIndex != 1 {
		t.Errorf("expected selectedIndex 1, got %d", m2.selectedIndex)
	}
}

func TestNotifs_CursorUp_AtTop_EmitsRefreshMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "k")
	_, ok := msg.(RefreshNotifsMsg)
	if !ok {
		t.Fatalf("expected RefreshNotifsMsg when pressing k at index 0, got %T", msg)
	}
}

func TestNotifs_CursorUp_AtTop_SetsRefreshing(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "k")
	if !m2.refreshing {
		t.Error("expected refreshing to be true after k at index 0")
	}
}

func TestNotifs_CursorUp_NotAtTop_Decrements(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false), makeNotif("n2", "poke", "", false)}
	m := initNotifs(notifs)
	m.selectedIndex = 1
	m2, _ := runKey(m, "k")
	if m2.selectedIndex != 0 {
		t.Errorf("expected selectedIndex 0, got %d", m2.selectedIndex)
	}
}

func TestNotifs_CursorDown_AtBottom_EmitsLoadMore(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m.nextCursor = "cursor-abc"
	m.exhausted = false
	_, msg := runKey(m, "j")
	lm, ok := msg.(LoadMoreNotifsMsg)
	if !ok {
		t.Fatalf("expected LoadMoreNotifsMsg, got %T", msg)
	}
	if lm.Cursor != "cursor-abc" {
		t.Errorf("expected cursor cursor-abc, got %s", lm.Cursor)
	}
}

func TestNotifs_CursorDown_Exhausted_NoCmd(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m.exhausted = true
	_, msg := runKey(m, "j")
	if msg != nil {
		t.Errorf("expected nil cmd when exhausted, got %T", msg)
	}
}

// --- mark read ---

func TestNotifs_MarkRead_EmitsMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "m")
	mr, ok := msg.(MarkNotifReadMsg)
	if !ok {
		t.Fatalf("expected MarkNotifReadMsg, got %T", msg)
	}
	if mr.ID != "n1" {
		t.Errorf("expected ID n1, got %s", mr.ID)
	}
}

func TestNotifs_MarkRead_OptimisticUpdate(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "m")
	if !m2.notifs[0].Read {
		t.Error("expected notifs[0].Read to be true after 'm'")
	}
}

func TestNotifs_MarkAllRead_EmitsMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false), makeNotif("n2", "poke", "", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "M")
	_, ok := msg.(MarkAllNotifsReadMsg)
	if !ok {
		t.Fatalf("expected MarkAllNotifsReadMsg, got %T", msg)
	}
}

func TestNotifs_MarkAllRead_OptimisticUpdate(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false), makeNotif("n2", "poke", "", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "M")
	for i, n := range m2.notifs {
		if !n.Read {
			t.Errorf("expected notifs[%d].Read to be true after 'M'", i)
		}
	}
}

// --- local (client-synthesized) mentions ---

func TestNotifs_AddLocalMention_InsertsAtTopWhenNewest(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)

	local := makeNotif("local-mention-m1", "chat_mention", "", false) // created after n1, so it's newer
	m = m.AddLocalMention(local)

	if len(m.notifs) != 2 || m.notifs[0].ID != "local-mention-m1" {
		t.Fatalf("expected the newer local mention at the top, got %+v", m.notifs)
	}
}

func TestNotifs_AddLocalMention_InsertsByTime_NotAlwaysAtTop(t *testing.T) {
	now := time.Now()
	newer := makeNotif("n-newer", "reply", "p1", false)
	newer.CreatedAt = now
	m := initNotifs([]model.Notification{newer})

	local := makeNotif("local-mention-m1", "chat_mention", "", false)
	local.CreatedAt = now.Add(-time.Hour) // older than the already-listed server notification
	m = m.AddLocalMention(local)

	if len(m.notifs) != 2 || m.notifs[0].ID != "n-newer" || m.notifs[1].ID != "local-mention-m1" {
		t.Fatalf("expected the local mention to sort below the newer server notification, got %+v", m.notifs)
	}
}

func TestNotifs_AddLocalMention_UnreadSurvivesSetNotifs(t *testing.T) {
	m := initNotifs(nil)
	m = m.AddLocalMention(makeNotif("local-mention-m1", "chat_mention", "", false))

	// A fresh server reload that knows nothing about the local mention.
	m = m.SetNotifs([]model.Notification{makeNotif("n1", "reply", "p1", false)}, "")

	if len(m.notifs) != 2 {
		t.Fatalf("expected the unread local mention to survive SetNotifs, got %+v", m.notifs)
	}
	var found bool
	for _, n := range m.notifs {
		found = found || n.ID == "local-mention-m1"
	}
	if !found {
		t.Errorf("expected local-mention-m1 to still be present, got %+v", m.notifs)
	}
}

func TestNotifs_SetNotifs_OrdersLocalMentionsByTime(t *testing.T) {
	now := time.Now()
	m := initNotifs(nil)

	// The local mention was created a while ago and is still unread.
	old := makeNotif("local-mention-old", "chat_mention", "", false)
	old.CreatedAt = now.Add(-time.Hour)
	m = m.AddLocalMention(old)

	// A server reload brings in a genuinely newer notification, plus an
	// older one — the local mention must sort between them by time, not
	// stay pinned at the top just because it's client-only.
	newer := makeNotif("n-newer", "reply", "p1", false)
	newer.CreatedAt = now
	older := makeNotif("n-older", "reply", "p2", false)
	older.CreatedAt = now.Add(-2 * time.Hour)
	m = m.SetNotifs([]model.Notification{newer, older}, "")

	want := []string{"n-newer", "local-mention-old", "n-older"}
	if len(m.notifs) != len(want) {
		t.Fatalf("notifs = %+v, want %d entries", m.notifs, len(want))
	}
	for i, id := range want {
		if m.notifs[i].ID != id {
			t.Errorf("notifs[%d].ID = %q, want %q, got order %+v", i, m.notifs[i].ID, id, m.notifs)
		}
	}
}

// survivesRead returns the entry with the given ID after a SetNotifs reload,
// or nil if it was dropped.
func survivesRead(m NotificationsModel, id string) *model.Notification {
	m = m.SetNotifs([]model.Notification{makeNotif("n1", "reply", "p1", false)}, "")
	for i := range m.notifs {
		if m.notifs[i].ID == id {
			return &m.notifs[i]
		}
	}
	return nil
}

func TestNotifs_AddLocalMention_ReadSurvivesSetNotifs(t *testing.T) {
	m := initNotifs(nil)
	m = m.AddLocalMention(makeNotif("local-mention-m1", "chat_mention", "", true)) // already read (viewed live)

	if len(m.notifs) != 1 || m.notifs[0].ID != "local-mention-m1" {
		t.Fatalf("expected the read local mention to be visible immediately, got %+v", m.notifs)
	}
	n := survivesRead(m, "local-mention-m1")
	if n == nil || !n.Read {
		t.Errorf("expected the already-read local mention to survive a reload as read, got %+v", n)
	}
}

func TestNotifs_MarkRead_LocalMentionSurvivesSetNotifsAsRead(t *testing.T) {
	m := initNotifs(nil)
	m = m.AddLocalMention(makeNotif("local-keyword-m1", "keyword_match", "", false))
	m = m.MarkRead("local-keyword-m1")

	n := survivesRead(m, "local-keyword-m1")
	if n == nil || !n.Read {
		t.Errorf("expected a marked-read local entry to survive a reload as read, got %+v", n)
	}
}

func TestNotifs_MarkAllRead_LocalMentionsSurviveSetNotifsAsRead(t *testing.T) {
	m := initNotifs(nil)
	m = m.AddLocalMention(makeNotif("local-mention-m1", "chat_mention", "", false))
	m = m.MarkAllRead()

	n := survivesRead(m, "local-mention-m1")
	if n == nil || !n.Read {
		t.Errorf("expected MarkAllRead'd local entry to survive a reload as read, got %+v", n)
	}
}

func TestNotifs_LocalUnreadCount(t *testing.T) {
	m := initNotifs(nil)
	if m.LocalUnreadCount() != 0 {
		t.Fatalf("expected 0 with none added, got %d", m.LocalUnreadCount())
	}

	m = m.AddLocalMention(makeNotif("local-mention-m1", "chat_mention", "", false))
	if m.LocalUnreadCount() != 1 {
		t.Errorf("expected 1 after adding an unread mention, got %d", m.LocalUnreadCount())
	}

	m = m.AddLocalMention(makeNotif("local-mention-m2", "chat_mention", "", true)) // already read
	if m.LocalUnreadCount() != 1 {
		t.Errorf("expected an already-read mention not to count, got %d", m.LocalUnreadCount())
	}

	m = m.MarkRead("local-mention-m1")
	if m.LocalUnreadCount() != 0 {
		t.Errorf("expected 0 after marking the unread one read, got %d", m.LocalUnreadCount())
	}

	m = m.AddLocalMention(makeNotif("local-mention-m3", "chat_mention", "", false))
	m = m.MarkAllRead()
	if m.LocalUnreadCount() != 0 {
		t.Errorf("expected 0 after MarkAllRead, got %d", m.LocalUnreadCount())
	}
}

// --- jump to post ---

func TestNotifs_Enter_Reply_EmitsShowPost(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "enter")
	sp, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
	if sp.PostID != "p1" {
		t.Errorf("expected PostID p1, got %s", sp.PostID)
	}
}

func TestNotifs_Enter_ShowPostMsg_HasNotifID(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "enter")
	sp, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
	if sp.NotifID != "n1" {
		t.Errorf("expected NotifID n1, got %s", sp.NotifID)
	}
}

func TestNotifs_Enter_ShowPostMsg_HasReplyID(t *testing.T) {
	notif := model.Notification{
		ID: "n1", Type: "reply", Read: false,
		CreatedAt: time.Now(),
		Actor:     model.NotificationActor{ID: "u1", Username: "testuser"},
		TargetID:  "p1",
		ReplyID:   "r99",
	}
	m := initNotifs([]model.Notification{notif})
	_, msg := runKey(m, "enter")
	sp, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
	if sp.ReplyID != "r99" {
		t.Errorf("expected ReplyID r99, got %s", sp.ReplyID)
	}
}

func TestNotifs_Enter_AutoMarksRead(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "enter")
	if !m2.notifs[0].Read {
		t.Error("expected notification to be marked read optimistically on enter")
	}
}

func TestNotifs_Enter_LastUnread_ClampsAndHighlights(t *testing.T) {
	// Bug: when the last unread item is entered, MarkRead used to call refreshContent()
	// before clamping selectedIndex, leaving the viewport with no highlighted item.
	notifs := []model.Notification{
		makeNotif("n1", "reply", "p1", false),
		makeNotif("n2", "reply", "p2", false),
		makeNotif("n3", "reply", "p3", false),
	}
	m := initNotifs(notifs)
	// Navigate to last item (index 2).
	m, _ = runKey(m, "j")
	m, _ = runKey(m, "j")
	if m.selectedIndex != 2 {
		t.Fatalf("expected selectedIndex 2, got %d", m.selectedIndex)
	}
	// Enter: marks n3 read, navigates away; unread list now has 2 items (indices 0-1).
	m2, _ := runKey(m, "enter")
	if m2.selectedIndex != 1 {
		t.Errorf("expected selectedIndex clamped to 1, got %d", m2.selectedIndex)
	}
	// The viewport content must contain a highlighted item (rounded-border corner ╭).
	if !strings.Contains(m2.View(), "╭") {
		t.Error("expected viewport content to contain a highlighted item after clamp")
	}
}

func TestNotifs_Enter_Mention_EmitsShowPost(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "mention", "p2", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "enter")
	_, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
}

func TestNotifs_Enter_Poke_EmitsShowUserProfileMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "poke", "", false)}
	m := initNotifs(notifs)
	m2, msgs := runKeyAll(m, "enter")
	var gotProfile bool
	var gotMarkRead bool
	for _, msg := range msgs {
		switch msg.(type) {
		case ShowUserProfileMsg:
			gotProfile = true
		case MarkNotifReadMsg:
			gotMarkRead = true
		}
	}
	if !gotProfile {
		t.Error("expected ShowUserProfileMsg for poke enter")
	}
	if !gotMarkRead {
		t.Error("expected MarkNotifReadMsg for poke enter")
	}
	if m2.notifs[0].Read != true {
		t.Error("poke notification should be marked read optimistically")
	}
}

func TestNotifs_Enter_NewFollower_EmitsShowUserProfileMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "new_follower", "", false)}
	m := initNotifs(notifs)
	m2, msgs := runKeyAll(m, "enter")
	var gotProfile bool
	var gotMarkRead bool
	for _, msg := range msgs {
		switch msg.(type) {
		case ShowUserProfileMsg:
			gotProfile = true
		case MarkNotifReadMsg:
			gotMarkRead = true
		}
	}
	if !gotProfile {
		t.Error("expected ShowUserProfileMsg for new_follower enter")
	}
	if !gotMarkRead {
		t.Error("expected MarkNotifReadMsg for new_follower enter")
	}
	if m2.notifs[0].Read != true {
		t.Error("new_follower notification should be marked read optimistically")
	}
}

func TestNotifs_Enter_EmptyTargetID_IsNoop(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "mention", "", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "enter")
	if msg != nil {
		t.Errorf("expected nil when TargetID is empty, got %T", msg)
	}
}

// --- view profile ---

func TestNotifs_P_EmitsShowUserProfileMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "p")
	sp, ok := msg.(ShowUserProfileMsg)
	if !ok {
		t.Fatalf("expected ShowUserProfileMsg, got %T", msg)
	}
	if sp.Username != "testuser" {
		t.Errorf("expected Username testuser, got %s", sp.Username)
	}
}

func TestNotifs_P_EmptyList_IsNoop(t *testing.T) {
	m := initNotifs(nil)
	_, msg := runKey(m, "p")
	if msg != nil {
		t.Errorf("expected nil when no notifications, got %T", msg)
	}
}

// --- notifSummary ---

func TestNotifSummary_ThreadReply_WithAuthor(t *testing.T) {
	n := model.Notification{Type: "thread_reply", ThreadAuthorUsername: "synthetic-user"}
	result := notifSummary(n, time.UTC)
	if result != "replied in @synthetic-user's thread." {
		t.Errorf("unexpected summary: %q", result)
	}
}

func TestNotifSummary_ThreadReply_NoAuthor(t *testing.T) {
	n := model.Notification{Type: "thread_reply"}
	result := notifSummary(n, time.UTC)
	if result != "replied in a thread you're following." {
		t.Errorf("unexpected summary: %q", result)
	}
}

// --- guild clause: post/reply notifications include "in #<guild>" verbatim ---

func TestNotifSummary_Reply_WithGuild(t *testing.T) {
	n := model.Notification{Type: "reply", GuildName: "technica"}
	if got := notifSummary(n, time.UTC); got != "replied to your post in #technica." {
		t.Errorf("unexpected summary: %q", got)
	}
}

// The server sends guildSlug (not guildName) for guild replies; it must drive the clause.
func TestNotifSummary_Reply_WithGuildSlug(t *testing.T) {
	n := model.Notification{Type: "reply", GuildSlug: "chooms"}
	if got := notifSummary(n, time.UTC); got != "replied to your post in #chooms." {
		t.Errorf("unexpected summary: %q", got)
	}
}

// When both are present the slug (the stable lowercase handle) wins.
func TestNotifSummary_GuildSlug_PreferredOverName(t *testing.T) {
	n := model.Notification{Type: "reply", GuildName: "CHOOMS", GuildSlug: "chooms"}
	if got := notifSummary(n, time.UTC); got != "replied to your post in #chooms." {
		t.Errorf("expected slug to win, got: %q", got)
	}
}

func TestNotifSummary_ThreadReply_WithGuild(t *testing.T) {
	n := model.Notification{Type: "thread_reply", ThreadAuthorUsername: "synthetic-user", GuildName: "technica"}
	if got := notifSummary(n, time.UTC); got != "replied in @synthetic-user's thread in #technica." {
		t.Errorf("unexpected summary: %q", got)
	}
}

func TestNotifSummary_NewPost_WithGuild_PreservesCasing(t *testing.T) {
	// Guild names keep their own casing; only a leading # is added.
	n := model.Notification{Type: "new_post_following", GuildName: "CHOOMS"}
	if got := notifSummary(n, time.UTC); got != "published something in #CHOOMS." {
		t.Errorf("unexpected summary: %q", got)
	}
}

func TestNotifSummary_Reply_NoGuild_Unchanged(t *testing.T) {
	n := model.Notification{Type: "reply"}
	if got := notifSummary(n, time.UTC); got != "replied to your post." {
		t.Errorf("non-guild reply must be unchanged, got %q", got)
	}
}

func TestNotifSummary_Mention_NoGuildClause(t *testing.T) {
	// *_mention types are intentionally excluded from the guild clause.
	n := model.Notification{Type: "post_mention", GuildName: "technica"}
	if got := notifSummary(n, time.UTC); got != "mentioned you in a post." {
		t.Errorf("mention should not get a guild clause, got %q", got)
	}
}

// --- notifIcon ---

func TestNotifIcon_Reply_Unread(t *testing.T) {
	n := model.Notification{Type: "reply", Read: false}
	icon := notifIcon(n)
	if !strings.Contains(icon, "↩") {
		t.Errorf("expected ↩ in icon, got %q", icon)
	}
}

func TestNotifIcon_Bookmark_Read(t *testing.T) {
	n := model.Notification{Type: "bookmark", Read: true}
	icon := notifIcon(n)
	if !strings.Contains(icon, "♥") {
		t.Errorf("expected ♥ in icon, got %q", icon)
	}
}

func TestNotifIcon_NewFollower(t *testing.T) {
	n := model.Notification{Type: "new_follower", Read: false}
	icon := notifIcon(n)
	if !strings.Contains(icon, "+") {
		t.Errorf("expected + in icon, got %q", icon)
	}
}

func TestNotifSummary_ReplyMention(t *testing.T) {
	n := model.Notification{Type: "reply_mention"}
	result := notifSummary(n, time.UTC)
	if result != "mentioned you in a reply." {
		t.Errorf("expected 'mentioned you in a reply.', got %q", result)
	}
}

func TestNotifIcon_ReplyMention(t *testing.T) {
	n := model.Notification{Type: "reply_mention", Read: false}
	icon := notifIcon(n)
	if !strings.Contains(icon, "@") {
		t.Errorf("expected @ in icon, got %q", icon)
	}
}

func TestNotifs_Enter_ReplyMention_EmitsShowPost(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply_mention", "p2", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "enter")
	_, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
}

func TestNotifs_Enter_GuildNewThread_EmitsShowPost(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "guild_new_thread", "p1", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "enter")
	sp, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
	if sp.PostID != "p1" {
		t.Errorf("expected PostID p1, got %s", sp.PostID)
	}
}

func TestNotifSummary_GuildNewThread_WithName(t *testing.T) {
	n := model.Notification{Type: "guild_new_thread", GuildName: "technica"}
	result := notifSummary(n, time.UTC)
	if result != "posted a new thread in #technica." {
		t.Errorf("unexpected summary: %q", result)
	}
}

func TestNotifSummary_GuildNewThread_NoName(t *testing.T) {
	n := model.Notification{Type: "guild_new_thread"}
	result := notifSummary(n, time.UTC)
	if result != "posted a new thread." {
		t.Errorf("unexpected summary: %q", result)
	}
}

func TestNotifIcon_GuildNewThread(t *testing.T) {
	n := model.Notification{Type: "guild_new_thread", Read: false}
	icon := notifIcon(n)
	if !strings.Contains(icon, "#") {
		t.Errorf("expected # in icon, got %q", icon)
	}
}

func TestNotifSummary_Unfollowed(t *testing.T) {
	n := model.Notification{Type: "unfollowed"}
	if notifSummary(n, time.UTC) != "unfollowed you." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifIcon_Unfollowed(t *testing.T) {
	n := model.Notification{Type: "unfollowed", Read: false}
	if !strings.Contains(notifIcon(n), "☹") {
		t.Errorf("expected ☹ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_PostMention(t *testing.T) {
	n := model.Notification{Type: "post_mention"}
	if notifSummary(n, time.UTC) != "mentioned you in a post." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifIcon_PostMention(t *testing.T) {
	n := model.Notification{Type: "post_mention", Read: false}
	if !strings.Contains(notifIcon(n), "@") {
		t.Errorf("expected @ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_ChatMention(t *testing.T) {
	n := model.Notification{Type: "chat_mention"}
	if notifSummary(n, time.UTC) != "mentioned you in chat." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifSummary_ChatMention_WithRoomName(t *testing.T) {
	n := model.Notification{Type: "chat_mention", RoomName: "The Sprawl", RoomSlug: "cyberspace"}
	if got, want := notifSummary(n, time.UTC), "mentioned you in #The Sprawl."; got != want {
		t.Errorf("summary mismatch: got %q, want %q", got, want)
	}
}

func TestNotifSummary_ChatMention_RoomSlugFallback(t *testing.T) {
	n := model.Notification{Type: "chat_mention", RoomSlug: "cyberspace"}
	if got, want := notifSummary(n, time.UTC), "mentioned you in #cyberspace."; got != want {
		t.Errorf("summary mismatch: got %q, want %q", got, want)
	}
}

func TestNotifIcon_ChatMention(t *testing.T) {
	n := model.Notification{Type: "chat_mention", Read: false}
	if !strings.Contains(notifIcon(n), "»") {
		t.Errorf("expected » in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_DmMessage(t *testing.T) {
	n := model.Notification{Type: "dm_message"}
	if notifSummary(n, time.UTC) != "sent you a message." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifIcon_DmMessage(t *testing.T) {
	n := model.Notification{Type: "dm_message", Read: false}
	if !strings.Contains(notifIcon(n), "✉") {
		t.Errorf("expected ✉ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_SupporterGranted(t *testing.T) {
	n := model.Notification{Type: "supporter_granted"}
	if notifSummary(n, time.UTC) != "granted you Supporter status." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifSummary_SupporterRemoved(t *testing.T) {
	n := model.Notification{Type: "supporter_removed"}
	if notifSummary(n, time.UTC) != "removed your Supporter status." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifIcon_Supporter(t *testing.T) {
	n := model.Notification{Type: "supporter_granted", Read: false}
	if !strings.Contains(notifIcon(n), "$") {
		t.Errorf("expected $ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_HackerGranted(t *testing.T) {
	n := model.Notification{Type: "hacker_granted"}
	if notifSummary(n, time.UTC) != "granted you Hacker status." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifSummary_HackerRemoved(t *testing.T) {
	n := model.Notification{Type: "hacker_removed"}
	if notifSummary(n, time.UTC) != "removed your Hacker status." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifIcon_Hacker(t *testing.T) {
	n := model.Notification{Type: "hacker_granted", Read: false}
	if !strings.Contains(notifIcon(n), "^") {
		t.Errorf("expected ^ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_ImagePermissionGranted(t *testing.T) {
	n := model.Notification{Type: "image_permission_granted"}
	if notifSummary(n, time.UTC) != "granted you image permissions." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifSummary_ImagePermissionRemoved(t *testing.T) {
	n := model.Notification{Type: "image_permission_removed"}
	if notifSummary(n, time.UTC) != "removed your image permissions." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifSummary_AttachmentPermissionGranted(t *testing.T) {
	n := model.Notification{Type: "attachment_permission_granted"}
	if notifSummary(n, time.UTC) != "granted you attachment permissions." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifSummary_AttachmentPermissionRemoved(t *testing.T) {
	n := model.Notification{Type: "attachment_permission_removed"}
	if notifSummary(n, time.UTC) != "removed your attachment permissions." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifIcon_Permission(t *testing.T) {
	n := model.Notification{Type: "image_permission_granted", Read: false}
	if !strings.Contains(notifIcon(n), "%") {
		t.Errorf("expected %% in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_SystemBan(t *testing.T) {
	n := model.Notification{Type: "system_ban"}
	if notifSummary(n, time.UTC) != "your account has been banned." {
		t.Errorf("unexpected summary: %q", notifSummary(n, time.UTC))
	}
}

func TestNotifIcon_SystemBan(t *testing.T) {
	n := model.Notification{Type: "system_ban", Read: false}
	if !strings.Contains(notifIcon(n), "☠") {
		t.Errorf("expected ☠ in icon, got %q", notifIcon(n))
	}
}

func TestNotifs_Enter_Unfollowed_EmitsShowUserProfileMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "unfollowed", "", false)}
	m := initNotifs(notifs)
	_, msgs := runKeyAll(m, "enter")
	var gotProfile bool
	for _, msg := range msgs {
		if _, ok := msg.(ShowUserProfileMsg); ok {
			gotProfile = true
		}
	}
	if !gotProfile {
		t.Error("expected ShowUserProfileMsg for unfollowed enter")
	}
}

func TestNotifs_Enter_DmMessage_EmitsStartConversationMsg(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "dm_message", "", false)}
	m := initNotifs(notifs)
	m2, msgs := runKeyAll(m, "enter")
	var gotConv bool
	var gotMarkRead bool
	for _, msg := range msgs {
		switch sc := msg.(type) {
		case StartConversationMsg:
			gotConv = true
			if sc.Username != "testuser" {
				t.Errorf("expected StartConversationMsg for actor testuser, got %q", sc.Username)
			}
		case MarkNotifReadMsg:
			gotMarkRead = true
		}
	}
	if !gotConv {
		t.Error("expected StartConversationMsg for dm_message enter")
	}
	if !gotMarkRead {
		t.Error("expected MarkNotifReadMsg for dm_message enter")
	}
	if m2.notifs[0].Read != true {
		t.Error("dm_message notification should be marked read optimistically")
	}
}

func TestNotifs_Enter_ChatMention_EmitsOpenRoomMsg(t *testing.T) {
	notifs := []model.Notification{{
		ID:       "n1",
		Type:     "chat_mention",
		Actor:    model.NotificationActor{ID: "u1", Username: "testuser"},
		RoomSlug: "cyberspace",
	}}
	m := initNotifs(notifs)
	m2, msg := runKey(m, "enter")
	or, ok := msg.(OpenRoomMsg)
	if !ok {
		t.Fatalf("expected OpenRoomMsg, got %T", msg)
	}
	if or.RoomSlug != "cyberspace" {
		t.Errorf("expected RoomSlug 'cyberspace', got %q", or.RoomSlug)
	}
	if or.NotifID != "n1" {
		t.Errorf("expected NotifID 'n1', got %q", or.NotifID)
	}
	if m2.notifs[0].Read != true {
		t.Error("chat_mention notification should be marked read optimistically")
	}
}

func TestNotifs_Enter_PostMention_EmitsShowPost(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "post_mention", "p5", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "enter")
	sp, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
	if sp.PostID != "p5" {
		t.Errorf("expected PostID p5, got %s", sp.PostID)
	}
}

// --- unread filter ---

func TestNotifs_UnreadFilter_Toggle(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	if !m.showUnreadOnly {
		t.Fatal("expected showUnreadOnly to start true")
	}
	m2, _ := runKey(m, "u")
	if m2.showUnreadOnly {
		t.Error("expected showUnreadOnly to be false after u")
	}
	m3, _ := runKey(m2, "u")
	if !m3.showUnreadOnly {
		t.Error("expected showUnreadOnly to be true after second u")
	}
}

func TestNotifs_UnreadFilter_ToggleEmitsRefresh(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	_, msg := runKey(m, "u")
	_, ok := msg.(RefreshNotifsMsg)
	if !ok {
		t.Fatalf("expected RefreshNotifsMsg after u toggle, got %T", msg)
	}
}

func TestNotifs_UnreadFilter_ToggleClearsNotifs(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "u")
	if len(m2.notifs) != 0 {
		t.Errorf("expected notifs to be cleared after toggle, got %d", len(m2.notifs))
	}
}

func TestNotifs_ShowUnreadOnly_Accessor(t *testing.T) {
	m := NewNotificationsModel()
	if !m.ShowUnreadOnly() {
		t.Error("expected ShowUnreadOnly true by default")
	}
	m.showUnreadOnly = false
	if m.ShowUnreadOnly() {
		t.Error("expected ShowUnreadOnly false after setting field")
	}
}

func TestNotifs_UnreadFilter_ResetsIndex(t *testing.T) {
	notifs := []model.Notification{
		makeNotif("n1", "reply", "p1", false),
		makeNotif("n2", "poke", "", false),
	}
	m := initNotifs(notifs)
	m.selectedIndex = 1
	m2, _ := runKey(m, "u")
	if m2.selectedIndex != 0 {
		t.Errorf("expected selectedIndex 0 after filter toggle, got %d", m2.selectedIndex)
	}
}

func TestNotifs_UnreadFilter_HidesRead(t *testing.T) {
	notifs := []model.Notification{
		makeNotif("n1", "reply", "p1", true),    // read
		makeNotif("n2", "poke", "", false),      // unread
		makeNotif("n3", "bookmark", "p3", true), // read
	}
	m := initNotifs(notifs)
	m.showUnreadOnly = true
	visible := m.visibleNotifs()
	if len(visible) != 1 {
		t.Fatalf("expected 1 visible notification, got %d", len(visible))
	}
	if visible[0].ID != "n2" {
		t.Errorf("expected n2 to be the only visible notification, got %s", visible[0].ID)
	}
}

func TestNotifs_UnreadFilter_AllRead_EmptyState(t *testing.T) {
	notifs := []model.Notification{
		makeNotif("n1", "reply", "p1", true),
	}
	m := initNotifs(notifs)
	m.showUnreadOnly = true
	content, _ := m.buildContent()
	if !strings.Contains(content, "all caught up") {
		t.Errorf("expected 'all caught up' empty state, got: %s", content)
	}
}

// --- category filter ---

var allKnownNotifTypes = []string{
	"new_post_friend", "new_post_following", "bookmark", "new_follower", "unfollowed",
	"reply", "reply_mention", "post_mention", "chat_mention", "dm_message", "thread_reply",
	"guild_new_thread", "guild_chat_message", "poke", "supporter_granted", "supporter_removed", "hacker_granted",
	"hacker_removed", "image_permission_granted", "image_permission_removed",
	"attachment_permission_granted", "attachment_permission_removed", "system_ban",
	"system_ban_lifted", "graffiti_mention", "moderator_granted", "moderator_removed",
	"moderator_permissions_changed", "api_access_granted", "api_access_removed",
	"edit_access_granted", "edit_access_removed", "post_cooldown", "rate_limit_warning",
	"gift_received", "gift_sent", "keyword_match",
	"event_starting", "event_attending", "event_rescheduled", "event_cancelled",
}

func TestNotifCategories_CoverAllKnownTypesExactlyOnce(t *testing.T) {
	seen := map[string]int{}
	for _, cat := range notifCategories {
		for _, typ := range cat.types {
			seen[typ]++
		}
	}
	for _, typ := range allKnownNotifTypes {
		if seen[typ] != 1 {
			t.Errorf("type %q covered %d times by notifCategories, want exactly 1", typ, seen[typ])
		}
	}
	if len(seen) != len(allKnownNotifTypes) {
		t.Errorf("notifCategories covers %d distinct types, want %d", len(seen), len(allKnownNotifTypes))
	}
}

func TestNotifs_ActiveTypeFilter_Default_ReturnsNil(t *testing.T) {
	m := NewNotificationsModel()
	if got := m.ActiveTypeFilter(); got != nil {
		t.Errorf("expected nil filter by default (all), got %v", got)
	}
}

func TestNotifs_ActiveTypeFilter_CategorySelected_ReturnsItsTypes(t *testing.T) {
	m := initNotifs(nil)
	m.filterCategoryIndex = 1 // "mentions", applied directly (bypassing the debounce)
	got := m.ActiveTypeFilter()
	want := notifCategories[0].types
	if len(got) != len(want) {
		t.Fatalf("expected %d types, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("type[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestNotifs_FilterSummary_EmptyForAll(t *testing.T) {
	m := NewNotificationsModel()
	if got := m.FilterSummary(); got != "" {
		t.Errorf("expected empty summary for 'all', got %q", got)
	}
}

func TestNotifs_FilterSummary_ShowsActiveLabel(t *testing.T) {
	m := initNotifs(nil)
	m.filterCategoryIndex = 1 // "mentions"
	if got := m.FilterSummary(); got != "mentions" {
		t.Errorf("expected %q, got %q", "mentions", got)
	}
}

// pressNoExec sends a key without resolving the returned cmd — used for the
// filter panel's movement keys, whose cmd is a real tea.Tick that would
// block the test for notifFilterDebounceDelay if actually invoked.
func pressNoExec(m NotificationsModel, key string) (NotificationsModel, tea.Cmd) {
	return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
}

func TestNotifs_FilterPanel_Move_SchedulesDebounce_DoesNotApplyYet(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "f")
	m3, cmd := pressNoExec(m2, "down")
	if cmd == nil {
		t.Fatal("expected a debounce cmd to be scheduled on move")
	}
	if m3.filterCursor != 1 {
		t.Errorf("expected filterCursor 1 after one down, got %d", m3.filterCursor)
	}
	if m3.filterCategoryIndex != 0 {
		t.Errorf("expected filterCategoryIndex still 0 (not yet applied) right after a move, got %d", m3.filterCategoryIndex)
	}
	if len(m3.notifs) != 1 {
		t.Errorf("expected notifs untouched until the debounce fires, got %d", len(m3.notifs))
	}
}

func TestNotifs_FilterPanel_DebounceMsg_AppliesAfterElapsed(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "f")
	m3, _ := pressNoExec(m2, "down")
	m3.filterMoveAt = time.Now().Add(-notifFilterDebounceDelay) // simulate the pause elapsing
	m4, cmd := m3.Update(notifFilterDebounceMsg{})
	if cmd == nil {
		t.Fatal("expected a cmd once the debounce elapses")
	}
	if _, ok := cmd().(RefreshNotifsMsg); !ok {
		t.Fatalf("expected RefreshNotifsMsg once the debounce elapses")
	}
	if m4.filterCategoryIndex != 1 {
		t.Errorf("expected filterCategoryIndex applied to 1, got %d", m4.filterCategoryIndex)
	}
	if len(m4.notifs) != 0 {
		t.Errorf("expected notifs cleared once applied, got %d", len(m4.notifs))
	}
	if !m4.filterOpen {
		t.Error("expected the panel to stay open — the debounce firing doesn't close it")
	}
}

func TestNotifs_FilterPanel_DebounceMsg_IgnoredIfNotElapsedYet(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "f")
	m3, _ := pressNoExec(m2, "down") // filterMoveAt is "just now"
	m4, cmd := m3.Update(notifFilterDebounceMsg{})
	if cmd != nil {
		t.Error("expected no cmd when the debounce fires before the pause elapses")
	}
	if m4.filterCategoryIndex != 0 {
		t.Errorf("expected filterCategoryIndex untouched, got %d", m4.filterCategoryIndex)
	}
	if len(m4.notifs) != 1 {
		t.Errorf("expected notifs untouched, got %d", len(m4.notifs))
	}
}

func TestNotifs_FilterPanel_DebounceMsg_IgnoredWhenPanelClosed(t *testing.T) {
	m := initNotifs(nil)
	m2, _ := runKey(m, "f")
	m3, _ := pressNoExec(m2, "down")
	m3.filterMoveAt = time.Now().Add(-notifFilterDebounceDelay)
	m4, _ := runKey(m3, "esc") // closes the panel without ever applying the move
	m5, cmd := m4.Update(notifFilterDebounceMsg{})
	if cmd != nil {
		t.Error("expected a stale debounce tick to be ignored once the panel is closed")
	}
	if m5.filterCategoryIndex != m4.filterCategoryIndex {
		t.Errorf("expected filterCategoryIndex untouched by the stale tick, got %d want %d", m5.filterCategoryIndex, m4.filterCategoryIndex)
	}
}

func TestNotifs_FilterPanel_Enter_AppliesImmediatelyBypassingDebounce(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "f")
	m3, _ := pressNoExec(m2, "down") // not yet applied — debounce still pending
	m4, msg := runKey(m3, "enter")
	if _, ok := msg.(RefreshNotifsMsg); !ok {
		t.Fatalf("expected RefreshNotifsMsg — enter should apply immediately, got %T", msg)
	}
	if m4.filterOpen {
		t.Error("expected filterOpen false after enter")
	}
	if m4.filterCategoryIndex != 1 {
		t.Errorf("expected filterCategoryIndex applied to 1 by enter, got %d", m4.filterCategoryIndex)
	}
}

func TestNotifs_FilterPanel_Enter_NoMove_NoRefetch(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "f")
	m3, msg := runKey(m2, "enter") // no move made
	if msg != nil {
		t.Errorf("expected no cmd when enter with no move, got %T", msg)
	}
	if m3.filterOpen {
		t.Error("expected filterOpen false after enter")
	}
	if len(m3.notifs) != 1 {
		t.Errorf("expected notifs untouched, got %d", len(m3.notifs))
	}
}

func TestNotifs_FilterPanel_Esc_RevertsAndRefetches(t *testing.T) {
	m := initNotifs(nil)
	m2, _ := runKey(m, "f")
	m3, _ := pressNoExec(m2, "down")
	m3.filterMoveAt = time.Now().Add(-notifFilterDebounceDelay)
	m4, _ := m3.Update(notifFilterDebounceMsg{}) // apply the move for real
	if m4.filterCategoryIndex != 1 {
		t.Fatalf("expected filterCategoryIndex 1 before esc, got %d", m4.filterCategoryIndex)
	}
	m5, msg := runKey(m4, "esc")
	if _, ok := msg.(RefreshNotifsMsg); !ok {
		t.Fatalf("expected RefreshNotifsMsg on esc revert, got %T", msg)
	}
	if m5.filterOpen {
		t.Error("expected filterOpen false after esc")
	}
	if m5.filterCategoryIndex != 0 {
		t.Errorf("expected filterCategoryIndex reverted to 0 (all), got %d", m5.filterCategoryIndex)
	}
}

func TestNotifs_FilterPanel_Esc_NoChange_NoRefetch(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m2, _ := runKey(m, "f")
	m3, msg := runKey(m2, "esc") // no move made
	if msg != nil {
		t.Errorf("expected no cmd when esc with no change, got %T", msg)
	}
	if m3.filterOpen {
		t.Error("expected filterOpen false after esc")
	}
	if m3.filterCategoryIndex != 0 {
		t.Errorf("expected filterCategoryIndex unchanged (0), got %d", m3.filterCategoryIndex)
	}
	if len(m3.notifs) != 1 {
		t.Errorf("expected notifs untouched, got %d", len(m3.notifs))
	}
}

func TestNotifs_FilterPanel_CursorWrapsUpFromTop(t *testing.T) {
	m := initNotifs(nil)
	m2, _ := runKey(m, "f") // cursor starts at 0 ("all")
	m3, cmd := pressNoExec(m2, "up")
	if cmd == nil {
		t.Fatal("expected a debounce cmd to be scheduled on wrap-move")
	}
	want := notifFilterOptionCount() - 1
	if m3.filterCursor != want {
		t.Errorf("expected cursor to wrap to the last option (%d), got %d", want, m3.filterCursor)
	}
}

func TestNotifs_FilterPanel_CursorWrapsDownFromBottom(t *testing.T) {
	m := initNotifs(nil)
	m2, _ := runKey(m, "f")
	last := m2
	for i := 0; i < notifFilterOptionCount()-1; i++ {
		last, _ = pressNoExec(last, "down")
	}
	if last.filterCursor != notifFilterOptionCount()-1 {
		t.Fatalf("expected cursor at last option, got %d", last.filterCursor)
	}
	final, cmd := pressNoExec(last, "down")
	if cmd == nil {
		t.Fatal("expected a debounce cmd to be scheduled on wrap-move")
	}
	if final.filterCursor != 0 {
		t.Errorf("expected cursor to wrap to the first option (0), got %d", final.filterCursor)
	}
}

// --- relative timestamps ---

func TestFormatRelativeTime_JustNow(t *testing.T) {
	now := time.Now()
	result := formatRelativeTime(now.Add(-30*time.Second), now, time.UTC)
	if result != "just now" {
		t.Errorf("expected 'just now', got %q", result)
	}
}

func TestFormatRelativeTime_Minutes(t *testing.T) {
	now := time.Now()
	result := formatRelativeTime(now.Add(-5*time.Minute), now, time.UTC)
	if result != "5m ago" {
		t.Errorf("expected '5m ago', got %q", result)
	}
}

func TestFormatRelativeTime_Hours(t *testing.T) {
	now := time.Now()
	result := formatRelativeTime(now.Add(-2*time.Hour), now, time.UTC)
	if result != "2h ago" {
		t.Errorf("expected '2h ago', got %q", result)
	}
}

func TestFormatRelativeTime_Days(t *testing.T) {
	now := time.Now()
	result := formatRelativeTime(now.Add(-3*24*time.Hour), now, time.UTC)
	if result != "3d ago" {
		t.Errorf("expected '3d ago', got %q", result)
	}
}

func TestFormatRelativeTime_OlderFallback(t *testing.T) {
	now := time.Now()
	old := now.Add(-8 * 24 * time.Hour)
	result := formatRelativeTime(old, now, time.UTC)
	expected := old.In(time.UTC).Format("02-Jan")
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

// --- day separators ---

func TestDayLabel_Today(t *testing.T) {
	now := time.Now()
	result := dayLabel(now, now, time.UTC)
	if result != "today" {
		t.Errorf("expected 'today', got %q", result)
	}
}

func TestDayLabel_Yesterday(t *testing.T) {
	now := time.Now()
	yesterday := now.Add(-24 * time.Hour)
	result := dayLabel(yesterday, now, time.UTC)
	if result != "yesterday" {
		t.Errorf("expected 'yesterday', got %q", result)
	}
}

func TestDayLabel_OlderDate(t *testing.T) {
	now := time.Now()
	old := now.Add(-5 * 24 * time.Hour)
	result := dayLabel(old, now, time.UTC)
	expected := old.In(time.UTC).Format("Mon 2 Jan")
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

func TestDaySeparator_AppearsOnDayChange(t *testing.T) {
	now := time.Now()
	notifs := []model.Notification{
		{ID: "n1", Type: "reply", Actor: model.NotificationActor{Username: "u"}, CreatedAt: now, TargetID: "p1"},
		{ID: "n2", Type: "poke", Actor: model.NotificationActor{Username: "u"}, CreatedAt: now.Add(-48 * time.Hour)},
	}
	m := initNotifs(notifs)
	content, _ := m.buildContent()
	if !strings.Contains(content, "today") {
		t.Error("expected 'today' separator in content")
	}
	if !strings.Contains(content, "──") {
		t.Error("expected separator line (──) in content")
	}
}

// --- setters ---

func TestNotifs_SetNotifs_ResetsIndex(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false), makeNotif("n2", "poke", "", false)}
	m := initNotifs(notifs)
	m.selectedIndex = 1
	m = m.SetNotifs(notifs, "")
	if m.selectedIndex != 0 {
		t.Errorf("expected selectedIndex 0 after SetNotifs, got %d", m.selectedIndex)
	}
}

func TestNotifs_SetNotifs_ClearsRefreshing(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m.refreshing = true
	m = m.SetNotifs(notifs, "")
	if m.refreshing {
		t.Error("expected refreshing to be false after SetNotifs")
	}
}

func TestNotifs_AppendNotifs_PreservesIndex(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false), makeNotif("n2", "poke", "", false)}
	m := initNotifs(notifs)
	m.selectedIndex = 1
	extra := []model.Notification{makeNotif("n3", "like", "p3", false)}
	m = m.AppendNotifs(extra, "")
	if m.selectedIndex != 1 {
		t.Errorf("expected selectedIndex 1 after AppendNotifs, got %d", m.selectedIndex)
	}
}

func TestNotifs_SetError_SetsErr(t *testing.T) {
	m := NewNotificationsModel()
	err := errForTest("something went wrong")
	m = m.SetError(err)
	if m.err != err {
		t.Error("expected err to be set")
	}
}

// A failed initial load must not blank/block the screen: the view shows a subtle
// inline "couldn't load" line instead of a full-screen error.
func TestNotifs_SetError_ShowsInlineEmptyState(t *testing.T) {
	m := initNotifs(nil) // ready, no notifications
	m = m.SetError(errForTest("boom"))
	view := m.View()
	if strings.Contains(view, "boom") {
		t.Errorf("raw error must not appear in the screen (banner handles it), got: %s", view)
	}
	if !strings.Contains(view, "couldn't load notifications") {
		t.Errorf("expected inline 'couldn't load' empty-state, got: %s", view)
	}
}

// Re-fetching clears a prior error so the screen is never a permanent trap.
func TestNotifs_SetFetchingClearsError(t *testing.T) {
	m := initNotifs(nil)
	m = m.SetError(errForTest("boom"))
	m = m.SetFetching()
	if m.err != nil {
		t.Error("SetFetching should clear a prior error")
	}
	m = m.SetNotifs(nil, "")
	if m.err != nil {
		t.Error("SetNotifs should clear a prior error")
	}
}

func TestNotifs_UnreadCount(t *testing.T) {
	notifs := []model.Notification{
		makeNotif("n1", "reply", "p1", false),
		makeNotif("n2", "poke", "", true),
		makeNotif("n3", "bookmark", "p2", false),
	}
	m := initNotifs(notifs)
	if m.UnreadCount() != 2 {
		t.Errorf("expected UnreadCount 2, got %d", m.UnreadCount())
	}
}

func TestNotifs_HasPaginated_FalseByDefault(t *testing.T) {
	m := initNotifs(nil)
	if m.HasPaginated() {
		t.Error("expected HasPaginated false after SetNotifs")
	}
}

func TestNotifs_AppendNotifs_SetsPaginated(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	extra := []model.Notification{makeNotif("n2", "poke", "", false)}
	m = m.AppendNotifs(extra, "cursor-next")
	if !m.HasPaginated() {
		t.Error("expected HasPaginated true after AppendNotifs")
	}
}

func TestNotifs_SetNotifs_ClearsPaginated(t *testing.T) {
	notifs := []model.Notification{makeNotif("n1", "reply", "p1", false)}
	m := initNotifs(notifs)
	m = m.AppendNotifs(notifs, "c")
	m = m.SetNotifs(notifs, "")
	if m.HasPaginated() {
		t.Error("expected HasPaginated false after SetNotifs")
	}
}

func TestNotifs_IsReady(t *testing.T) {
	m := NewNotificationsModel()
	if m.IsReady() {
		t.Error("expected IsReady false before WindowSizeMsg")
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !m.IsReady() {
		t.Error("expected IsReady true after WindowSizeMsg")
	}
}

// errForTest is a minimal error value for testing SetError.
type errForTest string

func (e errForTest) Error() string { return string(e) }

func TestNotifs_RenderNotif_ChatMention_ShowsMessagePreview(t *testing.T) {
	n := model.Notification{
		ID:             "n1",
		Type:           "chat_mention",
		Actor:          model.NotificationActor{ID: "u1", Username: "tangelic"},
		CreatedAt:      time.Now(),
		RoomSlug:       "cyberspace",
		RoomName:       "The Sprawl",
		MessageContent: "@ragnar you here?",
	}
	m := initNotifs([]model.Notification{n})
	rendered := m.renderNotif(n, false)
	if !strings.Contains(rendered, "@ragnar you here?") {
		t.Errorf("expected message content preview in rendered notification, got: %q", rendered)
	}
}

// --- v0.8.5: 8 new notification types ---

func TestNotifSummary_GraffitiMention(t *testing.T) {
	n := model.Notification{Type: "graffiti_mention"}
	if got, want := notifSummary(n, time.UTC), "mentioned you in a graffiti wall post."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_GraffitiMention(t *testing.T) {
	n := model.Notification{Type: "graffiti_mention", Read: false}
	if !strings.Contains(notifIcon(n), "@") {
		t.Errorf("expected @ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_ModeratorGranted(t *testing.T) {
	n := model.Notification{Type: "moderator_granted"}
	if got, want := notifSummary(n, time.UTC), "granted you Moderator status."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifSummary_ModeratorRemoved(t *testing.T) {
	n := model.Notification{Type: "moderator_removed"}
	if got, want := notifSummary(n, time.UTC), "removed your Moderator status."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_Moderator(t *testing.T) {
	n := model.Notification{Type: "moderator_granted", Read: false}
	if !strings.Contains(notifIcon(n), "!") {
		t.Errorf("expected ! in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_APIAccessGranted(t *testing.T) {
	n := model.Notification{Type: "api_access_granted"}
	if got, want := notifSummary(n, time.UTC), "granted you API access."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifSummary_APIAccessRemoved(t *testing.T) {
	n := model.Notification{Type: "api_access_removed"}
	if got, want := notifSummary(n, time.UTC), "revoked your API access."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_APIAccess(t *testing.T) {
	n := model.Notification{Type: "api_access_granted", Read: false}
	if !strings.Contains(notifIcon(n), "/") {
		t.Errorf("expected / in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_SystemBanLifted(t *testing.T) {
	n := model.Notification{Type: "system_ban_lifted"}
	if got, want := notifSummary(n, time.UTC), "your ban has been lifted."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_SystemBanLifted(t *testing.T) {
	n := model.Notification{Type: "system_ban_lifted", Read: false}
	if !strings.Contains(notifIcon(n), "✓") {
		t.Errorf("expected ✓ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_PostCooldown(t *testing.T) {
	n := model.Notification{Type: "post_cooldown"}
	if got, want := notifSummary(n, time.UTC), "a post was rate-limited and saved as a note instead."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_PostCooldown(t *testing.T) {
	n := model.Notification{Type: "post_cooldown", Read: false}
	if !strings.Contains(notifIcon(n), "⏱") {
		t.Errorf("expected ⏱ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_RateLimitWarning(t *testing.T) {
	n := model.Notification{Type: "rate_limit_warning"}
	if got, want := notifSummary(n, time.UTC), "you're approaching a posting limit."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_RateLimitWarning(t *testing.T) {
	n := model.Notification{Type: "rate_limit_warning", Read: false}
	if !strings.Contains(notifIcon(n), "⚠") {
		t.Errorf("expected ⚠ in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_GuildChatMessage_WithRoomName(t *testing.T) {
	n := model.Notification{Type: "guild_chat_message", RoomName: "The Sprawl", RoomSlug: "cyberspace"}
	if got, want := notifSummary(n, time.UTC), "posted in #The Sprawl."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifSummary_GuildChatMessage_RoomSlugFallback(t *testing.T) {
	n := model.Notification{Type: "guild_chat_message", RoomSlug: "cyberspace"}
	if got, want := notifSummary(n, time.UTC), "posted in #cyberspace."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_GuildChatMessage(t *testing.T) {
	n := model.Notification{Type: "guild_chat_message", Read: false}
	if !strings.Contains(notifIcon(n), "#") {
		t.Errorf("expected # in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_ModeratorPermissionsChanged(t *testing.T) {
	n := model.Notification{Type: "moderator_permissions_changed"}
	if got, want := notifSummary(n, time.UTC), "changed your Moderator permissions."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_ModeratorPermissionsChanged(t *testing.T) {
	n := model.Notification{Type: "moderator_permissions_changed", Read: false}
	if !strings.Contains(notifIcon(n), "!") {
		t.Errorf("expected ! in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_EditAccessGranted(t *testing.T) {
	n := model.Notification{Type: "edit_access_granted"}
	if got, want := notifSummary(n, time.UTC), "granted you edit access."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifSummary_EditAccessRemoved(t *testing.T) {
	n := model.Notification{Type: "edit_access_removed"}
	if got, want := notifSummary(n, time.UTC), "revoked your edit access."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_EditAccess(t *testing.T) {
	n := model.Notification{Type: "edit_access_granted", Read: false}
	if !strings.Contains(notifIcon(n), "/") {
		t.Errorf("expected / in icon, got %q", notifIcon(n))
	}
}

func TestNotifSummary_GiftReceived(t *testing.T) {
	n := model.Notification{Type: "gift_received"}
	if got, want := notifSummary(n, time.UTC), "sent you a gift."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifSummary_GiftSent(t *testing.T) {
	n := model.Notification{Type: "gift_sent"}
	if got, want := notifSummary(n, time.UTC), "gift sent."; got != want {
		t.Errorf("unexpected summary: got %q, want %q", got, want)
	}
}

func TestNotifIcon_Gift(t *testing.T) {
	n := model.Notification{Type: "gift_received", Read: false}
	if !strings.Contains(notifIcon(n), "¤") {
		t.Errorf("expected ¤ in icon, got %q", notifIcon(n))
	}
}

// --- v0.8.5: actorless notifications ---

func TestHasActor(t *testing.T) {
	cases := []struct {
		name     string
		username string
		want     bool
	}{
		{"real actor", "testuser", true},
		{"empty actor", "", false},
		{"literal system actor", "system", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := model.Notification{Actor: model.NotificationActor{Username: c.username}}
			if got := hasActor(n); got != c.want {
				t.Errorf("hasActor(%q) = %v, want %v", c.username, got, c.want)
			}
		})
	}
}

func TestNotifs_RenderNotif_NoActor_OmitsAtHandle(t *testing.T) {
	n := model.Notification{
		ID:        "n1",
		Type:      "system_ban_lifted",
		CreatedAt: time.Now(),
		Actor:     model.NotificationActor{Username: "system"},
	}
	m := initNotifs([]model.Notification{n})
	rendered := m.renderNotif(n, false)
	if strings.Contains(rendered, "@") {
		t.Errorf("expected no @ handle for actorless notification, got: %q", rendered)
	}
	if !strings.Contains(rendered, "your ban has been lifted.") {
		t.Errorf("expected summary text in rendered notification, got: %q", rendered)
	}
}

func TestNotifs_RenderNotif_NoActor_ShowsReasonAsPreview(t *testing.T) {
	n := model.Notification{
		ID:        "n1",
		Type:      "post_cooldown",
		CreatedAt: time.Now(),
		Reason:    "posted too soon after your last entry",
	}
	m := initNotifs([]model.Notification{n})
	rendered := m.renderNotif(n, false)
	if !strings.Contains(rendered, "posted too soon after your last entry") {
		t.Errorf("expected reason text as preview, got: %q", rendered)
	}
}

func TestNotifs_P_NoActor_IsNoop(t *testing.T) {
	notifs := []model.Notification{
		{ID: "n1", Type: "post_cooldown", CreatedAt: time.Now(), Actor: model.NotificationActor{Username: "system"}},
	}
	m := initNotifs(notifs)
	m2, msg := runKey(m, "p")
	if msg != nil {
		t.Errorf("expected no message for p on actorless notification, got %T", msg)
	}
	if m2.selectedIndex != m.selectedIndex {
		t.Error("selection should be unchanged")
	}
}

func TestNotifs_C_NoActor_IsNoop(t *testing.T) {
	notifs := []model.Notification{
		{ID: "n1", Type: "rate_limit_warning", CreatedAt: time.Now()},
	}
	m := initNotifs(notifs)
	_, msg := runKey(m, "c")
	if msg != nil {
		t.Errorf("expected no message for c on actorless notification, got %T", msg)
	}
}

func TestNotifToastText_ReplyWithActor(t *testing.T) {
	got := NotifToastText(model.Notification{
		Type: "reply", Actor: model.NotificationActor{Username: "alice"},
	}, time.UTC)
	if got != "@alice replied to your post." {
		t.Errorf("got %q", got)
	}
}

func TestNotifToastText_MentionAppendsPreview(t *testing.T) {
	got := NotifToastText(model.Notification{
		Type:        "post_mention",
		Actor:       model.NotificationActor{Username: "bob"},
		PostContent: "hey @you\ncheck this out",
	}, time.UTC)
	want := "@bob mentioned you in a post. — hey @you check this out"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNotifToastText_ActorlessSystem(t *testing.T) {
	got := NotifToastText(model.Notification{
		Type: "post_cooldown", Actor: model.NotificationActor{Username: "system"},
		Reason: "You can only post once per 10 minutes.",
	}, time.UTC)
	// No leading "@", summary then the reason preview.
	if strings.HasPrefix(got, "@") {
		t.Errorf("actorless notification should not start with @: %q", got)
	}
	if !strings.Contains(got, "once per 10 minutes") {
		t.Errorf("expected the Reason preview appended: %q", got)
	}
}

func TestNotifPreview_TruncatesToMax(t *testing.T) {
	n := model.Notification{PostContent: strings.Repeat("x", 200)}
	got := notifPreview(n, 60)
	if len([]rune(got)) != 60 {
		t.Errorf("len = %d, want 60", len([]rune(got)))
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("want ellipsis suffix: %q", got)
	}
}

// --- event notifications ---

func TestNotifSummary_EventTypes(t *testing.T) {
	berlin := time.FixedZone("CET", 3600)
	start := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	actor := model.NotificationActor{ID: "u1", Username: "castle"}
	cases := []struct {
		name, typ, title string
		start            time.Time
		actor            model.NotificationActor
		loc              *time.Location
		want             string
	}{
		{"starting", "event_starting", "Movie night", time.Time{}, actor, time.UTC, "started Movie night."},
		{"starting no title", "event_starting", "", time.Time{}, actor, time.UTC, "started an event."},
		{"starting no actor", "event_starting", "Movie night", time.Time{}, model.NotificationActor{}, time.UTC, "Movie night started."},
		{"attending", "event_attending", "Movie night", time.Time{}, actor, time.UTC, "is attending Movie night."},
		{"attending no title", "event_attending", "", time.Time{}, actor, time.UTC, "is attending an event."},
		{"rescheduled with start", "event_rescheduled", "Movie night", start, actor, berlin, "moved Movie night to Thu 24 Dec 19:00 UTC+1."},
		{"rescheduled utc", "event_rescheduled", "Movie night", start, actor, time.UTC, "moved Movie night to Thu 24 Dec 18:00 UTC."},
		{"rescheduled no start", "event_rescheduled", "Movie night", time.Time{}, actor, time.UTC, "moved Movie night."},
		{"rescheduled no title", "event_rescheduled", "", time.Time{}, actor, time.UTC, "moved an event."},
		{"rescheduled system actor", "event_rescheduled", "Movie night", start, model.NotificationActor{Username: "system"}, time.UTC, "Movie night was moved to Thu 24 Dec 18:00 UTC."},
		{"cancelled", "event_cancelled", "Movie night", time.Time{}, actor, time.UTC, "cancelled Movie night."},
		{"cancelled no title", "event_cancelled", "", time.Time{}, actor, time.UTC, "cancelled an event."},
		{"cancelled no actor", "event_cancelled", "", time.Time{}, model.NotificationActor{}, time.UTC, "an event was cancelled."},
	}
	for _, c := range cases {
		n := model.Notification{Type: c.typ, Actor: c.actor, EventTitle: c.title, EventStartAt: c.start}
		if got := notifSummary(n, c.loc); got != c.want {
			t.Errorf("%s: notifSummary = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNotifIcon_EventTypes(t *testing.T) {
	for _, typ := range []string{"event_starting", "event_attending", "event_rescheduled", "event_cancelled"} {
		if got := notifIcon(model.Notification{Type: typ, Read: true}); !strings.Contains(got, "◷") {
			t.Errorf("notifIcon(%s) = %q, want ◷", typ, got)
		}
	}
}

func TestNotifCategories_Events(t *testing.T) {
	var events []string
	for _, c := range notifCategories {
		if c.label == "events" {
			events = c.types
		}
	}
	want := []string{"event_starting", "event_attending", "event_rescheduled", "event_cancelled"}
	if strings.Join(events, ",") != strings.Join(want, ",") {
		t.Errorf("events category types = %v, want %v", events, want)
	}
}

func TestNotifs_Enter_EventWithTargetID_EmitsShowPost(t *testing.T) {
	n := makeNotif("n1", "event_starting", "p1", false)
	n.PostSlug, n.PostAuthorUsername = "movie-night", "castle"
	_, msg := runKey(initNotifs([]model.Notification{n}), "enter")
	sp, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
	if sp.PostID != "p1" {
		t.Errorf("PostID = %q, want p1", sp.PostID)
	}
}

func TestNotifs_Enter_EventWithoutTargetID_EmitsSlug(t *testing.T) {
	n := makeNotif("n1", "event_cancelled", "", false)
	n.PostSlug, n.PostAuthorUsername = "movie-night", "castle"
	_, msg := runKey(initNotifs([]model.Notification{n}), "enter")
	sp, ok := msg.(ShowNotificationPostMsg)
	if !ok {
		t.Fatalf("expected ShowNotificationPostMsg, got %T", msg)
	}
	if sp.PostID != "" || sp.PostSlug != "movie-night" || sp.AuthorUsername != "castle" {
		t.Errorf("got %+v, want empty PostID with slug movie-night by castle", sp)
	}
}

func TestNotifs_Enter_EventWithoutTargetOrSlug_DoesNothing(t *testing.T) {
	n := makeNotif("n1", "event_cancelled", "", false)
	n.PostAuthorUsername = "castle"
	_, msg := runKey(initNotifs([]model.Notification{n}), "enter")
	if msg != nil {
		t.Errorf("expected no message, got %T", msg)
	}
}
