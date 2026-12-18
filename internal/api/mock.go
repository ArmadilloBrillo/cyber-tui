package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ragnar/cyber-tui/internal/model"
)

// mockHelpReply mirrors the /help reply documented in the API's command
// table (docs/00-latest-api-reference.md's Commands section).
const mockHelpReply = "Commands: /me <action> · /poke /hug /hi5 /slap [@user] · " +
	"/dice, /dice:SIDES, /dice:SIDES:COUNT, or notation (4d6kh3, 2d6+3, adv, d%, 6x4d6kh3) · " +
	"/coin · /spin · /8ball [question] · /fortune · /tarot [question] · /gif <url> · /song <url> | artist | title [| genre] · /art <ascii art> · /help"

// MockClient implements Client with static fake data.
// Used during development before the real API is available.
type MockClient struct {
	tokens    model.Tokens
	bookmarks []model.Bookmark
	notes     []model.Note
	settings  model.Settings
	attending map[string]bool
}

func NewMockClient() *MockClient {
	return &MockClient{
		bookmarks: []model.Bookmark{
			{
				ID:        "bm1",
				Type:      "post",
				PostID:    "p1",
				Post:      &model.Post{ID: "p1", AuthorUsername: "neuromancer", Content: "flatline is not death, it is elsewhere"},
				CreatedAt: time.Now().Add(-30 * time.Minute),
			},
			{
				ID:        "bm2",
				Type:      "post",
				PostID:    "p2",
				Post:      &model.Post{ID: "p2", AuthorUsername: "molly_millions", Content: "the matrix has its roots in primitive arcade games"},
				CreatedAt: time.Now().Add(-2 * time.Hour),
			},
		},
		notes: []model.Note{
			{
				ID:             "note1",
				AuthorID:       "1",
				Content:        "flatline is not death, it is elsewhere\n\nremember to follow up on this thought.",
				Topics:         []string{"philosophy"},
				RevisionNumber: 1,
				Deleted:        false,
				CreatedAt:      time.Now().Add(-2 * time.Hour),
			},
			{
				ID:             "note2",
				AuthorID:       "1",
				Content:        "the matrix has its roots in primitive arcade games\n\nbut what are its roots in the human condition?",
				Topics:         []string{"history", "cyberspace"},
				RevisionNumber: 2,
				Deleted:        false,
				CreatedAt:      time.Now().Add(-24 * time.Hour),
			},
			{
				ID:             "note3",
				AuthorID:       "1",
				Content:        "shopping list:\n- coffee\n- ice\n- a new deck",
				Topics:         []string{},
				RevisionNumber: 1,
				Deleted:        false,
				CreatedAt:      time.Now().Add(-72 * time.Hour),
			},
		},
		settings: model.Settings{
			Notifications:     model.NotificationPrefs{Bookmark: true, Reply: true, Poke: true, EventStarting: true, EventAttending: true, EventRescheduled: true, EventCancelled: true},
			ShowFollowerCount: true,
			TimeDisplayFormat: "datetime",
			ImagePixelSize:    "sharp",
		},
	}
}

var mockUsers = []model.User{
	{ID: "1", Username: "neuromancer", DisplayName: "Case", Bio: "the sky above the port was the color of television"},
	{ID: "2", Username: "molly_millions", DisplayName: "Molly", Bio: "street samurai. don't stare."},
	{ID: "3", Username: "wintermute", DisplayName: "Wintermute", Bio: "i am the one who arranges things"},
}

// mockBlockedLogins are emails that fail login with an account-state 403, for
// checking the API v0.9.7 messages by hand in mock mode.
var mockBlockedLogins = map[string]error{
	"banned@example.com":   &APIError{Code: "BANNED", Message: "Account banned", Status: 403, Account: AccountBanned},
	"deleted@example.com":  &APIError{Code: "FORBIDDEN", Message: "Account is deleted", Status: 403, Account: AccountDeleted},
	"deletion@example.com": &APIError{Code: "FORBIDDEN", Message: "Account is scheduled for deletion. Sign in again to keep it.", Status: 403, Account: AccountDeletionPending},
}

