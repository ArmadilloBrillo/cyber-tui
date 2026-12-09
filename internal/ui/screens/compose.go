package screens

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
)

// ValidateSlug returns nil for empty slugs (server will generate one) and for
// valid custom slugs. A valid slug is lowercase letters, digits, and hyphens only, max 60 chars.
func ValidateSlug(s string) error {
	if s == "" {
		return nil
	}
	if len([]rune(s)) > 60 {
		return fmt.Errorf("slug too long (max 60 chars)")
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return fmt.Errorf("slug: only a-z, 0-9, hyphens allowed")
		}
	}
	return nil
}

const (
	composeMinLines = 3
	composeMaxLines = 8
)

// ComposeSubmitMsg is emitted when the user presses Ctrl+Enter to send.
type ComposeSubmitMsg struct{ Content string }

// ComposeSaveAsNoteMsg is emitted from the new-post composer when the user
// presses Ctrl+D to divert what they've written into a private Journal note
// instead of publishing it to the feed. Only fired in create mode (not when
// editing an existing post) and only when the body is non-empty.
type ComposeSaveAsNoteMsg struct{ Content string }

// ComposeCancelMsg is emitted when the user presses Esc to cancel.
type ComposeCancelMsg struct{}

// SetComposeValueMsg replaces the entire value of whatever single-line
// compose input is focused, cursor moved to the end — unlike InsertIconMsg,
// which inserts at the cursor and is meant to blend into typed text. Used
// for ctrl+g attaching a GIF to a circ/C-Mail message: `/gif <url>` must be
// the message's entire content to be recognized as a command, so it
// replaces rather than merges with whatever was already typed.
type SetComposeValueMsg struct{ Value string }

// ComposeModel is a reusable expanding multi-line text editor.
// Embed it in any screen that needs a compose area.
//   - Enter inserts a paragraph break (\n\n → <p> on the website)
//   - Ctrl+S submits (emits ComposeSubmitMsg)
//   - Esc cancels (emits ComposeCancelMsg)
type ComposeModel struct {
	textarea     textarea.Model
	context      string // label shown above the editor, e.g. "reply to @username"
	active       bool
	focused      bool // true = active border; false = dimmed border (topics input has focus)
	width        int
	contentLines int // current textarea height in lines, clamped [composeMinLines, composeMaxLines]
	hardBreak    string
}

// NewComposeModel creates a ComposeModel. Width is set correctly when the first
// WindowSizeMsg arrives (compose.SetWidth is called by the host screen).
func NewComposeModel(width int) ComposeModel {
	ta := textarea.New()
	// View re-Focuses the textarea every render (which resets Blink), so a blinking
	// cursor never actually blinks but still costs a cancelled-blink message per key.
	ta.Cursor.SetMode(cursor.CursorStatic)
	ta.CharLimit = 32768
	ta.ShowLineNumbers = false
	innerW := width - 4
	if innerW < 1 {
		innerW = 1
	}
	ta.SetWidth(innerW)
	ta.SetHeight(composeMinLines)
	ta.Placeholder = "write your reply…"
	return ComposeModel{
		textarea:     ta,
		width:        width,
		contentLines: composeMinLines,
		hardBreak:    DefaultHardBreakKey,
	}
}

// SetFocused controls whether the compose box renders with the active border
// (focused=true) or the dimmed border (focused=false), and blurs/focuses the
// underlying textarea so the cursor hides when another input takes over.
func (m ComposeModel) SetFocused(focused bool) (ComposeModel, tea.Cmd) {
	m.focused = focused
	if focused {
		cmd := m.textarea.Focus()
		return m, cmd
	}
	m.textarea.Blur()
	return m, nil
}

// Open prepares the compose box: sets the context label, clears content,
// resets height to minimum, and focuses the textarea.
// Returns the updated model and a Cmd that starts the cursor blink animation.
func (m ComposeModel) Open(ctx, placeholder string) (ComposeModel, tea.Cmd) {
	m.context = ctx
	m.active = true
	m.focused = true
	m.contentLines = composeMinLines
	m.textarea.Placeholder = placeholder
	m.textarea.SetValue("")
	m.textarea.SetHeight(composeMinLines)
	cmd := m.textarea.Focus()
	return m, cmd
}

// OpenWithContent is like Open but pre-fills the textarea with existing content.
// Use this when editing rather than creating (e.g. bio editing).
func (m ComposeModel) OpenWithContent(ctx, placeholder, content string) (ComposeModel, tea.Cmd) {
	m, cmd := m.Open(ctx, placeholder)
	m.textarea.SetValue(content)
	m = m.recalcHeight() // must assign — value receiver returns updated copy
	return m, cmd
}

