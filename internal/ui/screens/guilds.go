package screens

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
)

// Message types emitted by Guilds screen to App.
type RefreshGuildsMsg struct{}

type LoadMoreGuildsMsg struct{ Cursor string }

type LoadGuildPostsMsg struct{ Slug string }

type LoadMoreGuildPostsMsg struct {
	Slug   string
	Cursor string
}

type RefreshGuildPostsMsg struct{ Slug string }

type ShowGuildPostMsg struct{ Post model.Post }

// SubmitGuildPostMsg is emitted when the user submits a new thread from the guild posts view.
type SubmitGuildPostMsg struct {
	Slug     string // guild slug
	PostSlug string // optional custom post slug; empty = server-generated
	Content  string
	Title    string
	Topics   []string
	Event    *model.Event // nil = no event
}

// LoadGuildMembersMsg is emitted when the user requests the member list for a guild.
type LoadGuildMembersMsg struct{ Slug string }

// LoadMoreGuildMembersMsg is emitted when the user scrolls to the end of the member list.
type LoadMoreGuildMembersMsg struct {
	Slug   string
	Cursor string
}

// JoinGuildMsg is emitted when the user confirms joining the active guild.
type JoinGuildMsg struct{ Slug string }

// LeaveGuildMsg is emitted when the user confirms leaving the active guild.
type LeaveGuildMsg struct{ Slug string }

// PromoteGuildMsg is emitted when the user confirms promoting an
// apprenticeship to their guild badge.
type PromoteGuildMsg struct{ Slug string }

// guildsConfirm tracks whether a join/leave confirmation prompt is active.
type guildsConfirm int

const (
	confirmNoneG guildsConfirm = iota
	confirmJoinG
	confirmLeaveG
	confirmPromoteG
)

// Internal view state for the Guilds screen.
type guildsView int

const (
	viewGuildList guildsView = iota
	viewGuildPosts
	viewGuildMembers
)

// GuildsModel is the Bubble Tea model for the guilds browser.
type GuildsModel struct {
	view guildsView

	// Guild list state
	guilds           []model.Guild
	guildIndex       int
	guildsNextCursor string
	guildsExhausted  bool

	// Guild posts state
	activeGuild        string
	activeGuildDetail  model.Guild
	guildDetailLoaded  bool
	confirming         guildsConfirm
	ownGuildSlug       string   // logged-in user's current guild membership (empty = no guild)
	ownApprenticeSlugs []string // logged-in user's apprenticed guild slugs
	posts              []model.Post
	postIndex          int
	nextCursor         string
	exhausted          bool
	loading            bool
	fetching           bool
	refreshing         bool
	loaded             bool

	// Guild members state
	members           []model.GuildMember
	memberIndex       int
	membersNextCursor string
	membersExhausted  bool

	// Compose panel for new guild threads (visible in posts view).
	panel PostComposePanel

	// Shared
	viewport          viewport.Model
	itemOffsets       []int
	width             int
	bookmarkedPostIDs map[string]struct{}
	watchedPostIDs    map[string]struct{}
	height            int
	ready             bool
	err               error
	loc               *time.Location
	relaxed           bool
	timeDisplayFormat string
	filterNSFW        bool
	mutedTopics       map[string]struct{} // Settings.MutedTopics; threads tagged with any are hidden

	// postImages is parallel to itemOffsets when view == viewGuildPosts —
	// see TopicsModel's field of the same name for the convention.
	postImages          [][]postImageSlot
	inlineImagesEnabled bool
	// imageSizeUncertain mirrors SharedConfigMsg.ImageSizeUncertain: track
	// blocks then show a text-art note instead of a cover.
	imageSizeUncertain bool
	revealCW           bool // SharedConfigMsg.RevealContentWarnings
}

// NewGuildsModel returns a zero-value GuildsModel ready for first use.
func NewGuildsModel() GuildsModel {
	return GuildsModel{
		panel: NewPostComposePanel(0),
	}
}