func (m *MockClient) Login(email, password string) (model.Tokens, error) {
	if email == "" || password == "" {
		return model.Tokens{}, fmt.Errorf("email and password required")
	}
	if err, ok := mockBlockedLogins[email]; ok {
		return model.Tokens{}, err
	}
	m.tokens = model.Tokens{
		// threatcrush-disable-next-line secret-generic-credential  literal mock string, not a credential
		IDToken: "mock-idtoken-" + email,
		// threatcrush-disable-next-line secret-generic-credential  literal mock string, not a credential
		RefreshToken: "mock-refresh-" + email,
		// threatcrush-disable-next-line secret-generic-credential  literal mock string, not a credential
		RTDBToken: "mock-rtdb-" + email,
	}
	return m.tokens, nil
}

func (m *MockClient) LoginWithRefreshToken(refreshToken string) (model.Tokens, error) {
	m.tokens = model.Tokens{
		// threatcrush-disable-next-line secret-generic-credential  literal mock string, not a credential
		IDToken:      "mock-idtoken-refreshed",
		RefreshToken: refreshToken,
		// threatcrush-disable-next-line secret-generic-credential  literal mock string, not a credential
		RTDBToken: "mock-rtdb-refreshed",
	}
	return m.tokens, nil
}

func (m *MockClient) Logout() error {
	m.tokens = model.Tokens{}
	return nil
}

func (m *MockClient) ResendVerification(idToken string) error {
	return nil
}

func (m *MockClient) RefreshSession() error {
	return nil
}

var mockNotifications = []model.Notification{
	{
		ID: "n1", Type: "reply", Read: false,
		CreatedAt:  time.Now().Add(-5 * time.Minute),
		Actor:      model.NotificationActor{ID: "2", Username: "molly_millions"},
		TargetID:   "p1",
		TargetType: "reply",
		ReplyID:    "r1",
	},
	{
		ID: "n6", Type: "thread_reply", Read: false,
		CreatedAt:            time.Now().Add(-10 * time.Minute),
		Actor:                model.NotificationActor{ID: "3", Username: "wintermute"},
		TargetID:             "p1",
		TargetType:           "reply",
		ReplyID:              "r2",
		ThreadAuthorUsername: "neuromancer",
	},
	{
		ID: "n2", Type: "new_post_friend", Read: false,
		CreatedAt:  time.Now().Add(-20 * time.Minute),
		Actor:      model.NotificationActor{ID: "3", Username: "wintermute"},
		TargetID:   "p2",
		TargetType: "post",
	},
	{
		ID: "n3", Type: "new_follower", Read: true,
		CreatedAt:  time.Now().Add(-2 * time.Hour),
		Actor:      model.NotificationActor{ID: "1", Username: "neuromancer"},
		TargetID:   "",
		TargetType: "",
	},
	{
		ID: "n4", Type: "poke", Read: false,
		CreatedAt:  time.Now().Add(-30 * time.Minute),
		Actor:      model.NotificationActor{ID: "2", Username: "molly_millions"},
		TargetID:   "",
		TargetType: "",
	},
	{
		ID: "n5", Type: "bookmark", Read: true,
		CreatedAt:  time.Now().AddDate(0, 0, -1).Add(-3 * time.Hour),
		Actor:      model.NotificationActor{ID: "3", Username: "wintermute"},
		TargetID:   "p1",
		TargetType: "post",
	},
}

func (m *MockClient) GetFeed(cursor string) ([]model.Post, string, error) {
	return []model.Post{
		{
			ID:             "p1",
			AuthorID:       "1",
			AuthorUsername: "neuromancer",
			Title:          "On Flatline",
			Content:        "flatline is not death, it is elsewhere",
			Slug:           "on-flatline",
			CreatedAt:      time.Now().Add(-10 * time.Minute),
			Topics:         []string{"cyberspace", "philosophy"},
		},
		{
			ID:              "p2",
			AuthorID:        "2",
			AuthorUsername:  "molly_millions",
			Content:         "the matrix has its roots in primitive arcade games",
			CreatedAt:       time.Now().Add(-1 * time.Hour),
			Topics:          []string{"history"},
			IsNSFW:          true,
			RepliesDisabled: true,
		},
		{
			ID:             "p3",
			AuthorID:       "3",
			AuthorUsername: "wintermute",
			Content:        "i need you to plug in and find what's waiting on the other side",
			CreatedAt:      time.Now().Add(-3 * time.Hour),
			Topics:         []string{"mission"},
			IsPublic:       true,
			ContentWarning: "plot spoilers",
		},
		{
			ID:             "p4",
			AuthorID:       "2",
			AuthorUsername: "molly_millions",
			Title:          "Listening party",
			Content:        "bring your own playlist",
			CreatedAt:      time.Now().Add(-5 * time.Hour),
			Topics:         []string{"music", "events"},
			Event: &model.Event{
				Title:            "Listening party",
				Location:         "cIRC #music",
				Link:             "https://example.com/party",
				StartAt:          time.Now().Add(50 * time.Hour).Truncate(time.Hour),
				EndAt:            time.Now().Add(53 * time.Hour).Truncate(time.Hour),
				UTCOffsetMinutes: 60,
			},
		},
		{
			ID:             "p5",
			AuthorID:       "3",
			AuthorUsername: "wintermute",
			Content:        "for the long drive",
			CreatedAt:      time.Now().Add(-6 * time.Hour),
			Attachments: []model.Attachment{{
				Type: "audio", Origin: "youtube", Src: "https://www.youtube.com/watch?v=example1",
				Artist: "Night Drive", Title: "Neon Rain", Genre: "synthwave",
			}},
		},
		{
			ID:             "p6",
			AuthorID:       "1",
			AuthorUsername: "neuromancer",
			Content:        "low and slow",
			CreatedAt:      time.Now().Add(-8 * time.Hour),
			Attachments: []model.Attachment{{
				Type: "audio", Origin: "youtube", Src: "https://www.youtube.com/watch?v=example2",
				Artist: "Static Field", Title: "Dial Tone", Genre: "ambient",
			}},
		},
	}, "", nil
}

