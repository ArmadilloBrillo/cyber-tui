package model

import "time"

// Tokens holds the tokens returned by POST /v1/auth/login and POST /v1/auth/refresh.
type Tokens struct {
	IDToken      string
	RefreshToken string
	RTDBToken    string
	RTDBUrl      string // regional Firebase RTDB URL returned by the API; use this, never derive it
}

type User struct {
	ID                string
	Username          string
	DisplayName       string
	Email             string
	Bio               string
	WebsiteUrl        string
	WebsiteName       string
	WebsiteImageUrl   string
	PinnedPostID      string
	LocationName      string
	LocationLatitude  float64
	LocationLongitude float64
	FollowersCount    int
	FollowingCount    int
	GuildSlug         string // empty when not a guild member
	GuildID           string
	GuildName         string
	GuildIcon         string
	ProfilePictureUrl string
	IsSupporter       bool
	SupporterIcon     string
	SerialNumber      int
	PublicPostsCount  int
	HasPublicPosts    bool
	Deleted           bool // C-Mail otherUser only: the account has been deleted; other fields are best-effort
	CreatedAt         time.Time
	LastActiveAt      time.Time
	UpdatedAt         time.Time
}

// Follow maps to a record returned by GET /v1/follows.
type Follow struct {
	ID               string
	FollowerID       string
	FollowedID       string
	FollowerUsername string
	FollowedUsername string
	CreatedAt        time.Time
}

// Attachment represents a media attachment on a post or reply.
// Type is "image", "gif", or "audio". Src is always present.
// Image/gif-specific: Width, Height. Audio-specific: Origin, Artist, Title,
// Genre, Cover (set on latex tracks; YouTube tracks use the video thumbnail).
type Attachment struct {
	Type   string
	Src    string
	Width  int
	Height int
	Origin string
	Artist string
	Title  string
	Genre  string
	Cover  string
}

// Post maps to the post shape returned by GET /v1/posts.
// Author is stored as flat fields (authorId + authorUsername) matching the API response.
type Post struct {
	ID              string
	AuthorID        string
	AuthorUsername  string
	Content         string
	Title           string
	Slug            string
	GuildID         string
	GuildSlug       string
	IsGuildThread   bool
	Topics          []string
	RepliesCount    int
	BookmarksCount  int
	IsPublic        bool
	IsNSFW          bool
	ContentWarning  string // empty = none; non-empty gates title, body and attachments until revealed
	RepliesDisabled bool   // set at creation, immutable; the server rejects replies with 403
	Deleted         bool
	CreatedAt       time.Time
	EditedAt        time.Time // zero value means never edited
	Attachments     []Attachment
	Event           *Event // nil = no event
}

// Event is the optional event an entry or guild thread carries (API v0.9.5).
// UTCOffsetMinutes is the author's fixed offset, east positive; StartAt and
// EndAt are absolute instants, EndAt zero when the event has no end.
type Event struct {
	Title            string
	Location         string
	Link             string
	StartAt          time.Time
	EndAt            time.Time
	UTCOffsetMinutes int
}

// Attendance maps to GET/POST/DELETE /v1/posts/:id/attend. Open is whether
// the viewer can still attend: until EndAt, or StartAt when there is no end.
type Attendance struct {
	PostID         string
	Attending      bool
	AttendeesCount int
	Open           bool
}

// Attendee is one row of GET /v1/posts/:id/attendees.
type Attendee struct {
	UserID    string
	Username  string
	CreatedAt time.Time
}

// Reply maps to the reply shape returned by GET /v1/posts/:id/replies.
type Reply struct {
	ID             string
	PostID         string
	AuthorID       string
	AuthorUsername string
	Content        string
	ParentReplyID  string
	CreatedAt      time.Time
	EditedAt       time.Time // zero value means never edited
	Attachments    []Attachment
}

// ProfileUpdate carries the fields accepted by PATCH /v1/users/me.
// Pointer fields: only non-nil values are sent in the real HTTP client.
// websiteImageUrl was removed from this endpoint in API v0.8.7 — the
// website's own upload flow sets it now, so it isn't here.
type ProfileUpdate struct {
	Bio               *string
	DisplayName       *string
	PinnedPostID      *string
	WebsiteUrl        *string
	WebsiteName       *string
	LocationName      *string
	LocationLatitude  *float64
	LocationLongitude *float64
}

// Message, Conversation, Room are used by the RTDB chat/DM layer.
// They are not sourced from the REST API.