func (m GuildsModel) visiblePosts() []model.Post {
	if !m.filterNSFW && len(m.mutedTopics) == 0 {
		return m.posts
	}
	out := m.posts[:0:0]
	for _, p := range m.posts {
		if m.filterNSFW && p.IsNSFW {
			continue
		}
		if topicMuted(p.Topics, m.mutedTopics) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// ComposeActive reports whether the new-thread compose panel is open.
func (m GuildsModel) ComposeActive() bool { return m.panel.IsActive() }

// PanelEvent returns the new-thread panel's pending event.
func (m GuildsModel) PanelEvent() *model.Event { return m.panel.PendingEvent() }

// SetPanelEvent sets or (nil) removes the new-thread panel's pending event.
func (m GuildsModel) SetPanelEvent(e *model.Event) GuildsModel {
	m.panel = m.panel.SetPendingEvent(e)
	m.viewport.Height = m.viewportHeight()
	return m
}

// AcceptsInsertedText reports whether an InsertIconMsg would land anywhere,
// so App only opens prompts like ctrl+g's where the result is used.
func (m GuildsModel) AcceptsInsertedText() bool {
	return m.panel.IsActive() && m.panel.FreeTextFocused()
}

// ActiveGuild returns the slug of the guild whose posts are currently displayed, or "" when in list view.
func (m GuildsModel) ActiveGuild() string { return m.activeGuild }

// OpenGuild marks slug as the active guild, mirroring what pressing enter on
// a guild-list row does. Callers still need to dispatch the post-list load
// themselves (e.g. via LoadGuildPostsMsg) — this only sets the selection.
func (m GuildsModel) OpenGuild(slug string) GuildsModel {
	m.activeGuild = slug
	return m
}

// IsLoaded reports whether the guild list has been fetched at least once.
func (m GuildsModel) IsLoaded() bool { return m.loaded }

// SetFetching marks the model as loading and refreshes the loading indicator.
func (m GuildsModel) SetFetching() GuildsModel {
	m.fetching = true
	m.err = nil
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// SetGuilds replaces the guild list with a fresh page.
func (m GuildsModel) SetGuilds(items []model.Guild, cursor string) GuildsModel {
	m.err = nil
	m.guilds = sortGuildsForDisplay(items, m.ownGuildSlug, m.ownApprenticeSlugs)
	m.guildIndex = 0
	m.guildsNextCursor = cursor
	m.guildsExhausted = cursor == ""
	m.loading = false
	m.fetching = false
	m.refreshing = false
	m.loaded = true
	if m.ready {
		m = m.refreshContent()
		m.viewport.GotoTop()
	}
	return m
}

// AppendGuilds adds a pagination page to the guild list.
func (m GuildsModel) AppendGuilds(items []model.Guild, cursor string) GuildsModel {
	m.err = nil
	m.guilds = append(m.guilds, items...)
	m.guildsNextCursor = cursor
	m.guildsExhausted = cursor == ""
	m.loading = false
	m.fetching = false
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// SetGuildPosts replaces the post list for a guild and switches to posts view.
func (m GuildsModel) SetGuildPosts(posts []model.Post, cursor string) GuildsModel {
	m.err = nil
	m.posts = posts
	m.postIndex = 0
	m.nextCursor = cursor
	m.exhausted = cursor == ""
	m.loading = false
	m.fetching = false
	m.refreshing = false
	if !m.panel.IsActive() {
		m.panel = m.panel.Close()
	}
	m.view = viewGuildPosts
	if m.ready {
		m = m.refreshContent()
		m.viewport.GotoTop()
	}
	return m
}

// AppendGuildPosts adds a pagination page to the guild post list.
func (m GuildsModel) AppendGuildPosts(posts []model.Post, cursor string) GuildsModel {
	m.err = nil
	m.posts = append(m.posts, posts...)
	m.nextCursor = cursor
	m.exhausted = cursor == ""
	m.loading = false
	m.fetching = false
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// SetGuildMembers replaces the member list and switches to the members view.
func (m GuildsModel) SetGuildMembers(members []model.GuildMember, cursor string) GuildsModel {
	m.err = nil
	m.members = members
	m.memberIndex = 0
	m.membersNextCursor = cursor
	m.membersExhausted = cursor == ""
	m.loading = false
	m.fetching = false
	m.view = viewGuildMembers
	if m.ready {
		m = m.refreshContent()
		m.viewport.GotoTop()
	}
	return m
}

// AppendGuildMembers adds a pagination page to the member list.
func (m GuildsModel) AppendGuildMembers(members []model.GuildMember, cursor string) GuildsModel {
	m.err = nil
	m.members = append(m.members, members...)
	m.membersNextCursor = cursor
	m.membersExhausted = cursor == ""
	m.loading = false
	m.fetching = false
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// SetGuildDetail stores the guild detail (including IsMember and Role) fetched from
// the single-guild endpoint and marks the detail as loaded.
func (m GuildsModel) SetGuildDetail(g model.Guild) GuildsModel {
	m.activeGuildDetail = g
	m.guildDetailLoaded = true
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// GuildDetail returns the most recently fetched guild detail.
func (m GuildsModel) GuildDetail() model.Guild { return m.activeGuildDetail }

// IsDetailLoaded reports whether guild detail has been fetched for the active guild.
func (m GuildsModel) IsDetailLoaded() bool { return m.guildDetailLoaded }

// SetOwnGuildSlug updates the logged-in user's guild membership slug. Called by
// app.go after a successful join or leave so the J key guard stays current without
// requiring a full SharedConfigMsg broadcast.
func (m GuildsModel) SetOwnGuildSlug(slug string) GuildsModel {
	m.ownGuildSlug = slug
	m.guilds = sortGuildsForDisplay(m.guilds, m.ownGuildSlug, m.ownApprenticeSlugs)
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// SetOwnApprenticeSlugs updates the logged-in user's apprenticed guild slugs
// and re-sorts the already-loaded guild list. Called by app.go directly
// after fetching the user's own guild memberships, mirroring SetOwnGuildSlug.
func (m GuildsModel) SetOwnApprenticeSlugs(slugs []string) GuildsModel {
	m.ownApprenticeSlugs = slugs
	m.guilds = sortGuildsForDisplay(m.guilds, m.ownGuildSlug, m.ownApprenticeSlugs)
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// sortGuildsForDisplay floats the user's own guild to the top, followed by
// apprenticed guilds (ordered by member count), then the rest in the order
// the server returned them.
func sortGuildsForDisplay(guilds []model.Guild, ownSlug string, apprenticeSlugs []string) []model.Guild {
	apprentice := make(map[string]struct{}, len(apprenticeSlugs))
	for _, s := range apprenticeSlugs {
		apprentice[s] = struct{}{}
	}
	rank := func(g model.Guild) int {
		if ownSlug != "" && g.Slug == ownSlug {
			return 0
		}
		if _, ok := apprentice[g.Slug]; ok {
			return 1
		}
		return 2
	}
	sorted := append([]model.Guild(nil), guilds...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ri, rj := rank(sorted[i]), rank(sorted[j])
		if ri != rj {
			return ri < rj
		}
		if ri == 1 {
			return sorted[i].MemberCount > sorted[j].MemberCount
		}
		return false
	})
	return sorted
}

// HasGuild reports whether slug is present in the currently loaded guild list.
func (m GuildsModel) HasGuild(slug string) bool {
	for _, g := range m.guilds {
		if g.Slug == slug {
			return true
		}
	}
	return false
}

// InjectGuild adds a guild fetched out-of-band (e.g. the user's own guild,
// which the paginated, most-populated-first list may not reach for a while)
// so sortGuildsForDisplay can float it to the top even though normal
// pagination hasn't loaded it yet. No-op if already present.
func (m GuildsModel) InjectGuild(g model.Guild) GuildsModel {
	if m.HasGuild(g.Slug) {
		return m
	}
	m.guilds = sortGuildsForDisplay(append(m.guilds, g), m.ownGuildSlug, m.ownApprenticeSlugs)
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// isOwnGuild reports whether slug is the logged-in user's badge guild.
func (m GuildsModel) isOwnGuild(slug string) bool {
	return m.ownGuildSlug != "" && slug == m.ownGuildSlug
}

// isApprenticeGuild reports whether slug is one of the logged-in user's
// apprenticed guilds.
func (m GuildsModel) isApprenticeGuild(slug string) bool {
	return slices.Contains(m.ownApprenticeSlugs, slug)
}

// IsConfirmingJoin reports whether the join confirmation prompt is active.
func (m GuildsModel) IsConfirmingJoin() bool { return m.confirming == confirmJoinG }

// IsConfirmingLeave reports whether the leave confirmation prompt is active.
func (m GuildsModel) IsConfirmingLeave() bool { return m.confirming == confirmLeaveG }

// IsConfirmingPromote reports whether the promote confirmation prompt is active.
func (m GuildsModel) IsConfirmingPromote() bool { return m.confirming == confirmPromoteG }

// SetError stores an error and clears the loading state.
func (m GuildsModel) SetError(err error) GuildsModel {
	m.err = err
	m.loading = false
	m.fetching = false
	m.refreshing = false
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// Init satisfies tea.Model.
func (m GuildsModel) Init() tea.Cmd { return nil }

// Update handles messages for the guilds screen.
func (m GuildsModel) Update(msg tea.Msg) (GuildsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case InsertIconMsg:
		if m.panel.IsActive() {
			m.panel = m.panel.InsertText(msg.Icon)
		}
		return m, nil

	case SharedConfigMsg:
		m.panel = m.panel.SetHardBreakKey(msg.HardBreakKey)
		m.relaxed = msg.Relaxed
		if msg.Loc != nil {
			m.loc = msg.Loc
		}
		m.timeDisplayFormat = msg.Settings.TimeDisplayFormat
		if msg.Settings.FilterNSFW != m.filterNSFW {
			m.filterNSFW = msg.Settings.FilterNSFW
			m.postIndex = 0
		}
		if !sameMutedSet(m.mutedTopics, msg.Settings.MutedTopics) {
			m.mutedTopics = mutedSet(msg.Settings.MutedTopics)
			m.postIndex = 0
		}
		m.ownGuildSlug = msg.OwnGuildSlug
		m.ownApprenticeSlugs = msg.OwnApprenticeSlugs
		m.guilds = sortGuildsForDisplay(m.guilds, m.ownGuildSlug, m.ownApprenticeSlugs)
		m.inlineImagesEnabled = msg.InlineImagesEnabled
		m.imageSizeUncertain = msg.ImageSizeUncertain
		m.revealCW = msg.RevealContentWarnings
		if m.ready {
			m = m.refreshContent()
		}
		return m, nil

	case BookmarkedIDsMsg:
		m.bookmarkedPostIDs = msg.PostIDs
		if m.ready {
			m = m.refreshContent()
		}
		return m, nil

	case WatchedPostIDsMsg:
		m.watchedPostIDs = msg.PostIDs
		if m.ready {
			m = m.refreshContent()
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.panel = m.panel.SetWidth(msg.Width)
		if !m.ready {
			m.viewport = viewport.New(msg.Width, m.viewportHeight())
			m = m.refreshContent()
			m.ready = true
		} else {
			m.viewport.Width = msg.Width
			m.viewport.Height = m.viewportHeight()
			m = m.refreshContent()
		}
		return m, nil

	case ComposeSubmitMsg:
		if !m.panel.IsActive() {
			return m, nil
		}
		title := m.panel.TitleValue()
		postSlug := m.panel.SlugValue()
		topics := ParseTopics(m.panel.TopicsRaw())
		event := m.panel.PendingEvent()
		content := msg.Content
		slug := m.activeGuild
		m.panel = m.panel.Close()
		m = m.refreshContent()
		return m, func() tea.Msg {
			return SubmitGuildPostMsg{Slug: slug, PostSlug: postSlug, Content: content, Title: title, Topics: topics, Event: event}
		}

	case ComposeCancelMsg:
		m.panel = m.panel.Close()
		m = m.refreshContent()
		return m, nil

	case tea.KeyMsg:
		// Route to panel when compose is open.
		if m.panel.IsActive() {
			var cmd tea.Cmd
			m.panel, cmd = m.panel.Update(msg)
			return m, cmd
		}
		// Route to confirm handler when a join/leave prompt is active.
		if m.confirming != confirmNoneG {
			return m.handleConfirmKey(msg)
		}
		switch msg.String() {
		case "up", "k":
			if m.view == viewGuildList {
				if m.guildIndex > 0 {
					m.guildIndex--
					m = m.refreshContent()
				}
			} else if m.view == viewGuildPosts {
				if m.postIndex > 0 {
					m.postIndex--
					m = m.refreshContent()
					return m, nil
				} else if !m.loading && !m.refreshing {
					slug := m.activeGuild
					m.refreshing = true
					m = m.refreshContent()
					return m, func() tea.Msg { return RefreshGuildPostsMsg{Slug: slug} }
				}
			} else { // viewGuildMembers
				if m.memberIndex > 0 {
					m.memberIndex--
					m = m.refreshContent()
				}
			}
			return m, nil

		case "down", "j":
			if m.view == viewGuildList {
				if m.guildIndex < len(m.guilds)-1 {
					m.guildIndex++
					m = m.refreshContent()
				} else if !m.guildsExhausted && !m.loading {
					cursor := m.guildsNextCursor
					m.loading = true
					m = m.refreshContent()
					m.viewport.ScrollDown(1)
					return m, func() tea.Msg {
						return LoadMoreGuildsMsg{Cursor: cursor}
					}
				}
			} else if m.view == viewGuildPosts {
				if m.postIndex < len(m.visiblePosts())-1 {
					m.postIndex++
					m = m.refreshContent()
					return m, nil
				} else if !m.exhausted && !m.loading {
					slug, cursor := m.activeGuild, m.nextCursor
					m.loading = true
					m = m.refreshContent()
					m.viewport.ScrollDown(1)
					return m, func() tea.Msg {
						return LoadMoreGuildPostsMsg{Slug: slug, Cursor: cursor}
					}
				}
			} else { // viewGuildMembers
				if m.memberIndex < len(m.members)-1 {
					m.memberIndex++
					m = m.refreshContent()
				} else if !m.membersExhausted && !m.loading {
					slug, cursor := m.activeGuild, m.membersNextCursor
					m.loading = true
					m = m.refreshContent()
					m.viewport.ScrollDown(1)
					return m, func() tea.Msg {
						return LoadMoreGuildMembersMsg{Slug: slug, Cursor: cursor}
					}
				}
			}
			return m, nil

		case "pgup":
			if m.view == viewGuildList {
				if m.guildIndex > 0 {
					m.guildIndex = max(0, m.guildIndex-pageJumpItems)
					m = m.refreshContent()
				}
			} else if m.view == viewGuildPosts {
				if m.postIndex > 0 {
					m.postIndex = max(0, m.postIndex-pageJumpItems)
					m = m.refreshContent()
					return m, nil
				} else if !m.loading && !m.refreshing {
					slug := m.activeGuild
					m.refreshing = true
					m = m.refreshContent()
					return m, func() tea.Msg { return RefreshGuildPostsMsg{Slug: slug} }
				}
			} else { // viewGuildMembers
				if m.memberIndex > 0 {
					m.memberIndex = max(0, m.memberIndex-pageJumpItems)
					m = m.refreshContent()
				}
			}
			return m, nil

		case "pgdown":
			if m.view == viewGuildList {
				if m.guildIndex < len(m.guilds)-1 {
					m.guildIndex = min(len(m.guilds)-1, m.guildIndex+pageJumpItems)
					m = m.refreshContent()
				} else if !m.guildsExhausted && !m.loading {
					cursor := m.guildsNextCursor
					m.loading = true
					m = m.refreshContent()
					m.viewport.ScrollDown(1)
					return m, func() tea.Msg {
						return LoadMoreGuildsMsg{Cursor: cursor}
					}
				}
			} else if m.view == viewGuildPosts {
				if m.postIndex < len(m.visiblePosts())-1 {
					m.postIndex = min(len(m.visiblePosts())-1, m.postIndex+pageJumpItems)
					m = m.refreshContent()
					return m, nil
				} else if !m.exhausted && !m.loading {
					slug, cursor := m.activeGuild, m.nextCursor
					m.loading = true
					m = m.refreshContent()
					m.viewport.ScrollDown(1)
					return m, func() tea.Msg {
						return LoadMoreGuildPostsMsg{Slug: slug, Cursor: cursor}
					}
				}
			} else { // viewGuildMembers
				if m.memberIndex < len(m.members)-1 {
					m.memberIndex = min(len(m.members)-1, m.memberIndex+pageJumpItems)
					m = m.refreshContent()
				} else if !m.membersExhausted && !m.loading {
					slug, cursor := m.activeGuild, m.membersNextCursor
					m.loading = true
					m = m.refreshContent()
					m.viewport.ScrollDown(1)
					return m, func() tea.Msg {
						return LoadMoreGuildMembersMsg{Slug: slug, Cursor: cursor}
					}
				}
			}
			return m, nil

		case "enter":
			if m.view == viewGuildList {
				if len(m.guilds) > 0 && m.guildIndex < len(m.guilds) {
					slug := m.guilds[m.guildIndex].Slug
					m.activeGuild = slug
					return m, func() tea.Msg { return LoadGuildPostsMsg{Slug: slug} }
				}
			} else if m.view == viewGuildPosts {
				if visible := m.visiblePosts(); len(visible) > 0 && m.postIndex < len(visible) {
					post := visible[m.postIndex]
					return m, func() tea.Msg { return ShowGuildPostMsg{Post: post} }
				}
			} else { // viewGuildMembers
				if len(m.members) > 0 && m.memberIndex < len(m.members) {
					username := m.members[m.memberIndex].Username
					return m, func() tea.Msg { return ShowUserProfileMsg{Username: username} }
				}
			}
			return m, nil

		case "m":
			if m.view == viewGuildPosts {
				slug := m.activeGuild
				m.loading = true
				m = m.refreshContent()
				return m, func() tea.Msg { return LoadGuildMembersMsg{Slug: slug} }
			}
			return m, nil

		case "J":
			if m.view == viewGuildPosts && m.guildDetailLoaded && m.activeGuildDetail.Role == "" {
				m.confirming = confirmJoinG
				m = m.refreshContent()
			}
			return m, nil

		case "L":
			if m.view == viewGuildPosts && m.guildDetailLoaded && m.activeGuildDetail.Role != "" && m.activeGuildDetail.Role != "founder" {
				m.confirming = confirmLeaveG
				m = m.refreshContent()
			}
			return m, nil

		case "P":
			if m.view == viewGuildPosts && m.guildDetailLoaded && m.activeGuildDetail.Role == "apprentice" {
				m.confirming = confirmPromoteG
				m = m.refreshContent()
			}
			return m, nil

		case "n":
			if m.view == viewGuildPosts {
				var cmd tea.Cmd
				m.panel, cmd = m.panel.Open(false)
				m = m.refreshContent()
				return m, cmd
			}
			return m, nil

		case "esc":
			if m.view == viewGuildMembers {
				m.view = viewGuildPosts
				m.loading = false
				m.fetching = false
				m = m.refreshContent()
				return m, nil
			}
			if m.view == viewGuildPosts {
				m.view = viewGuildList
				m.activeGuild = ""
				m.activeGuildDetail = model.Guild{}
				m.guildDetailLoaded = false
				m.confirming = confirmNoneG
				m.loading = false
				m.fetching = false
				m.panel = m.panel.Close()
				m = m.refreshContent()
				m.viewport.GotoTop()
			}
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)

	if m.view == viewGuildPosts && m.viewport.AtBottom() && !m.exhausted && !m.loading {
		slug, cursor := m.activeGuild, m.nextCursor
		m.loading = true
		m = m.refreshContent()
		m.viewport.ScrollDown(1)
		return m, func() tea.Msg {
			return LoadMoreGuildPostsMsg{Slug: slug, Cursor: cursor}
		}
	}

	if m.view == viewGuildMembers && m.viewport.AtBottom() && !m.membersExhausted && !m.loading {
		slug, cursor := m.activeGuild, m.membersNextCursor
		m.loading = true
		m = m.refreshContent()
		m.viewport.ScrollDown(1)
		return m, func() tea.Msg {
			return LoadMoreGuildMembersMsg{Slug: slug, Cursor: cursor}
		}
	}

	return m, cmd
}

// View renders the guilds screen.
func (m GuildsModel) View() string {
	if !m.ready {
		return theme.Subtle.Render("loading guilds...")
	}
	if m.panel.IsActive() {
		return lipgloss.JoinVertical(lipgloss.Left,
			m.viewport.View(),
			m.panel.View(),
		)
	}
	if m.confirming != confirmNoneG {
		return lipgloss.JoinVertical(lipgloss.Left,
			m.viewport.View(),
			m.renderConfirmBar(),
		)
	}
	return m.viewport.View()
}

// BackToGuildList resets state and returns to the guild list view. Used by app.go
// after a successful leave so the screen navigates back without a keypress.
func (m GuildsModel) BackToGuildList() GuildsModel {
	m.view = viewGuildList
	m.activeGuild = ""
	m.activeGuildDetail = model.Guild{}
	m.guildDetailLoaded = false
	m.confirming = confirmNoneG
	m.loading = false
	m.fetching = false
	m.panel = m.panel.Close()
	if m.ready {
		m = m.refreshContent()
		m.viewport.GotoTop()
	}
	return m
}

func (m GuildsModel) renderConfirmBar() string {
	var content string
	switch m.confirming {
	case confirmJoinG:
		content = theme.Highlight.Render("Join "+m.activeGuildDetail.Name+"?") + "  " +
			theme.Base.Render("[y]es") + "  " +
			theme.Subtle.Render("[n]o / esc")
	case confirmPromoteG:
		content = theme.Highlight.Render("Make "+m.activeGuildDetail.Name+" your guild badge?") + "  " +
			theme.Base.Render("[y]es") + "  " +
			theme.Subtle.Render("[n]o / esc")
	default:
		content = theme.Error.Render("Leave "+m.activeGuildDetail.Name+"?") + "  " +
			theme.Base.Render("[y]es") + "  " +
			theme.Subtle.Render("[n]o / esc")
	}
	style := theme.ActiveBorder
	if m.width > 2 {
		style = style.Width(m.width - 2)
	}
	return style.Render(content)
}

func (m GuildsModel) handleConfirmKey(msg tea.KeyMsg) (GuildsModel, tea.Cmd) {
	switch msg.String() {
	case "y":
		kind := m.confirming
		m.confirming = confirmNoneG
		m = m.refreshContent()
		slug := m.activeGuild
		switch kind {
		case confirmJoinG:
			return m, func() tea.Msg { return JoinGuildMsg{Slug: slug} }
		case confirmPromoteG:
			return m, func() tea.Msg { return PromoteGuildMsg{Slug: slug} }
		default:
			return m, func() tea.Msg { return LeaveGuildMsg{Slug: slug} }
		}
	case "n", "esc":
		m.confirming = confirmNoneG
		m = m.refreshContent()
	}
	return m, nil
}

// buildContent returns the rendered viewport content, the per-item line
// offsets, and — only when view == viewGuildPosts — each post's inline
// image slots parallel to offsets (nil in the guild/member list views).
func (m GuildsModel) buildContent() (string, []int, [][]postImageSlot) {
	if m.fetching {
		return theme.Subtle.Render("  loading guilds…"), nil, nil
	}
	sep := "\n"
	lineInc := 1
	if m.relaxed {
		sep = "\n\n"
		lineInc = 2
	}

	var prefix string
	startLine := 0
	if m.refreshing {
		prefix = theme.Subtle.Render("  refreshing…") + "\n"
		startLine++
	}

	if m.view == viewGuildList {
		if len(m.guilds) == 0 {
			if m.err != nil {
				return prefix + theme.Subtle.Render("  couldn't load guilds"), nil, nil
			}
			return prefix + theme.Subtle.Render("  no guilds yet"), nil, nil
		}
		offsets := make([]int, len(m.guilds))
		currentLine := startLine
		var out string
		for i := range m.guilds {
			offsets[i] = currentLine
			rendered := m.renderGuildItem(i)
			out += rendered + sep
			currentLine += lipgloss.Height(rendered) + lineInc - 1
		}
		out += listFooter(m.loading, m.guildsExhausted && len(m.guilds) > 0)
		return prefix + strings.TrimRight(out, "\n"), offsets, nil
	}

	if m.view == viewGuildMembers {
		if len(m.members) == 0 {
			if m.err != nil {
				return prefix + theme.Subtle.Render("  couldn't load members"), nil, nil
			}
			return prefix + theme.Subtle.Render("  no members"), nil, nil
		}
		offsets := make([]int, len(m.members))
		currentLine := startLine
		var out string
		for i := range m.members {
			offsets[i] = currentLine
			rendered := m.renderMemberItem(m.members[i], i == m.memberIndex)
			out += rendered + sep
			currentLine += lipgloss.Height(rendered) + lineInc - 1
		}
		out += listFooter(m.loading, m.membersExhausted && len(m.members) > 0)
		return prefix + strings.TrimRight(out, "\n"), offsets, nil
	}

	// viewGuildPosts
	if len(m.posts) == 0 {
		if m.err != nil {
			return prefix + theme.Subtle.Render("  couldn't load threads"), nil, nil
		}
		return prefix + theme.Subtle.Render("  no threads"), nil, nil
	}
	visible := m.visiblePosts()
	offsets := make([]int, len(visible))
	postImages := make([][]postImageSlot, len(visible))
	currentLine := startLine
	var out string
	for i, p := range visible {
		offsets[i] = currentLine
		rendered, imgSlots := m.renderPostItem(p, i == m.postIndex)
		postImages[i] = imgSlots
		out += rendered + sep
		currentLine += lipgloss.Height(rendered) + lineInc - 1
	}
	out += listFooter(m.loading, m.exhausted)
	return prefix + strings.TrimRight(out, "\n"), offsets, postImages
}

// isEmojiIcon reports whether s contains a non-ASCII character, i.e. is an
// emoji rather than a plain icon name like "code-filled".
func isEmojiIcon(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}

// guildIcon returns the icon string if it contains non-ASCII characters (i.e. an
// emoji), or "◆" when the API has returned a plain icon name like "code-filled".
func guildIcon(s string) string {
	if isEmojiIcon(s) {
		return s
	}
	return "◆"
}

func (m GuildsModel) renderGuildItem(index int) string {
	if index < 0 || index >= len(m.guilds) {
		return ""
	}

	guild := m.guilds[index]
	isSelected := index == m.guildIndex
	innerWidth := m.width - 4

	subtleStyle := theme.Subtle
	if isSelected {
		subtleStyle = theme.Base
	}

	isOwn := m.isOwnGuild(guild.Slug)
	isApprentice := !isOwn && m.isApprenticeGuild(guild.Slug)

	iconStr := guildIcon(guild.Icon)
	if iconStr == "◆" {
		switch {
		case isOwn:
			iconStr = "★"
		case isApprentice:
			iconStr = "☆"
		}
	}
	icon := subtleStyle.Render(iconStr) + " "
	iconW := lipgloss.Width(icon)

	nameStyle := theme.Base
	if isSelected {
		nameStyle = theme.Highlight
	}
	nameStr := nameStyle.Render(guild.Name)
	countStr := subtleStyle.Render(fmt.Sprintf("%d members", guild.MemberCount))
	countW := lipgloss.Width(countStr)

	var line1 string
	if innerWidth > 0 {
		gap := innerWidth - iconW - lipgloss.Width(nameStr) - countW
		if gap > 0 {
			line1 = icon + nameStr + strings.Repeat(" ", gap) + countStr
		} else {
			line1 = icon + nameStr
		}
	} else {
		line1 = icon + nameStr
	}

	content := line1
	if guild.Bio != "" && innerWidth > 0 {
		bioW := innerWidth - iconW - countW - 2
		if bioW > 0 {
			indent := strings.Repeat(" ", iconW)
			content += "\n" + indent + subtleStyle.Render(truncateStr(guild.Bio, bioW))
		}
	}

	boxStyle := theme.Border
	if isSelected {
		boxStyle = theme.ActiveBorder
	}
	if innerWidth > 0 {
		boxStyle = boxStyle.Width(m.width - 2)
	}
	return boxStyle.Render(content)
}

func (m GuildsModel) renderMemberItem(mem model.GuildMember, selected bool) string {
	innerWidth := m.width - 4

	iconStr := "•"
	switch mem.Role {
	case "founder":
		iconStr = "◆"
	case "apprentice":
		iconStr = "◇"
	}
	icon := theme.Subtle.Render(iconStr) + " "

	nameStyle := theme.Base
	if selected {
		nameStyle = theme.Highlight
	}
	nameStr := nameStyle.Render("@" + mem.Username)

	roleStr := theme.Subtle.Render(mem.Role)
	joinedStr := theme.Subtle.Render(displayTime(mem.JoinedAt, m.location(), m.timeDisplayFormat, true))
	right := roleStr + "  " + joinedStr

	var line string
	if innerWidth > 0 {
		gap := innerWidth - lipgloss.Width(icon) - lipgloss.Width(nameStr) - lipgloss.Width(right)
		if gap > 0 {
			line = icon + nameStr + strings.Repeat(" ", gap) + right
		} else {
			line = icon + nameStr
		}
	} else {
		line = icon + nameStr
	}

	boxStyle := theme.Border
	if selected {
		boxStyle = theme.ActiveBorder
	}
	if innerWidth > 0 {
		boxStyle = boxStyle.Width(m.width - 2)
	}
	return boxStyle.Render(line)
}

func (m GuildsModel) renderPostItem(p model.Post, selected bool) (string, []postImageSlot) {
	_, bookmarked := m.bookmarkedPostIDs[p.ID]
	_, watched := m.watchedPostIDs[p.ID]
	return RenderPost(p, selected, bookmarked, watched, m.width, m.location(), m.timeDisplayFormat, postMaxBodyLines, m.inlineImagesEnabled, m.imageSizeUncertain, m.revealCW)
}

func (m GuildsModel) refreshContent() GuildsModel {
	m.viewport.Height = m.viewportHeight()
	content, offsets, postImages := m.buildContent()
	m.itemOffsets = offsets
	m.postImages = postImages
	m.viewport.SetContent(content)
	return m.ensureSelectedVisible()
}

// SelectedPostID returns the ID of the currently selected guild post, or ""
// when not browsing guild posts or nothing is selected — used by App to
// detect a selection-only move (see FeedModel.SelectedPostID's doc comment).
func (m GuildsModel) SelectedPostID() string {
	if m.view != viewGuildPosts {
		return ""
	}
	visible := m.visiblePosts()
	if m.postIndex < 0 || m.postIndex >= len(visible) {
		return ""
	}
	return visible[m.postIndex].ID
}

// VisibleInlineImages returns the inline image slots currently fully within
// the viewport, top to bottom, across every visible guild post — see
// PostDetailModel.VisibleInlineImages for the full contract.
// VisibleInlineImages does not cover the guild list's own icon glyph
// (renderGuildItem's "◆"/★/☆ fallback): Guild.Icon values are confirmed live
// (GET /v1/guilds) to be Unicode/CLDR emoji character names or an
// unidentified "dinkie-icons:" set, not a resolvable badge-icon code — see
// userBadgeCodes' doc comment and docs/00-api-backlog.md.
func (m GuildsModel) VisibleInlineImages() []InlineImageSlot {
	if !m.ready || !m.inlineImagesEnabled || m.view != viewGuildPosts {
		return nil
	}
	visible := m.visiblePosts()
	top, bottom := m.viewport.YOffset, m.viewport.YOffset+m.viewport.Height

	var slots []InlineImageSlot
	for i, p := range visible {
		if i >= len(m.postImages) || i >= len(m.itemOffsets) {
			continue
		}
		for j, img := range m.postImages[i] {
			if s, ok := visibleSlot(img, j, m.itemOffsets[i]+img.Line, top, bottom, 0, m.width, "guildpost:"+p.ID); ok {
				slots = append(slots, s)
			}
		}
	}
	return slots
}

func (m GuildsModel) ensureSelectedVisible() GuildsModel {
	if !m.ready || len(m.itemOffsets) == 0 {
		return m
	}

	var selectedIndex int
	var itemHeight int
	if m.view == viewGuildList {
		selectedIndex = m.guildIndex
		if selectedIndex >= len(m.guilds) {
			return m
		}
		itemHeight = lipgloss.Height(m.renderGuildItem(selectedIndex))
	} else if m.view == viewGuildMembers {
		selectedIndex = m.memberIndex
		if selectedIndex >= len(m.members) {
			return m
		}
		itemHeight = lipgloss.Height(m.renderMemberItem(m.members[selectedIndex], false))
	} else {
		visible := m.visiblePosts()
		selectedIndex = m.postIndex
		if selectedIndex >= len(visible) {
			return m
		}
		rendered, _ := m.renderPostItem(visible[selectedIndex], false)
		itemHeight = lipgloss.Height(rendered)
	}

	if selectedIndex >= len(m.itemOffsets) {
		return m
	}

	itemStart := m.itemOffsets[selectedIndex]
	itemEnd := itemStart + itemHeight - 1

	viewTop := m.viewport.YOffset
	viewBottom := viewTop + m.viewport.Height - 1

	if itemStart < viewTop {
		m.viewport.SetYOffset(itemStart)
	} else if itemEnd > viewBottom {
		if itemHeight <= m.viewport.Height {
			m.viewport.SetYOffset(itemEnd - m.viewport.Height + 1)
		} else {
			m.viewport.SetYOffset(itemStart)
		}
	}
	return m
}

func (m GuildsModel) viewportHeight() int {
	h := m.height - theme.ChromeHeight
	if m.panel.IsActive() {
		h -= m.panel.PanelHeight()
	} else if m.confirming != confirmNoneG {
		h -= 3 // confirm prompt: border-top + content + border-bottom
	}
	if h < 1 {
		h = 1
	}
	return h
}

func (m GuildsModel) location() *time.Location {
	if m.loc == nil {
		return time.UTC
	}
	return m.loc
}

// IsBrowsingGuild reports whether the user is viewing a specific guild's threads or members.
func (m GuildsModel) IsBrowsingGuild() bool { return m.activeGuild != "" }

// IsBrowsingMembers reports whether the member list is the active view.
func (m GuildsModel) IsBrowsingMembers() bool { return m.view == viewGuildMembers }

// GetFocusedURLs implements URLProvider. Returns the guild link when browsing
// the guild list, URLs from the selected post when in post-list view.
func (m GuildsModel) GetFocusedURLs() []string {
	if m.view == viewGuildList && len(m.guilds) > 0 && m.guildIndex < len(m.guilds) {
		if link := m.guilds[m.guildIndex].Link; link != "" {
			return []string{link}
		}
		return nil
	}
	if m.view != viewGuildPosts {
		return nil
	}
	visible := m.visiblePosts()
	if m.postIndex < 0 || m.postIndex >= len(visible) {
		return nil
	}
	p := visible[m.postIndex]
	return append(extractURLs(p.Content), attachmentURLs(p.Attachments)...)
}