func (m *MockClient) GetJukebox(genre, cursor string) ([]model.Post, string, error) {
	all, _, _ := m.GetFeed("")
	genre = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(genre)), " ", "-")
	var out []model.Post
	for _, p := range all {
		for _, a := range p.Attachments {
			if a.Type == "audio" && (genre == "" || a.Genre == genre) {
				out = append(out, p)
				break
			}
		}
	}
	return out, "", nil
}

func (m *MockClient) CreateReply(postID, content, parentReplyID string, attachment *model.Attachment) (model.Reply, error) {
	reply := model.Reply{
		ID:             "reply-new-1",
		PostID:         postID,
		AuthorID:       mockUsers[0].ID,
		AuthorUsername: mockUsers[0].Username,
		Content:        content,
		ParentReplyID:  parentReplyID,
		CreatedAt:      time.Now(),
	}
	if attachment != nil {
		reply.Attachments = []model.Attachment{*attachment}
	}
	return reply, nil
}

func (m *MockClient) GetReply(replyID string) (model.Reply, error) {
	replies, _ := m.GetPostReplies("")
	for _, r := range replies {
		if r.ID == replyID {
			return r, nil
		}
	}
	return model.Reply{}, fmt.Errorf("reply not found: %s", replyID)
}

func (m *MockClient) GetPostReplies(postID string) ([]model.Reply, error) {
	return []model.Reply{
		{ID: "r1", PostID: postID, AuthorID: "2", AuthorUsername: "molly_millions",
			Content: "interesting perspective", CreatedAt: time.Now().Add(-8 * time.Minute)},
		{ID: "r2", PostID: postID, AuthorID: "3", AuthorUsername: "wintermute",
			Content: "i arranged for this conversation to happen", CreatedAt: time.Now().Add(-4 * time.Minute)},
	}, nil
}

func (m *MockClient) CreatePost(content, title, slug string, topics []string, isPublic, isNSFW, repliesDisabled bool, contentWarning string, attachment *model.Attachment, event *model.Event) (model.Post, error) {
	var attachments []model.Attachment
	if attachment != nil {
		attachments = []model.Attachment{*attachment}
	}
	return model.Post{
		ID:              "new-1",
		AuthorID:        mockUsers[0].ID,
		AuthorUsername:  mockUsers[0].Username,
		Content:         content,
		Title:           title,
		CreatedAt:       time.Now(),
		Topics:          topics,
		IsPublic:        isPublic,
		IsNSFW:          isNSFW,
		ContentWarning:  contentWarning,
		RepliesDisabled: repliesDisabled,
		Attachments:     attachments,
		Event:           event,
	}, nil
}

func (m *MockClient) DeletePost(postID string) error {
	return nil // no-op: in-memory feed is rebuilt on each GetFeed call
}

func (m *MockClient) EditPost(postID, content, title string, topics []string, isPublic, isNSFW bool, contentWarning string, attachments []model.Attachment, attachmentTouched bool, event *model.Event, eventTouched bool) error {
	return nil
}