// GotoStart moves the textarea cursor to the beginning of the content and
// scrolls the internal viewport to show line 1. Call this after OpenWithContent
// when the editor should open at the top of the note rather than the bottom.
func (m ComposeModel) GotoStart() ComposeModel {
	m.textarea, _ = m.textarea.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
	return m
}

// Close blurs the textarea and marks the compose box inactive.
func (m ComposeModel) Close() ComposeModel {
	m.active = false
	m.textarea.Blur()
	return m
}

// IsActive reports whether the compose box is open and focused.
func (m ComposeModel) IsActive() bool { return m.active }

// SetContext replaces the label shown above the editor — used to append a
// pending-attachment note (e.g. PostDetail's reply compose showing "song
// <artist> — <title>" after ctrl+j) without reopening the box.
func (m ComposeModel) SetContext(ctx string) ComposeModel {
	m.context = ctx
	return m
}

// Content returns the current textarea value.
func (m ComposeModel) Content() string { return m.textarea.Value() }

// InsertText inserts s at the textarea's cursor position (e.g. an icon
// picked from the Ctrl+] icon picker).
func (m ComposeModel) InsertText(s string) ComposeModel {
	m.textarea.InsertString(s)
	return m
}

// BoxHeight returns the total number of terminal rows this component renders:
// 2 border rows + 1 context label row + contentLines textarea rows.
func (m ComposeModel) BoxHeight() int { return m.contentLines + 3 }

// SetCharLimit sets the maximum number of characters the textarea will accept.
func (m ComposeModel) SetCharLimit(n int) ComposeModel {
	m.textarea.CharLimit = n
	return m
}

// SetHardBreakKey sets the key that inserts a hard line break. An
// empty or invalid value falls back to the default.
func (m ComposeModel) SetHardBreakKey(key string) ComposeModel {
	m.hardBreak = resolveHardBreakKey(key)
	return m
}

// SetWidth resizes the compose area to fit the new terminal width.
func (m ComposeModel) SetWidth(w int) ComposeModel {
	m.width = w
	innerW := w - 4
	if innerW < 1 {
		innerW = 1
	}
	m.textarea.SetWidth(innerW)
	return m
}

// Update handles key events and delegates to textarea.
// ComposeSubmitMsg and ComposeCancelMsg are returned as commands (not inline) so
// the host screen receives them as Bubble Tea messages in its own Update loop.
func (m ComposeModel) Update(msg tea.Msg) (ComposeModel, tea.Cmd) {
	if !m.active {
		return m, nil
	}

	if km, ok := msg.(tea.KeyMsg); ok {
		var keep bool
		km, keep = filterAmbiguousKeyMsg(convertPaste(km))
		if !keep {
			return m, nil
		}
		msg = km
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		if key.String() == m.hardBreak {
			m.textarea = insertHardBreak(m.textarea)
			return m.recalcHeight(), nil
		}
		switch key.String() {
		case "ctrl+s":
			content := m.textarea.Value()
			return m, func() tea.Msg { return ComposeSubmitMsg{Content: content} }
		case "esc":
			return m, func() tea.Msg { return ComposeCancelMsg{} }
		case "enter":
			// Paragraph break: insert \n\n so the website renderer (GFM breaks: true)
			// wraps this in <p> tags, matching the website's own Enter behaviour.
			// shift+enter cannot be told apart from enter without the Kitty keyboard
			// protocol, so hard line breaks use the configurable hard-break key.
			m.textarea, _ = m.textarea.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m.textarea, _ = m.textarea.Update(tea.KeyMsg{Type: tea.KeyEnter})
			return m.recalcHeight(), nil
		}
	}

	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	return m.recalcHeight(), cmd
}

// recalcHeight adjusts contentLines and the textarea height to fit the current
// content, clamped to [composeMinLines, composeMaxLines].
func (m ComposeModel) recalcHeight() ComposeModel {
	lines := strings.Count(m.textarea.Value(), "\n") + 1
	newLines := lines
	if newLines < composeMinLines {
		newLines = composeMinLines
	}
	if newLines > composeMaxLines {
		newLines = composeMaxLines
	}
	if newLines != m.contentLines {
		growing := newLines > m.contentLines
		m.contentLines = newLines
		m.textarea.SetHeight(newLines)
		// When the editor grows, the new height fits all content —
		// viewport.YOffset must be 0. SetHeight only updates the height; it
		// leaves the internal viewport's YOffset stale from the previous scroll.
		// Skipped on shrink to avoid touching the view while the user is
		// deleting content mid-text.
		if growing {
			m.textarea = resetTextareaView(m.textarea)
		}
	}
	return m
}