type Message struct {
	ID          string
	From        User
	Body        string
	CreatedAt   time.Time
	IsChatAdmin bool // CIRC only: true when From was a chat admin at send time
	IsSystem    bool // local-only notice (e.g. a /help reply); never sent to or stored by the server
	IsAction    bool // true for /me and other emote-style commands (undocumented API field);
	// Body is just the action text with no username baked in — render as "* username body *"
	Deleted bool // CIRC only: message was soft-deleted by its author; Body is "[DELETED]", render as a tombstone

	ImageUrl        string      // direct image URL attached to the message; "" when absent
	GifUrl          string      // direct animated GIF URL attached via /gif; "" when absent
	AudioAttachment *Attachment // jukebox track attached via /song; nil when absent, Type is "audio"
	Style           []string    // text-style command name(s), e.g. "rainbow", "blink"; nil when unstyled.
	// "art" is a special case, not a text style: Body is ASCII art, already base64-decoded.
}

type Conversation struct {
	ID            string
	Participants  []User
	Messages      []Message
	UnreadCount   int
	LastMessage   string
	LastMessageAt time.Time // timestamp of the most recent message; from API epoch-ms field
}

type Room struct {
	ID            string
	Slug          string
	Name          string
	LastMessageAt time.Time
	SortOrder     int
	OnlineCount   int
}

// RoomUser is a single entry in a cIRC room's presence list — from either
// GET /v1/circ/:roomId/users or the chat_presence RTDB stream.
type RoomUser struct {
	UserID      string
	Username    string
	IsChatAdmin bool
	LastSeen    time.Time
	// LastActivity is when the user last reported doing something (a
	// keystroke, a command). Nil means their client doesn't report it —
	// treat as always active, never idle.
	LastActivity *time.Time
}

// TypingUser is a single entry in a C-Mail conversation's typing indicator —
// from the dm_presence RTDB stream. Expires fast (staleAfterMs ~9s) rather
// than tracking long-lived presence like RoomUser.
type TypingUser struct {
	UserID    string
	Username  string
	Timestamp time.Time
}

// NotificationPrefs maps to the notifications sub-object in GET/PATCH /v1/settings.
type NotificationPrefs struct {
	Bookmark         bool
	Reply            bool
	Poke             bool
	EventStarting    bool
	EventAttending   bool
	EventRescheduled bool
	EventCancelled   bool
}

// Settings maps to the fields returned by GET /v1/settings.
// KeyboardBindings is an opaque JSON object — not modelled yet.
type Settings struct {
	Notifications NotificationPrefs
	// OtherNotifications holds the notifications keys the TUI does not model,
	// sent back unchanged on PATCH so a save never resets toggles set on the
	// website. Kept outside NotificationPrefs so that struct stays comparable.
	OtherNotifications   map[string]any
	FilterNSFW           bool
	ShowFollowerCount    bool
	AutoWatchOnReply     bool
	ShowGuildPostsInFeed bool
	HideAudioInFeed      bool // the server doesn't filter; the feed hides audio posts itself
	ColorNicknames       bool // colour cIRC usernames by a hash of the name
	IconTheme            string
	FollowedTopics       []string
	MutedTopics          []string
	ImagePixelSize       string // "rough", "medium", "sharp" or "crisp"; drives dither pixel size
	ImageColor           bool   // dither in colour (web-safe palette) instead of the theme fg/bg
	TimeDisplayFormat    string // "datetime", "relative", "unix", or "swatch"
	DefaultPublicPost    bool
	MutedUsersByRoom     map[string][]string // roomID -> muted usernames; server-managed via /mute commands, cIRC only
}

// Bookmark maps to the shape returned by GET /v1/bookmarks.
// Exactly one of Post or Reply is non-nil, depending on Type.
type Bookmark struct {
	ID        string
	Type      string // "post" or "reply"
	PostID    string // set when Type == "post"
	ReplyID   string // set when Type == "reply"
	Post      *Post  // embedded post content (when Type == "post")
	Reply     *Reply // embedded reply content (when Type == "reply")
	CreatedAt time.Time
}

// Topic maps to the shape returned by GET /v1/topics.
type Topic struct {
	Slug      string
	PostCount int
}

// Guild maps to the shape returned by GET /v1/guilds and GET /v1/guilds/:slug.
// IsMember and Role are only populated by the single-guild endpoint.
// ProfilePictureUrl is captured for future rendering; not currently displayed in the TUI.
type Guild struct {
	ID                string
	Name              string
	Slug              string
	Icon              string
	Bio               string
	MemberCount       int // founders + members
	ApprenticeCount   int // apprentices; missing on guilds that predate apprenticeships, treat as 0
	FounderUsername   string
	CreatedAt         time.Time
	IsMember          bool
	Role              string // "founder", "member", "apprentice", or "" (GetGuild only)
	Link              string
	LinkText          string
	ProfilePictureUrl string
}