func (m *MockClient) DeleteReply(replyID string) error {
	return nil // no-op: in-memory replies are rebuilt on each GetPostReplies call
}

func (m *MockClient) EditReply(replyID, content string) error {
	return nil
}

func (m *MockClient) FlagPost(postID, reason string) (string, bool, error) {
	return "flag-mock-" + postID, false, nil
}

func (m *MockClient) FlagReply(replyID, reason string) (string, bool, error) {
	return "flag-mock-" + replyID, false, nil
}

func (m *MockClient) GetPost(postID string) (model.Post, error) {
	posts, _, _ := m.GetFeed("")
	for _, p := range posts {
		if p.ID == postID {
			return p, nil
		}
	}
	return model.Post{ID: postID, AuthorUsername: "unknown", Content: "[post not found]"}, nil
}

func (m *MockClient) GetPostBySlug(username, slug string) (model.Post, error) {
	posts, _, _ := m.GetFeed("")
	for _, p := range posts {
		if p.AuthorUsername == username && p.Slug == slug {
			return p, nil
		}
	}
	return model.Post{AuthorUsername: username, Slug: slug, Content: "[post not found]"}, nil
}

func (m *MockClient) GetBookmarks(cursor string) ([]model.Bookmark, string, error) {
	return m.bookmarks, "", nil
}

func (m *MockClient) CreateBookmark(postID, replyID string) (string, error) {
	id := fmt.Sprintf("bm-new-%d", len(m.bookmarks)+1)
	b := model.Bookmark{
		ID:      id,
		Type:    "post",
		PostID:  postID,
		ReplyID: replyID,
	}
	if replyID != "" {
		b.Type = "reply"
	}
	if postID != "" {
		if p, err := m.GetPost(postID); err == nil {
			b.Post = &p
		}
	}
	m.bookmarks = append(m.bookmarks, b)
	return id, nil
}