// View renders the compose box. Returns an empty string when not active.
func (m ComposeModel) View() string {
	if !m.active {
		return ""
	}
	m.textarea.FocusedStyle.Text = theme.Base
	m.textarea.FocusedStyle.CursorLine = theme.Base
	m.textarea.BlurredStyle.Text = theme.Base
	m.textarea.BlurredStyle.CursorLine = theme.Base
	m.textarea.FocusedStyle.Placeholder = theme.Subtle
	m.textarea.BlurredStyle.Placeholder = theme.Subtle
	if m.textarea.Focused() {
		_ = (&m.textarea).Focus()
	} else {
		(&m.textarea).Blur()
	}
	inner := lipgloss.JoinVertical(lipgloss.Left,
		theme.Subtle.Render(m.context),
		m.textarea.View(),
	)
	boxStyle := theme.Border
	if m.focused {
		boxStyle = theme.ActiveBorder
	}
	if m.width > 2 {
		boxStyle = boxStyle.Width(m.width - 2)
	}
	return boxStyle.Render(inner)
}

// postField identifies which input has focus inside a PostComposePanel.
type postField int

const (
	postFieldTitle postField = iota
	postFieldSlug
	postFieldCW
	postFieldBody
	postFieldTopics
	postFieldPublic
	postFieldNSFW
	postFieldBork
	postFieldNoReplies
	postFieldCount
)

// PostComposePanel is a unified single-box compose panel for new posts.
// It combines title, body, and topics inputs with public/NSFW toggles
// into a single bordered panel. Tab cycles through all fields; Space
// toggles the public, NSFW and bork checkboxes.
type PostComposePanel struct {
	titleInput  textinput.Model
	slugInput   textinput.Model
	cwInput     textinput.Model
	textarea    textarea.Model
	topicsInput textinput.Model
	slugError   string
	isPublic    bool
	isNSFW      bool
	isBork      bool
	noReplies   bool
	focus       postField
	active      bool
	editing     bool // true when editing an existing post rather than creating one
	width       int
	bodyLines   int
	hardBreak   string

	// attachmentTouched distinguishes "never touched this session" from
	// "explicitly cleared" so an edit submit can tell whether to send the
	// attachments field at all (see SubmitPostEditMsg) — an edit that never
	// touches attachments must not silently wipe an existing one.
	attachmentTouched bool
	// pendingAudio is a pending audio (YouTube) attachment, set via ctrl+j
	// (see app.go's submitSongPrompt) — the post/reply equivalent of cIRC's
	// /song. Confirmed live that the API accepts a "audio"-type attachment
	// on posts/replies with no width/height (docs/00-api-backlog.md).
	pendingAudio *model.Attachment
	// otherAttachments holds every attachment OpenForEdit found on the post
	// besides the one it loaded into pendingAudio (e.g. a legacy image
	// attachment from before API v0.8.7 removed image-attach support) —
	// carried through untouched so a submit that sends the attachments field
	// (attachmentTouched) re-includes them instead of dropping them, since
	// the API replaces the whole array wholesale.
	otherAttachments []model.Attachment

	// pendingEvent is the event set via the ctrl+e modal. originalEvent is
	// the post's event as loaded by OpenForEdit. eventTouched tells an edit
	// submit whether to send the event field at all, like attachmentTouched.
	pendingEvent  *model.Event
	originalEvent *model.Event
	eventTouched  bool

	// submitting is true from the moment a submit (Ctrl+S publish or Ctrl+D
	// save-as-note) is dispatched until the App reports success or failure.
	// The panel stays open and populated the whole time so a failed publish
	// drops the user back into their work; Ctrl+S/Ctrl+D/Esc are ignored
	// while it's set to prevent a double-submit.
	submitting bool
}

