package screens

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/imgview"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
	"github.com/ragnar/cyber-tui/internal/youtube"
)

// LoadJukeboxMsg asks App to load the first jukebox page for Genre ("" for all).
type LoadJukeboxMsg struct{ Genre string }

// LoadMoreJukeboxMsg asks App for the next jukebox page.
type LoadMoreJukeboxMsg struct{ Genre, Cursor string }

// OpenGenrePromptMsg asks App to open the genre filter prompt, prefilled
// with the current genre.
type OpenGenrePromptMsg struct{ Genre string }

// JukeboxModel lists feed entries with an audio attachment (GET /v1/posts?audio=1),
// like the website's Jukebox tab, optionally filtered to one genre.
type JukeboxModel struct {
	genre      string
	posts      []model.Post
	index      int
	nextCursor string
	exhausted  bool
	loading    bool // next page in flight
	fetching   bool // first page in flight
	refreshing bool
	loaded     bool

	viewport            viewport.Model
	itemOffsets         []int
	postImages          [][]postImageSlot
	width, height       int
	ready               bool
	err                 error
	relaxed             bool
	filterNSFW          bool
	mutedTopics         map[string]struct{}
	inlineImagesEnabled bool
	revealCW            bool
}

func NewJukeboxModel() JukeboxModel { return JukeboxModel{} }

func (m JukeboxModel) IsLoaded() bool { return m.loaded }