func (m *MockClient) DeleteBookmark(id string) error {
	for i, b := range m.bookmarks {
		if b.ID == id {
			m.bookmarks = append(m.bookmarks[:i], m.bookmarks[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("bookmark not found: %s", id)
}

func (m *MockClient) GetTopics(cursor string) ([]model.Topic, string, error) {
	return mockTopics, "", nil
}

func (m *MockClient) GetTopicPosts(slug string, cursor string) ([]model.Post, string, error) {
	// Return a filtered subset of posts for the topic
	feed, _, _ := m.GetFeed("")
	var topicPosts []model.Post
	for _, p := range feed {
		for _, t := range p.Topics {
			if t == slug {
				topicPosts = append(topicPosts, p)
				break
			}
		}
	}
	return topicPosts, "", nil
}

func (m *MockClient) GetGuilds(cursor string) ([]model.Guild, string, error) {
	return nil, "", nil
}

func (m *MockClient) GetGuild(slug string) (model.Guild, error) {
	return model.Guild{}, nil
}

func (m *MockClient) GetGuildPosts(slug string, cursor string) ([]model.Post, string, error) {
	return nil, "", nil
}

func (m *MockClient) CreateGuildPost(slug, content, title, postSlug string, topics []string, event *model.Event) (model.Post, error) {
	return model.Post{Event: event}, nil
}

func (m *MockClient) GetGuildMembers(slug, cursor string) ([]model.GuildMember, string, error) {
	return nil, "", nil
}

func (m *MockClient) GetUserGuilds(username string) ([]model.GuildMembership, error) {
	return nil, nil
}

func (m *MockClient) JoinGuild(slug string) (string, error)    { return "member", nil }
func (m *MockClient) LeaveGuild(slug string) error             { return nil }
func (m *MockClient) PromoteGuild(slug string) (string, error) { return "member", nil }

func (m *MockClient) GetWatches(cursor string) ([]model.Watch, string, error) {
	return nil, "", nil
}
func (m *MockClient) WatchPost(postID string) error   { return nil }
func (m *MockClient) UnwatchPost(postID string) error { return nil }

func (m *MockClient) GetAttendance(postID string) (model.Attendance, error) {
	return m.attendanceFor(postID), nil
}

func (m *MockClient) Attend(postID string) (model.Attendance, error) {
	if m.attending == nil {
		m.attending = map[string]bool{}
	}
	m.attending[postID] = true
	return m.attendanceFor(postID), nil
}

func (m *MockClient) Unattend(postID string) (model.Attendance, error) {
	delete(m.attending, postID)
	return m.attendanceFor(postID), nil
}

func (m *MockClient) attendanceFor(postID string) model.Attendance {
	count := 3
	if m.attending[postID] {
		count++
	}
	return model.Attendance{PostID: postID, Attending: m.attending[postID], AttendeesCount: count, Open: true}
}

func (m *MockClient) GetAttendees(postID, cursor string) ([]model.Attendee, string, error) {
	out := []model.Attendee{
		{UserID: "2", Username: "molly_millions"},
		{UserID: "3", Username: "wintermute"},
		{UserID: "4", Username: "case"},
	}
	if m.attending[postID] {
		out = append(out, model.Attendee{UserID: mockUsers[0].ID, Username: mockUsers[0].Username})
	}
	return out, "", nil
}

func (m *MockClient) GetNotifications(cursor string, unreadOnly bool, types []string) ([]model.Notification, string, error) {
	if !unreadOnly {
		return mockNotifications, "", nil
	}
	var out []model.Notification
	for _, n := range mockNotifications {
		if !n.Read {
			out = append(out, n)
		}
	}
	return out, "", nil
}

func (m *MockClient) GetUnreadNotificationCount() (int, bool, error) {
	count := 0
	for _, n := range mockNotifications {
		if !n.Read {
			count++
		}
	}
	return count, true, nil
}

func (m *MockClient) MarkNotificationRead(id string) error { return nil }

func (m *MockClient) MarkAllNotificationsRead() (bool, error) { return false, nil }

func (m *MockClient) GetOwnProfile() (model.User, error) {
	return mockUsers[0], nil
}

func (m *MockClient) GetProfile(username string) (model.User, error) {
	if username == "" {
		return model.User{}, fmt.Errorf("username required")
	}
	for _, u := range mockUsers {
		if u.Username == username {
			return u, nil
		}
	}
	return model.User{
		ID:       "user-" + username,
		Username: username,
	}, nil
}

func (m *MockClient) UpdateProfile(update model.ProfileUpdate) error {
	return nil
}

var mockTopics = []model.Topic{
	{Slug: "go", PostCount: 195},
	{Slug: "programming", PostCount: 195},
	{Slug: "cyberspace", PostCount: 127},
	{Slug: "music", PostCount: 87},
}

func (m *MockClient) GetSettings() (model.Settings, error) {
	return m.settings, nil
}

func (m *MockClient) UpdateSettings(update model.Settings) error {
	m.settings = update
	return nil
}

func (m *MockClient) GetRooms() ([]model.Room, error) {
	return []model.Room{
		{ID: "r1", Slug: "zion", Name: "Zion", LastMessageAt: time.Now().Add(-2 * time.Minute), SortOrder: 1, OnlineCount: 2},
		{ID: "r2", Slug: "sprawl", Name: "Sprawl", LastMessageAt: time.Now().Add(-15 * time.Minute), SortOrder: 2, OnlineCount: 1},
		{ID: "r3", Slug: "freeside", Name: "Freeside", LastMessageAt: time.Now().Add(-1 * time.Hour), SortOrder: 3, OnlineCount: 0},
	}, nil
}

func (m *MockClient) GetRoomMessages(roomID string, limit int, before int64) ([]model.Message, error) {
	if before > 0 {
		return nil, nil
	}
	return []model.Message{
		{ID: "m1", From: mockUsers[0], Body: "anybody else getting lag in the matrix tonight?", CreatedAt: time.Now().Add(-5 * time.Minute)},
		{ID: "m2", From: mockUsers[1], Body: "always. use a slower deck.", CreatedAt: time.Now().Add(-3 * time.Minute), IsChatAdmin: true},
		{ID: "m3", From: mockUsers[2], Body: "shrugs", CreatedAt: time.Now().Add(-1 * time.Minute), IsAction: true},
	}, nil
}

func (m *MockClient) SendRoomMessage(roomID, body string) (string, error) {
	if body == "/help" {
		return mockHelpReply, nil
	}
	return "", nil
}

func (m *MockClient) MarkRoomRead(roomID string) error {
	return nil
}

func (m *MockClient) FlagRoomMessage(roomID, messageID, reason string) (string, bool, error) {
	return "flag-mock-" + messageID, false, nil
}

func (m *MockClient) DeleteRoomMessage(roomID, messageID string) error {
	return nil
}

// SubscribeRoom returns a channel that delivers one fake incoming message after
// 2 seconds (to exercise the live-stream UI path), then closes.
func (m *MockClient) SubscribeRoom(ctx context.Context, roomID string) (<-chan model.Message, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan model.Message, 1)
	go func() {
		defer close(ch)
		select {
		case <-time.After(2 * time.Second):
			select {
			// A fresh, unique ID each delivery: the app reconnects and
			// re-subscribes whenever this mock channel closes (below), which
			// would otherwise repeatedly deliver messages sharing one
			// hardcoded ID — harmless for rendering, but breaks anything
			// keyed by message ID (selection, flag/delete).
			case ch <- model.Message{
				ID:        fmt.Sprintf("mock-room-live-%d", time.Now().UnixNano()),
				From:      mockUsers[1],
				Body:      "incoming mock room message",
				CreatedAt: time.Now(),
			}:
			case <-ctx.Done():
			}
		case <-ctx.Done():
		}
	}()
	return ch, cancel, nil
}

// GetRoomUsers returns a couple of canned users, one flagged as admin and one
// idle (LastActivity well past the canned idleAfterMs), plus one with no
// LastActivity reported at all (always active).
func (m *MockClient) GetRoomUsers(roomID string) ([]model.RoomUser, error) {
	idleSince := time.Now().Add(-10 * time.Minute)
	return []model.RoomUser{
		{UserID: "2", Username: mockUsers[1].Username, IsChatAdmin: true, LastSeen: time.Now()},
		{UserID: "1", Username: mockUsers[0].Username, LastSeen: time.Now().Add(-30 * time.Second)},
		{UserID: "3", Username: "sleepyhead", LastSeen: time.Now(), LastActivity: &idleSince},
	}, nil
}

// AnnouncePresence returns a fixed 30s heartbeat / 3min staleness / 10min idle window.
func (m *MockClient) AnnouncePresence(roomID string, lastActivity time.Time) (heartbeatMs, staleAfterMs, idleAfterMs int, err error) {
	return 30000, 180000, 600000, nil
}

func (m *MockClient) LeaveRoomPresence(roomID string) error {
	return nil
}

// SubscribeRoomPresence returns a channel that delivers the same canned
// GetRoomUsers snapshot once after 1 second, then closes.
func (m *MockClient) SubscribeRoomPresence(ctx context.Context, roomID string, staleAfterMs int, initial []model.RoomUser) (<-chan []model.RoomUser, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan []model.RoomUser, 1)
	go func() {
		defer close(ch)
		users, _ := m.GetRoomUsers(roomID)
		select {
		case <-time.After(1 * time.Second):
			select {
			case ch <- users:
			case <-ctx.Done():
			}
		case <-ctx.Done():
		}
	}()
	return ch, cancel, nil
}

func (m *MockClient) GetConversations() ([]model.Conversation, error) {
	return []model.Conversation{
		{
			ID:            "c1",
			Participants:  []model.User{mockUsers[0], mockUsers[1]},
			LastMessage:   "we need to talk about the job",
			LastMessageAt: time.Now().Add(-1 * time.Hour),
			Messages: []model.Message{
				{ID: "dm1", From: mockUsers[1], Body: "we need to talk about the job", CreatedAt: time.Now().Add(-1 * time.Hour)},
			},
		},
	}, nil
}

func (m *MockClient) GetMessages(conversationID string, limit int, before int64) ([]model.Message, error) {
	if before > 0 {
		return nil, nil
	}
	return []model.Message{
		{ID: "dm1", From: mockUsers[1], Body: "we need to talk about the job", CreatedAt: time.Now().Add(-1 * time.Hour)},
		{ID: "dm2", From: mockUsers[0], Body: "i'm listening", CreatedAt: time.Now().Add(-55 * time.Minute)},
	}, nil
}

func (m *MockClient) DeleteMessage(conversationID, messageID string) error {
	return nil
}

func (m *MockClient) SendMessage(conversationID, body string) (string, error) {
	if body == "/help" {
		return mockHelpReply, nil
	}
	return "", nil
}

// SubscribeDMs returns a channel that delivers one fake incoming message after
// 3 seconds (to exercise the live-stream UI path), then closes.
func (m *MockClient) SubscribeDMs(ctx context.Context, convID string) (<-chan model.Message, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan model.Message, 1)
	go func() {
		defer close(ch)
		select {
		case <-time.After(3 * time.Second):
			ch <- model.Message{
				ID:        "mock-live-1",
				From:      mockUsers[1],
				Body:      "incoming mock message",
				CreatedAt: time.Now(),
			}
		case <-ctx.Done():
		}
	}()
	return ch, cancel, nil
}

// AnnounceTyping returns the documented fixed cadence (3s heartbeat / 9s staleness).
func (m *MockClient) AnnounceTyping(conversationID string) (heartbeatMs, staleAfterMs int, err error) {
	return 3000, 9000, nil
}

func (m *MockClient) ClearTyping(conversationID string) error {
	return nil
}

// SubscribeDMTyping delivers one canned "other participant is typing"
// snapshot after 2 seconds, then closes — mirrors SubscribeRoomPresence's mock.
func (m *MockClient) SubscribeDMTyping(ctx context.Context, conversationID string, staleAfterMs int) (<-chan []model.TypingUser, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan []model.TypingUser, 1)
	go func() {
		defer close(ch)
		select {
		case <-time.After(2 * time.Second):
			select {
			case ch <- []model.TypingUser{{UserID: mockUsers[1].ID, Username: mockUsers[1].Username, Timestamp: time.Now()}}:
			case <-ctx.Done():
			}
		case <-ctx.Done():
		}
	}()
	return ch, cancel, nil
}