func NewPostComposePanel(width int) PostComposePanel {
	ti := textinput.New()
	ti.Placeholder = "title (optional)"
	ti.Prompt = "" // the row label acts as the prompt

	sl := textinput.New()
	sl.Placeholder = "slug (optional — a-z 0-9 hyphens, max 60)"
	sl.Prompt = ""
	sl.CharLimit = 60

	cw := textinput.New()
	cw.Placeholder = "content warning (optional, max 60)"
	cw.Prompt = ""
	cw.CharLimit = 60

	ta := textarea.New()
	// View re-Focuses the textarea every render (which resets Blink), so a blinking
	// cursor never actually blinks but still costs a cancelled-blink message per key.
	ta.Cursor.SetMode(cursor.CursorStatic)
	ta.CharLimit = 32768
	ta.ShowLineNumbers = false
	ta.Placeholder = "what's on your mind…"
	// ctrl+e opens the event modal instead.
	ta.KeyMap.LineEnd = key.NewBinding(key.WithKeys("end"), key.WithHelp("end", "line end"))

	top := textinput.New()
	top.Placeholder = "go, my topic, …  max 3"
	top.Prompt = "" // the row label acts as the prompt

	m := PostComposePanel{
		titleInput:  ti,
		slugInput:   sl,
		cwInput:     cw,
		textarea:    ta,
		topicsInput: top,
		bodyLines:   composeMinLines,
		hardBreak:   DefaultHardBreakKey,
	}
	return m.SetWidth(width)
}

// Open resets all fields and opens the panel with focus on the title input.
func (m PostComposePanel) Open(defaultPublic bool) (PostComposePanel, tea.Cmd) {
	m.active = true
	m.submitting = false
	m.focus = postFieldTitle
	m.isPublic = defaultPublic
	m.isNSFW = false
	m.isBork = false
	m.noReplies = false
	m = m.SetWidth(m.width) // toggles row width depends on m.editing
	m.titleInput.SetValue("")
	m.slugInput.SetValue("")
	m.slugError = ""
	m.cwInput.SetValue("")
	m.topicsInput.SetValue("")
	m.textarea.SetValue("")
	m.bodyLines = composeMinLines
	m.textarea.SetHeight(composeMinLines)
	m.attachmentTouched = false
	m.pendingAudio = nil
	m.otherAttachments = nil
	m.pendingEvent, m.originalEvent, m.eventTouched = nil, nil, false
	m.textarea.Blur()
	m.slugInput.Blur()
	m.cwInput.Blur()
	m.topicsInput.Blur()
	return m, m.titleInput.Focus()
}

// OpenForEdit pre-fills the panel with an existing post's fields and opens it
// in edit mode: the slug field (immutable once published) is removed from the
// tab cycle and hidden from view. Focus starts on the body, the most likely
// thing to be corrected.
func (m PostComposePanel) OpenForEdit(post model.Post) (PostComposePanel, tea.Cmd) {
	m.active = true
	m.submitting = false
	m.editing = true
	m.focus = postFieldBody
	m.isPublic = post.IsPublic
	m.isNSFW = post.IsNSFW
	m.isBork = false
	m.noReplies = false
	m = m.SetWidth(m.width) // toggles row width depends on m.editing
	m.titleInput.SetValue(post.Title)
	m.slugInput.SetValue("")
	m.slugError = ""
	m.cwInput.SetValue(post.ContentWarning)
	// The server manages the events topic; never show or resend it.
	m.topicsInput.SetValue(strings.Join(slices.DeleteFunc(slices.Clone(post.Topics), func(t string) bool { return t == "events" }), ", "))
	m.textarea.SetValue(post.Content)
	m.pendingEvent, m.originalEvent, m.eventTouched = post.Event, post.Event, false
	m.attachmentTouched = false
	m.pendingAudio = nil
	m.otherAttachments = nil
	for _, a := range post.Attachments {
		if m.pendingAudio == nil && a.Type == "audio" {
			attCopy := a
			m.pendingAudio = &attCopy
			continue
		}
		m.otherAttachments = append(m.otherAttachments, a)
	}
	m.titleInput.Blur()
	m.slugInput.Blur()
	m.cwInput.Blur()
	m.topicsInput.Blur()
	// Force textarea height back to the baseline before growing it to fit the
	// pre-filled content — recalcBodyHeight short-circuits when its computed
	// line count already equals m.bodyLines, which would otherwise leave the
	// textarea's actual rendered height wherever it was left (library default,
	// or stale from a previous session), desynced from what PanelHeight reports.
	m.bodyLines = composeMinLines
	m.textarea.SetHeight(composeMinLines)
	m = m.recalcBodyHeight()
	return m, m.textarea.Focus()
}

// Close blurs all inputs and marks the panel inactive.
func (m PostComposePanel) Close() PostComposePanel {
	m.active = false
	m.submitting = false
	m.editing = false
	m.focus = postFieldTitle
	m.titleInput.SetValue("")
	m.titleInput.Blur()
	m.slugInput.SetValue("")
	m.slugInput.Blur()
	m.slugError = ""
	m.cwInput.SetValue("")
	m.cwInput.Blur()
	m.textarea.SetValue("")
	m.textarea.Blur()
	m.topicsInput.Blur()
	m.attachmentTouched = false
	m.pendingAudio = nil
	m.otherAttachments = nil
	m.pendingEvent, m.originalEvent, m.eventTouched = nil, nil, false
	return m
}