// GuildMember represents a single membership returned by GET /v1/guilds/:slug/members.
// ProfilePictureUrl is captured for future rendering; not currently displayed in the TUI.
type GuildMember struct {
	MembershipID      string
	GuildID           string
	GuildSlug         string
	UserID            string
	Username          string
	Role              string // "founder", "member", or "apprentice"
	JoinedAt          time.Time
	DisplayName       string
	ProfilePictureUrl string
}

// GuildMembership is one entry from GET /v1/users/:username/guilds — every
// guild a user belongs to, badge guild first then apprenticeships
// oldest-first. At most 6 entries, never paginated.
type GuildMembership struct {
	GuildID           string
	Slug              string
	Name              string
	Icon              string
	ProfilePictureUrl string
	Role              string // "founder", "member", or "apprentice"
	JoinedAt          time.Time
}

// Note is a private note visible only to the author.
// RevisionNumber increments each time the note is updated via PATCH /v1/notes/:id.
type Note struct {
	ID             string
	AuthorID       string
	Content        string
	Topics         []string // max 3; sent on create/update but not returned by the list API
	RevisionNumber int
	Deleted        bool
	CreatedAt      time.Time
}

// Watch represents a thread-watch record returned by GET /v1/watches.
type Watch struct {
	ID        string // "<userId>_<postId>"
	PostID    string
	CreatedAt time.Time
}

// NoteRevision represents a single historical revision of a note,
// returned by GET /v1/notes/:id/revisions.
type NoteRevision struct {
	RevisionNumber int
	Content        string
	Topics         []string
	CreatedAt      time.Time
}

// SearchPreview is the grouped GET /v1/search?type=all response: up to 8 hits
// per category, no pagination, no total count. A category at exactly 8 hits
// may have more — drill into it via SearchPosts/SearchReplies/SearchUsers.
type SearchPreview struct {
	Users   []User
	Posts   []Post
	Replies []Reply
}

// NotificationActor is the user who triggered the notification.
type NotificationActor struct {
	ID       string
	Username string
}

// Notification maps to the shape returned by GET /v1/notifications.
// TargetID is always a post ID for navigable notifications.
// TargetType describes the notification category ("post" or "reply"); empty for poke/new_follower.
// ReplyID is set from metadata.replyId for reply/thread_reply notifications and identifies
// the specific reply to scroll to in PostDetail.
// GuildSlug is set when the activity happened inside a guild (metadata.guildSlug); it is the
// handle the UI shows as #slug. GuildName is the rarer display-name variant.
type Notification struct {
	ID                   string
	Type                 string // "reply", "reply_mention", "post_mention", "thread_reply", "new_post_friend", "new_post_following", "new_follower", "unfollowed", "bookmark", "poke", "guild_new_thread", "guild_chat_message", "chat_mention", "dm_message", "supporter_granted", "supporter_removed", "hacker_granted", "hacker_removed", "image_permission_granted", "image_permission_removed", "attachment_permission_granted", "attachment_permission_removed", "system_ban", "graffiti_mention", "moderator_granted", "moderator_removed", "moderator_permissions_changed", "api_access_granted", "api_access_removed", "edit_access_granted", "edit_access_removed", "system_ban_lifted", "post_cooldown", "rate_limit_warning", "gift_received", "gift_sent", "keyword_match", "event_starting", "event_attending", "event_rescheduled", "event_cancelled"
	Read                 bool
	CreatedAt            time.Time
	Actor                NotificationActor
	TargetID             string
	TargetType           string    // "post", "reply", or ""
	ReplyID              string    // populated for reply/thread_reply; the specific reply to highlight
	ThreadAuthorUsername string    // set for thread_reply; the original thread's author
	GuildName            string    // guild display name (seen on guild_new_thread)
	GuildSlug            string    // guild handle from metadata.guildSlug; set on guild reply/post notifications (with isGuildThread)
	PostSlug             string    // slug of the target post; enables deep-link and richer descriptions (v0.7+)
	PostAuthorUsername   string    // author of the target post; used with PostSlug for navigation (v0.7+)
	PostContent          string    // non-empty for post_mention; the text that mentioned you (v0.7+)
	ReplyContent         string    // non-empty for reply_mention; the reply text that mentioned you (v0.7+)
	RoomSlug             string    // chat_mention: metadata.roomSlug; the cIRC room to jump to
	RoomName             string    // chat_mention: metadata.roomName; display name of the room
	MessageContent       string    // non-empty for chat_mention; the chat message that mentioned you
	Reason               string    // explains system-only notifications (bans, cooldowns, rate-limit warnings, role changes, v0.8.5+); empty for actor-driven types
	MatchedKeyword       string    // non-empty for keyword_match; the configured keyword that was found
	EventTitle           string    // event_*: metadata.eventTitle
	EventStartAt         time.Time // event_*: metadata.eventStartAt (epoch ms); zero if absent
}