// SubscribeUserConversations returns a channel that delivers the same canned
// GetConversations snapshot once after 1 second, then closes — mirrors
// SubscribeRoomPresence's mock.
func (m *MockClient) SubscribeUserConversations(ctx context.Context, uid string, initial []model.Conversation) (<-chan []model.Conversation, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan []model.Conversation, 1)
	go func() {
		defer close(ch)
		convs, _ := m.GetConversations()
		select {
		case <-time.After(1 * time.Second):
			select {
			case ch <- convs:
			case <-ctx.Done():
			}
		case <-ctx.Done():
		}
	}()
	return ch, cancel, nil
}

func (m *MockClient) StartConversation(recipientUsername string) (model.Conversation, error) {
	return model.Conversation{
		ID:           "c-new",
		Participants: []model.User{{Username: recipientUsername}},
	}, nil
}

func (m *MockClient) MarkCMailRead(conversationID string) error {
	return nil
}

var mockFollowing = []model.Follow{
	{ID: "fw1", FollowerID: "1", FollowedID: "2", FollowerUsername: "neuromancer", FollowedUsername: "molly_millions", CreatedAt: time.Now().Add(-48 * time.Hour)},
	{ID: "fw2", FollowerID: "1", FollowedID: "3", FollowerUsername: "neuromancer", FollowedUsername: "wintermute", CreatedAt: time.Now().Add(-72 * time.Hour)},
}