func (m PostComposePanel) IsActive() bool  { return m.active }
func (m PostComposePanel) Content() string { return m.textarea.Value() }

func (m PostComposePanel) AttachmentTouched() bool { return m.attachmentTouched }

// MarkSubmitting / ClearSubmitting / IsSubmitting track the in-flight window
// between dispatching a submit and the App reporting the outcome — see the
// submitting field.
func (m PostComposePanel) MarkSubmitting() PostComposePanel  { m.submitting = true; return m }
func (m PostComposePanel) ClearSubmitting() PostComposePanel { m.submitting = false; return m }
func (m PostComposePanel) IsSubmitting() bool                { return m.submitting }

// SetPendingAudio sets (or, given nil, clears) the pending audio (YouTube)
// attachment built by the ctrl+j song prompt, and marks attachments touched
// — see the struct's attachmentTouched doc.
func (m PostComposePanel) SetPendingAudio(a *model.Attachment) PostComposePanel {
	m.pendingAudio = a
	m.attachmentTouched = true
	return m
}

func (m PostComposePanel) PendingAudio() *model.Attachment { return m.pendingAudio }

// SetPendingEvent sets (or, given nil, removes) the event built by the
// ctrl+e modal. Removing an event the post never had leaves the edit
// untouched so it does not send "event": null for nothing.
func (m PostComposePanel) SetPendingEvent(e *model.Event) PostComposePanel {
	m.pendingEvent = e
	m.eventTouched = e != nil || m.originalEvent != nil
	return m
}

// PendingEvent returns the event to submit; nil means none.
func (m PostComposePanel) PendingEvent() *model.Event { return m.pendingEvent }

// OriginalEvent returns the post's event as loaded by OpenForEdit.
func (m PostComposePanel) OriginalEvent() *model.Event { return m.originalEvent }

// EventTouched reports whether an edit submit should send the event field.
func (m PostComposePanel) EventTouched() bool { return m.eventTouched }

// OtherAttachments returns every attachment OpenForEdit found on the post
// besides the one tracked by PendingAudio — see the struct's otherAttachments
// doc.
func (m PostComposePanel) OtherAttachments() []model.Attachment { return m.otherAttachments }

// InsertText inserts s (e.g. an icon picked from the Ctrl+] icon picker) at
// the cursor of whichever free-text field currently has focus. No-op for
// the slug/topics/public/nsfw fields, which aren't free text.
func (m PostComposePanel) InsertText(s string) PostComposePanel {
	switch m.focus {
	case postFieldTitle:
		m.titleInput = insertAtCursor(m.titleInput, s)
	case postFieldBody:
		m.textarea.InsertString(s)
	}
	return m
}

// FreeTextFocused reports whether InsertText would insert anything, i.e.
// the title or body field has focus.
func (m PostComposePanel) FreeTextFocused() bool {
	return m.focus == postFieldTitle || m.focus == postFieldBody
}
func (m PostComposePanel) TitleValue() string { return strings.TrimSpace(m.titleInput.Value()) }
func (m PostComposePanel) SlugValue() string {
	return strings.ToLower(strings.TrimSpace(m.slugInput.Value()))
}
func (m PostComposePanel) CWValue() string   { return strings.TrimSpace(m.cwInput.Value()) }
func (m PostComposePanel) TopicsRaw() string { return m.topicsInput.Value() }
func (m PostComposePanel) IsPublic() bool    { return m.isPublic }
func (m PostComposePanel) IsNSFW() bool      { return m.isNSFW }
func (m PostComposePanel) IsBork() bool      { return m.isBork }

// NoReplies reports whether the new post should be published with replies
// disabled. Always false in edit mode: the field is fixed once published.
func (m PostComposePanel) NoReplies() bool { return m.noReplies && !m.editing }

// PanelHeight returns the total terminal rows the panel renders:
// 2 (border) + 1 (title row) + 1 (slug row) + 1 (cw row) + 1 (sep) + bodyLines + 1 (sep) + 1 (topics row).
// The slug row is omitted in edit mode (slug is immutable once published).
func (m PostComposePanel) PanelHeight() int {
	h := m.bodyLines + 8
	if m.editing {
		h = m.bodyLines + 7
	}
	if m.pendingAudio != nil {
		h++
	}
	if m.pendingEvent != nil {
		h++
	}
	return h
}