// SetFetching starts a first-page load for genre, which becomes the active one.
func (m JukeboxModel) SetFetching(genre string) JukeboxModel {
	m.genre = genre
	m.fetching = true
	m.err = nil
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

// SetPosts replaces the list with the first page for genre. A page for a
// genre that is no longer active (the filter changed while it loaded) is dropped.
func (m JukeboxModel) SetPosts(genre string, posts []model.Post, cursor string) JukeboxModel {
	if genre != m.genre {
		return m
	}
	m.err = nil
	m.posts = posts
	m.index = 0
	m.nextCursor = cursor
	m.exhausted = cursor == ""
	m.loading, m.fetching, m.refreshing = false, false, false
	m.loaded = true
	if m.ready {
		m = m.refreshContent()
		m.viewport.GotoTop()
	}
	return m
}

// AppendPosts adds the next page for genre; stale pages are dropped as in SetPosts.
func (m JukeboxModel) AppendPosts(genre string, posts []model.Post, cursor string) JukeboxModel {
	if genre != m.genre {
		return m
	}
	m.posts = append(m.posts, posts...)
	m.nextCursor = cursor
	m.exhausted = cursor == ""
	m.loading = false
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

func (m JukeboxModel) SetError(err error) JukeboxModel {
	m.err = err
	m.loading, m.fetching, m.refreshing = false, false, false
	if m.ready {
		m = m.refreshContent()
	}
	return m
}

func (m JukeboxModel) visiblePosts() []model.Post {
	if !m.filterNSFW && len(m.mutedTopics) == 0 {
		return m.posts
	}
	out := m.posts[:0:0]
	for _, p := range m.posts {
		if (m.filterNSFW && p.IsNSFW) || topicMuted(p.Topics, m.mutedTopics) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (m JukeboxModel) loadMore() (JukeboxModel, tea.Cmd) {
	if m.loading || m.fetching || m.exhausted || m.nextCursor == "" {
		return m, nil
	}
	m.loading = true
	genre, cursor := m.genre, m.nextCursor
	m = m.refreshContent()
	m.viewport.ScrollDown(1)
	return m, func() tea.Msg { return LoadMoreJukeboxMsg{Genre: genre, Cursor: cursor} }
}

// NeedsMore reports whether the visible tracks don't fill the viewport while
// a next page exists (NSFW or muted-topic filtering can hide most of a page);
// paging otherwise starts only from a keypress at the bottom.
func (m JukeboxModel) NeedsMore() bool {
	return m.ready && !m.fetching && !m.loading && !m.exhausted && m.nextCursor != "" &&
		m.viewport.TotalLineCount() <= m.viewport.Height
}

// LoadMoreIfShort loads the next page when NeedsMore.
func (m JukeboxModel) LoadMoreIfShort() (JukeboxModel, tea.Cmd) {
	if !m.NeedsMore() {
		return m, nil
	}
	return m.loadMore()
}

func (m JukeboxModel) Init() tea.Cmd { return nil }

func (m JukeboxModel) Update(msg tea.Msg) (JukeboxModel, tea.Cmd) {
	switch msg := msg.(type) {
	case SharedConfigMsg:
		m.relaxed = msg.Relaxed
		if msg.Settings.FilterNSFW != m.filterNSFW || !sameMutedSet(m.mutedTopics, msg.Settings.MutedTopics) {
			m.filterNSFW = msg.Settings.FilterNSFW
			m.mutedTopics = mutedSet(msg.Settings.MutedTopics)
			m.index = 0
		}
		m.inlineImagesEnabled = msg.InlineImagesEnabled
		m.revealCW = msg.RevealContentWarnings
		if m.ready {
			m = m.refreshContent()
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if !m.ready {
			m.viewport = viewport.New(msg.Width, m.viewportHeight())
			m.ready = true
		} else {
			m.viewport.Width = msg.Width
			m.viewport.Height = m.viewportHeight()
		}
		m = m.refreshContent()
		return m, nil

	case tea.KeyMsg:
		visible := m.visiblePosts()
		switch msg.String() {
		case "up", "k", "pgup":
			if m.index > 0 {
				step := 1
				if msg.String() == "pgup" {
					step = pageJumpItems
				}
				m.index = max(0, m.index-step)
				m = m.refreshContent()
				return m, nil
			}
			if m.fetching || m.loading || m.refreshing {
				return m, nil
			}
			m.refreshing = true
			m = m.refreshContent()
			genre := m.genre
			return m, func() tea.Msg { return LoadJukeboxMsg{Genre: genre} }

		case "down", "j", "pgdown":
			if m.index < len(visible)-1 {
				step := 1
				if msg.String() == "pgdown" {
					step = pageJumpItems
				}
				m.index = min(len(visible)-1, m.index+step)
				m = m.refreshContent()
				return m, nil
			}
			return m.loadMore()

		case "enter":
			if m.index < len(visible) {
				post := visible[m.index]
				return m, func() tea.Msg { return ShowPostMsg{Post: post} }
			}
			return m, nil

		case "f":
			genre := m.genre
			return m, func() tea.Msg { return OpenGenrePromptMsg{Genre: genre} }
		}
	}

	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	if m.ready && m.viewport.AtBottom() {
		var loadCmd tea.Cmd
		m, loadCmd = m.loadMore()
		if loadCmd != nil {
			return m, tea.Batch(cmd, loadCmd)
		}
	}
	return m, cmd
}

func (m JukeboxModel) View() string {
	if !m.ready {
		return theme.Subtle.Render("loading jukebox...")
	}
	return m.viewport.View()
}

func (m JukeboxModel) buildContent() (string, []int, [][]postImageSlot) {
	var prefix string
	startLine := 0
	if m.genre != "" {
		prefix = theme.Subtle.Render("  genre: "+m.genre) + "\n"
		startLine++
	}
	if m.fetching {
		return prefix + theme.Subtle.Render("  loading jukebox…"), nil, nil
	}
	if m.refreshing {
		prefix += theme.Subtle.Render("  refreshing…") + "\n"
		startLine++
	}
	visible := m.visiblePosts()
	if len(visible) == 0 {
		switch {
		case m.err != nil:
			return prefix + theme.Subtle.Render("  couldn't load jukebox"), nil, nil
		case m.loading || !m.exhausted:
			return prefix + listFooter(true, false), nil, nil
		case m.genre != "":
			return prefix + theme.Subtle.Render("  no tracks in genre "+m.genre), nil, nil
		}
		return prefix + theme.Subtle.Render("  no tracks yet"), nil, nil
	}

	sep, lineInc := "\n", 1
	if m.relaxed {
		sep, lineInc = "\n\n", 2
	}
	offsets := make([]int, len(visible))
	postImages := make([][]postImageSlot, len(visible))
	currentLine := startLine
	var out strings.Builder
	for i, p := range visible {
		offsets[i] = currentLine
		rendered, imgSlots := renderJukeboxCard(p, i == m.index, m.width, m.inlineImagesEnabled, m.revealCW)
		postImages[i] = imgSlots
		out.WriteString(rendered + sep)
		currentLine += lipgloss.Height(rendered) + lineInc - 1
	}
	out.WriteString(listFooter(m.loading, m.exhausted))
	return prefix + strings.TrimRight(out.String(), "\n"), offsets, postImages
}

func (m JukeboxModel) refreshContent() JukeboxModel {
	content, offsets, postImages := m.buildContent()
	m.itemOffsets = offsets
	m.postImages = postImages
	m.viewport.SetContent(content)
	return m.ensureSelectedVisible()
}

func (m JukeboxModel) ensureSelectedVisible() JukeboxModel {
	visible := m.visiblePosts()
	if !m.ready || m.index >= len(visible) || m.index >= len(m.itemOffsets) {
		return m
	}
	rendered, _ := renderJukeboxCard(visible[m.index], false, m.width, m.inlineImagesEnabled, m.revealCW)
	itemStart := m.itemOffsets[m.index]
	itemHeight := lipgloss.Height(rendered)
	itemEnd := itemStart + itemHeight - 1
	viewTop := m.viewport.YOffset
	viewBottom := viewTop + m.viewport.Height - 1
	switch {
	case itemStart < viewTop:
		m.viewport.SetYOffset(itemStart)
	case itemEnd > viewBottom && itemHeight <= m.viewport.Height:
		m.viewport.SetYOffset(itemEnd - m.viewport.Height + 1)
	case itemEnd > viewBottom:
		m.viewport.SetYOffset(itemStart)
	}
	return m
}

// SelectedPostID returns the highlighted track's post ID, or "".
func (m JukeboxModel) SelectedPostID() string {
	visible := m.visiblePosts()
	if m.index >= len(visible) {
		return ""
	}
	return visible[m.index].ID
}

// GetFocusedURLs implements URLProvider: the highlighted post's links,
// including the track's own URL.
func (m JukeboxModel) GetFocusedURLs() []string {
	visible := m.visiblePosts()
	if m.index >= len(visible) {
		return nil
	}
	p := visible[m.index]
	return append(extractURLs(p.Content), attachmentURLs(p.Attachments)...)
}

// VisibleInlineImages returns the inline image slots fully within the
// viewport; see PostDetailModel.VisibleInlineImages for the contract.
func (m JukeboxModel) VisibleInlineImages() []InlineImageSlot {
	if !m.ready || !m.inlineImagesEnabled {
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
			abs := m.itemOffsets[i] + img.Line
			if abs < top || abs+inlineImageMaxRows > bottom {
				continue
			}
			slots = append(slots, InlineImageSlot{
				URL:        img.URL,
				Row:        abs - top,
				ColIndent:  2,
				MaxCols:    jukeboxCoverCols - 2, // margin: sixel may draw wider than asked
				MaxRows:    inlineImageEncodeMaxRows,
				Key:        fmt.Sprintf("jukebox:%s:%d", p.ID, j),
				NoteOnFail: true,
			})
		}
	}
	return slots
}

func (m JukeboxModel) viewportHeight() int { return m.height - theme.ChromeHeight }

// youtubeVideoIDRe guards the thumbnail URL: ExtractVideoID accepts any
// youtu.be/<path>.
var youtubeVideoIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// jukeboxCover picks a track's cover image the way the website's coverFor
// does: the attachment's own cover, else the YouTube thumbnail, else the
// built-in music note.
func jukeboxCover(a model.Attachment) string {
	if a.Cover != "" {
		return a.Cover
	}
	// music.youtube.com is rewritten here rather than in ExtractVideoID,
	// which also gates /song and the oEmbed lookup.
	src := strings.Replace(a.Src, "://music.youtube.com/", "://www.youtube.com/", 1)
	if id, ok := youtube.ExtractVideoID(src); ok && youtubeVideoIDRe.MatchString(id) {
		return "https://img.youtube.com/vi/" + id + "/mqdefault.jpg"
	}
	return imgview.MusicNoteURL
}

const (
	// jukeboxCoverCols fits a 16:9 cover at inlineImageEncodeMaxRows rows
	// (about 21 columns with 2:1 cells).
	jukeboxCoverCols = 24
	jukeboxCoverGap  = 2
	// jukeboxMinCoverWidth is the narrowest terminal that still leaves a
	// readable text column beside the cover.
	jukeboxMinCoverWidth = 60
)

// renderJukeboxCard renders a post as a track card like the website's
// Jukebox: cover, title, artist and a meta line, but no post content. With
// a cover the card is a fixed inlineImageMaxRows tall, the band
// VisibleInlineImages requires.
func renderJukeboxCard(p model.Post, selected bool, width int, imagesOn, revealCW bool) (string, []postImageSlot) {
	inner := max(width-4, 1)
	var rows []string
	var slots []postImageSlot
	audio, ok := firstAudio(p.Attachments)
	switch {
	case cwGated(p, revealCW):
		rows = []string{cwLabel(p.ContentWarning), cwHiddenBar("enter to open", inner)}
	case !ok:
		label := p.Title
		if label == "" {
			label, _, _ = strings.Cut(strings.TrimSpace(p.Content), "\n")
		}
		rows = []string{ansi.Truncate(label, inner, "…")}
	default:
		withCover := imagesOn && width >= jukeboxMinCoverWidth
		textW := inner
		if withCover {
			textW = inner - jukeboxCoverCols - jukeboxCoverGap
		}
		if p.ContentWarning != "" {
			rows = append(rows, cwLabel(ansi.Truncate(p.ContentWarning, textW-4, "…")))
		}
		rows = append(rows, jukeboxTitleLines(audio.Title, textW)...)
		if audio.Artist != "" {
			rows = append(rows, ansi.Truncate(audio.Artist, textW, "…"))
		}
		if withCover {
			rows = append(rows, "")
		}
		rows = append(rows, jukeboxMetaLine(p, audio.Genre, textW))
		if withCover {
			pad := strings.Repeat(" ", jukeboxCoverCols+jukeboxCoverGap)
			for len(rows) < inlineImageMaxRows {
				rows = append(rows, "")
			}
			for i := range rows {
				rows[i] = pad + rows[i]
			}
			slots = []postImageSlot{{URL: jukeboxCover(audio), Line: 1}}
		}
	}
	style := theme.Border
	if selected {
		style = theme.ActiveBorder
	}
	if width-4 > 0 {
		style = style.Width(width - 2)
	}
	return style.Render(strings.Join(rows, "\n")), slots
}

func firstAudio(atts []model.Attachment) (model.Attachment, bool) {
	for _, a := range atts {
		if a.Type == "audio" {
			return a, true
		}
	}
	return model.Attachment{}, false
}

// jukeboxTitleLines wraps the track title to at most two lines, ending in
// "…" when cut.
func jukeboxTitleLines(title string, w int) []string {
	if title == "" {
		return []string{theme.Subtle.Render("untitled")}
	}
	lines := strings.Split(ansi.Wrap(title, w, ""), "\n")
	if len(lines) > 2 {
		lines = lines[:2]
		lines[1] = ansi.Truncate(strings.TrimRight(lines[1], " "), w-1, "") + "…"
	}
	for i, l := range lines {
		lines[i] = theme.Highlight.Render(strings.TrimRight(l, " "))
	}
	return lines
}

// jukeboxMetaLine renders "<genre> · from @<author> · <n> ↩", with an
// [nsfw] tag in front for NSFW posts.
func jukeboxMetaLine(p model.Post, genre string, w int) string {
	var parts []string
	if genre != "" {
		parts = append(parts, genre)
	}
	parts = append(parts, "from @"+p.AuthorUsername)
	if p.RepliesCount > 0 {
		parts = append(parts, fmt.Sprintf("%d ↩", p.RepliesCount))
	}
	var tag string
	if p.IsNSFW {
		tag = theme.Error.Render("[nsfw]") + " "
	}
	return tag + theme.Subtle.Render(ansi.Truncate(strings.Join(parts, " · "), w-lipgloss.Width(tag), "…"))
}