var mockFollowers = []model.Follow{
	{ID: "fw3", FollowerID: "2", FollowedID: "1", FollowerUsername: "molly_millions", FollowedUsername: "neuromancer", CreatedAt: time.Now().Add(-36 * time.Hour)},
	{ID: "fw4", FollowerID: "3", FollowedID: "1", FollowerUsername: "wintermute", FollowedUsername: "neuromancer", CreatedAt: time.Now().Add(-60 * time.Hour)},
}

func (m *MockClient) GetFollowing(cursor string) ([]model.Follow, string, error) {
	return mockFollowing, "", nil
}

func (m *MockClient) GetFollowers(cursor string) ([]model.Follow, string, error) {
	return mockFollowers, "", nil
}

func (m *MockClient) GetUserFollows(userID, followType, cursor string) ([]model.Follow, string, error) {
	if followType == "followers" {
		return mockFollowers, "", nil
	}
	return mockFollowing, "", nil
}

func (m *MockClient) Follow(followedID string) (string, error) {
	return "mock-follow-id", nil
}

func (m *MockClient) Unfollow(followID string) error {
	return nil
}

func (m *MockClient) Poke(username string) error {
	return nil
}

func (m *MockClient) GetNotes(cursor string) ([]model.Note, string, error) {
	return m.notes, "", nil
}

func (m *MockClient) CreateNote(content string, topics []string) (model.Note, error) {
	note := model.Note{
		ID:             fmt.Sprintf("note-new-%d", len(m.notes)+1),
		AuthorID:       mockUsers[0].ID,
		Content:        content,
		Topics:         topics,
		RevisionNumber: 1,
		Deleted:        false,
		CreatedAt:      time.Now(),
	}
	m.notes = append([]model.Note{note}, m.notes...)
	return note, nil
}