// SetWidth resizes all inner inputs to fit the new panel width.
func (m PostComposePanel) SetWidth(w int) PostComposePanel {
	m.width = w
	innerW := w - 4 // border chars (2) + horizontal padding (1 each side)
	if innerW < 1 {
		innerW = 1
	}
	const (
		labelW   = 7  // "title  " or "topics " or "slug   "
		cursorW  = 1  // textinput.View() renders Width+1 (cursor always occupies one extra slot)
		noReplyW = 16 // "  [ ] no replies", new posts only
	)
	togglesW := 33 // "  [x] public  [ ] nsfw  [ ] bork"
	if !m.editing {
		togglesW += noReplyW
	}
	titleInputW := innerW - labelW - cursorW
	if titleInputW < 1 {
		titleInputW = 1
	}
	m.titleInput.Width = titleInputW
	m.slugInput.Width = titleInputW
	m.cwInput.Width = titleInputW

	topicsInputW := innerW - labelW - togglesW - cursorW
	if topicsInputW < 1 {
		topicsInputW = 1
	}
	m.topicsInput.Width = topicsInputW

	m.textarea.SetWidth(innerW)
	return m
}

func (m PostComposePanel) moveFocus(delta int) (PostComposePanel, tea.Cmd) {
	switch m.focus {
	case postFieldTitle:
		m.titleInput.Blur()
	case postFieldSlug:
		m.slugInput.Blur()
	case postFieldCW:
		m.cwInput.Blur()
	case postFieldBody:
		m.textarea.Blur()
	case postFieldTopics:
		m.topicsInput.Blur()
	}
	m.focus = postField((int(m.focus) + delta + int(postFieldCount)) % int(postFieldCount))
	if m.editing && (m.focus == postFieldSlug || m.focus == postFieldNoReplies) {
		// Slug and repliesDisabled are immutable once published — skip them in
		// the edit-mode tab cycle.
		m.focus = postField((int(m.focus) + delta + int(postFieldCount)) % int(postFieldCount))
	}
	switch m.focus {
	case postFieldTitle:
		return m, m.titleInput.Focus()
	case postFieldSlug:
		return m, m.slugInput.Focus()
	case postFieldCW:
		return m, m.cwInput.Focus()
	case postFieldBody:
		return m, m.textarea.Focus()
	case postFieldTopics:
		return m, m.topicsInput.Focus()
	default: // postFieldPublic, postFieldNSFW, postFieldBork, postFieldNoReplies
		return m, nil
	}
}

func (m PostComposePanel) recalcBodyHeight() PostComposePanel {
	lines := strings.Count(m.textarea.Value(), "\n") + 1
	n := lines
	if n < composeMinLines {
		n = composeMinLines
	}
	if n > composeMaxLines {
		n = composeMaxLines
	}
	if n == m.bodyLines {
		return m
	}
	growing := n > m.bodyLines
	m.bodyLines = n
	m.textarea.SetHeight(n)
	if growing {
		m.textarea = resetTextareaView(m.textarea)
	}
	return m
}

// resetTextareaView scrolls the viewport back to the top while keeping the
// cursor where it was. SetValue is the only way to reset the stale YOffset,
// but it leaves the cursor at the end of the text, so the cursor's line and
// column are restored afterwards. CursorUp moves by visual row, hence the loop
// on the logical line. Update(nil) then scrolls just enough to show the cursor.
func resetTextareaView(ta textarea.Model) textarea.Model {
	row := ta.Line()
	li := ta.LineInfo()
	col := li.StartColumn + li.ColumnOffset
	ta.SetValue(ta.Value())
	for ta.Line() > row {
		ta.CursorUp()
	}
	ta.SetCursor(col)
	ta, _ = ta.Update(nil)
	return ta
}

// SetHardBreakKey sets the key that inserts a hard line break in the body. An
// empty or invalid value falls back to the default.
func (m PostComposePanel) SetHardBreakKey(key string) PostComposePanel {
	m.hardBreak = resolveHardBreakKey(key)
	return m
}

// Update handles key events and routes them to the focused field.
func (m PostComposePanel) Update(msg tea.Msg) (PostComposePanel, tea.Cmd) {
	if !m.active {
		return m, nil
	}
	if key, ok := msg.(tea.KeyMsg); ok {
		if m.focus == postFieldBody && key.String() == m.hardBreak {
			m.textarea = insertHardBreak(m.textarea)
			return m.recalcBodyHeight(), nil
		}
		// While a submit is in flight the panel stays open and populated, but
		// the keys that would start another one (or throw the work away) are
		// inert until the App reports the outcome.
		if m.submitting {
			switch key.String() {
			case "ctrl+s", "ctrl+d", "esc":
				return m, nil
			}
		}
		switch key.String() {
		case "ctrl+s":
			if !m.editing {
				if err := ValidateSlug(m.SlugValue()); err != nil {
					m.slugError = err.Error()
					m.focus = postFieldSlug
					m.titleInput.Blur()
					m.cwInput.Blur()
					m.textarea.Blur()
					m.topicsInput.Blur()
					cmd := m.slugInput.Focus()
					return m, cmd
				}
			}
			content := m.textarea.Value()
			return m, func() tea.Msg { return ComposeSubmitMsg{Content: content} }
		case "ctrl+d":
			// Divert a new post into a private Journal note. Not offered when
			// editing an existing post, or with nothing written yet.
			if m.editing || strings.TrimSpace(m.textarea.Value()) == "" {
				return m, nil
			}
			content := m.textarea.Value()
			return m, func() tea.Msg { return ComposeSaveAsNoteMsg{Content: content} }
		case "esc":
			return m, func() tea.Msg { return ComposeCancelMsg{} }
		case "tab":
			return m.moveFocus(1)
		case "shift+tab":
			return m.moveFocus(-1)
		case " ":
			switch m.focus {
			case postFieldPublic:
				m.isPublic = !m.isPublic
				return m, nil
			case postFieldNSFW:
				m.isNSFW = !m.isNSFW
				return m, nil
			case postFieldBork:
				m.isBork = !m.isBork
				return m, nil
			case postFieldNoReplies:
				m.noReplies = !m.noReplies
				return m, nil
			}
		}
	}
	switch m.focus {
	case postFieldTitle:
		if km, ok := msg.(tea.KeyMsg); ok {
			filtered, keep := filterAmbiguousKeyMsg(km)
			if !keep {
				return m, nil
			}
			var cmd tea.Cmd
			m.titleInput, cmd = m.titleInput.Update(filtered)
			return m, cmd
		}
		var cmd tea.Cmd
		m.titleInput, cmd = m.titleInput.Update(msg)
		return m, cmd
	case postFieldSlug:
		if km, ok := msg.(tea.KeyMsg); ok {
			filtered, keep := filterSlugCharsKeyMsg(km, "")
			if !keep {
				return m, nil
			}
			var cmd tea.Cmd
			m.slugInput, cmd = m.slugInput.Update(filtered)
			m.slugError = "" // clear error on any edit
			return m, cmd
		}
		var cmd tea.Cmd
		m.slugInput, cmd = m.slugInput.Update(msg)
		return m, cmd
	case postFieldCW:
		if km, ok := msg.(tea.KeyMsg); ok {
			filtered, keep := filterAmbiguousKeyMsg(km)
			if !keep {
				return m, nil
			}
			var cmd tea.Cmd
			m.cwInput, cmd = m.cwInput.Update(filtered)
			return m, cmd
		}
		var cmd tea.Cmd
		m.cwInput, cmd = m.cwInput.Update(msg)
		return m, cmd
	case postFieldBody:
		if km, ok := msg.(tea.KeyMsg); ok {
			if km.String() == "enter" {
				m.textarea, _ = m.textarea.Update(tea.KeyMsg{Type: tea.KeyEnter})
				m.textarea, _ = m.textarea.Update(tea.KeyMsg{Type: tea.KeyEnter})
				return m.recalcBodyHeight(), nil
			}
			filtered, keep := filterAmbiguousKeyMsg(convertPaste(km))
			if !keep {
				return m, nil
			}
			var cmd tea.Cmd
			m.textarea, cmd = m.textarea.Update(filtered)
			return m.recalcBodyHeight(), cmd
		}
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		return m.recalcBodyHeight(), cmd
	case postFieldTopics:
		var cmd tea.Cmd
		m.topicsInput, cmd = updateTopicsInput(m.topicsInput, msg)
		return m, cmd
	}
	// postFieldPublic, postFieldNSFW: no text input, only space handled above.
	return m, nil
}