func (m *MockClient) UpdateNote(noteID, content string, topics []string) error {
	for i, n := range m.notes {
		if n.ID == noteID {
			m.notes[i].Content = content
			m.notes[i].Topics = topics
			m.notes[i].RevisionNumber++
			return nil
		}
	}
	return fmt.Errorf("note not found: %s", noteID)
}

func (m *MockClient) DeleteNote(noteID string) error {
	for i, n := range m.notes {
		if n.ID == noteID {
			m.notes = append(m.notes[:i], m.notes[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("note not found: %s", noteID)
}

func (m *MockClient) GetNote(noteID string) (model.Note, error) {
	for _, n := range m.notes {
		if n.ID == noteID {
			return n, nil
		}
	}
	return model.Note{}, fmt.Errorf("note not found: %s", noteID)
}

func (m *MockClient) GetNoteRevision(noteID string, revision int) (model.Note, error) {
	for _, n := range m.notes {
		if n.ID == noteID {
			// Return a copy with the requested revision number and modified content.
			copy := n
			copy.RevisionNumber = revision
			if revision < n.RevisionNumber {
				copy.Content = fmt.Sprintf("[revision %d of note %s]\n\n%s", revision, noteID, n.Content)
			}
			return copy, nil
		}
	}
	return model.Note{}, fmt.Errorf("note not found: %s", noteID)
}

var mockNoteRevisions = map[string][]model.NoteRevision{
	"note2": {
		{RevisionNumber: 2, Content: "the matrix has its roots in primitive arcade games\n\nbut what are its roots in the human condition?", Topics: []string{"history", "cyberspace"}, CreatedAt: time.Now().Add(-24 * time.Hour)},
		{RevisionNumber: 1, Content: "the matrix has its roots in primitive arcade games", Topics: []string{"history"}, CreatedAt: time.Now().Add(-48 * time.Hour)},
	},
}

func (m *MockClient) GetNoteRevisions(noteID, cursor string) ([]model.NoteRevision, string, error) {
	if revs, ok := mockNoteRevisions[noteID]; ok {
		return revs, "", nil
	}
	// For notes without explicit revision history, synthesize one revision.
	for _, n := range m.notes {
		if n.ID == noteID {
			return []model.NoteRevision{
				{RevisionNumber: n.RevisionNumber, Content: n.Content, Topics: n.Topics, CreatedAt: n.CreatedAt},
			}, "", nil
		}
	}
	return nil, "", fmt.Errorf("note not found: %s", noteID)
}

func (m *MockClient) GetUserPosts(username, cursor string) ([]model.Post, string, error) {
	feed, _, _ := m.GetFeed("")
	var posts []model.Post
	for _, p := range feed {
		if p.AuthorUsername == username {
			posts = append(posts, p)
		}
	}
	return posts, "", nil
}

func (m *MockClient) GetUserReplies(username, cursor string) ([]model.Reply, string, error) {
	replies, _ := m.GetPostReplies("")
	var userReplies []model.Reply
	for _, r := range replies {
		if r.AuthorUsername == username {
			userReplies = append(userReplies, r)
		}
	}
	return userReplies, "", nil
}

// mockContains is a case-insensitive substring match used by the search mocks.
func mockContains(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

func (m *MockClient) Search(query string) (model.SearchPreview, error) {
	users, _, _ := m.SearchUsers(query, "")
	posts, _, _ := m.SearchPosts(query, "")
	replies, _, _ := m.SearchReplies(query, "")
	return model.SearchPreview{Users: users, Posts: posts, Replies: replies}, nil
}

func (m *MockClient) SearchPosts(query, cursor string) ([]model.Post, string, error) {
	feed, _, _ := m.GetFeed("")
	var out []model.Post
	for _, p := range feed {
		if mockContains(p.Content, query) || mockContains(p.Title, query) {
			out = append(out, p)
		}
	}
	return out, "", nil
}

func (m *MockClient) SearchReplies(query, cursor string) ([]model.Reply, string, error) {
	replies, _ := m.GetPostReplies("")
	var out []model.Reply
	for _, r := range replies {
		if mockContains(r.Content, query) {
			out = append(out, r)
		}
	}
	return out, "", nil
}

func (m *MockClient) SearchUsers(query, cursor string) ([]model.User, string, error) {
	var out []model.User
	for _, u := range mockUsers {
		if mockContains(u.Username, query) || mockContains(u.DisplayName, query) || mockContains(u.Bio, query) {
			out = append(out, u)
		}
	}
	return out, "", nil
}