// View renders the unified compose panel as a single bordered box.
func (m PostComposePanel) View() string {
	if !m.active {
		return ""
	}
	// Re-apply theme styles on the local copy so theme changes are reflected
	// without having to reconstruct the panel.
	m.titleInput.TextStyle = theme.Base
	m.titleInput.PlaceholderStyle = theme.Subtle
	m.slugInput.TextStyle = theme.Base
	m.slugInput.PlaceholderStyle = theme.Subtle
	m.cwInput.TextStyle = theme.Base
	m.cwInput.PlaceholderStyle = theme.Subtle
	m.topicsInput.TextStyle = theme.Base
	m.topicsInput.PlaceholderStyle = theme.Subtle
	m.textarea.FocusedStyle.Text = theme.Base
	m.textarea.FocusedStyle.CursorLine = theme.Base
	m.textarea.BlurredStyle.Text = theme.Base
	m.textarea.BlurredStyle.CursorLine = theme.Base
	m.textarea.FocusedStyle.Placeholder = theme.Subtle
	m.textarea.BlurredStyle.Placeholder = theme.Subtle
	// textarea holds an internal *Style pointer set by Focus/Blur pointing at
	// the original stored model's field. Reset it on the local copy so it sees
	// the style changes above.
	if m.textarea.Focused() {
		_ = (&m.textarea).Focus()
	} else {
		(&m.textarea).Blur()
	}

	innerW := m.width - 4
	if innerW < 1 {
		innerW = 1
	}
	sep := theme.Subtle.Render(strings.Repeat("─", innerW))

	active := theme.Base
	inactive := theme.Subtle

	titleStyle := inactive
	if m.focus == postFieldTitle {
		titleStyle = active
	}
	titleRow := titleStyle.Render("title  ") + m.titleInput.View()

	slugStyle := inactive
	if m.focus == postFieldSlug {
		slugStyle = active
	}
	cwStyle := inactive
	if m.focus == postFieldCW {
		cwStyle = active
	}
	cwRow := cwStyle.Render("cw     ") + m.cwInput.View()

	slugRow := slugStyle.Render("slug   ") + m.slugInput.View()
	if m.slugError != "" {
		slugRow += "  " + theme.Error.Render("← "+m.slugError)
	}

	topicsStyle := inactive
	if m.focus == postFieldTopics {
		topicsStyle = active
	}
	pubCheck := "[ ]"
	if m.isPublic {
		pubCheck = "[x]"
	}
	nsfwCheck := "[ ]"
	if m.isNSFW {
		nsfwCheck = "[x]"
	}
	borkCheck := "[ ]"
	if m.isBork {
		borkCheck = "[x]"
	}
	pubStyle := inactive
	if m.focus == postFieldPublic {
		pubStyle = active
	}
	nsfwStyle := inactive
	if m.focus == postFieldNSFW {
		nsfwStyle = active
	}
	borkStyle := inactive
	if m.focus == postFieldBork {
		borkStyle = active
	}
	topicsRow := topicsStyle.Render("topics ") +
		m.topicsInput.View() +
		"  " + pubStyle.Render(pubCheck+" public") +
		"  " + nsfwStyle.Render(nsfwCheck+" nsfw") +
		"  " + borkStyle.Render(borkCheck+" bork")
	if !m.editing {
		noRepliesCheck := "[ ]"
		if m.noReplies {
			noRepliesCheck = "[x]"
		}
		noRepliesStyle := inactive
		if m.focus == postFieldNoReplies {
			noRepliesStyle = active
		}
		topicsRow += "  " + noRepliesStyle.Render(noRepliesCheck+" no replies")
	}

	rows := []string{titleRow}
	if !m.editing {
		rows = append(rows, slugRow)
	}
	rows = append(rows, cwRow)
	rows = append(rows, sep, m.textarea.View(), sep, topicsRow)
	if m.pendingAudio != nil {
		const songLabelW = 7 // "song   " — matches attachLabelW
		label := m.pendingAudio.Artist + " — " + m.pendingAudio.Title
		if remaining := innerW - songLabelW; remaining > 1 {
			label = ansiTruncate(label, remaining)
		}
		rows = append(rows, theme.Subtle.Render("song   ")+theme.Base.Render(label))
	}
	if m.pendingEvent != nil {
		label := m.pendingEvent.Title + " · " + FormatEventTimeShort(m.pendingEvent.StartAt, m.pendingEvent.UTCOffsetMinutes)
		if remaining := innerW - 7; remaining > 1 {
			label = ansiTruncate(label, remaining)
		}
		rows = append(rows, theme.Subtle.Render("event  ")+theme.Base.Render(label))
	}
	inner := lipgloss.JoinVertical(lipgloss.Left, rows...)
	boxStyle := theme.ActiveBorder
	if m.width > 2 {
		boxStyle = boxStyle.Width(m.width - 2)
	}
	return boxStyle.Render(inner)
}
