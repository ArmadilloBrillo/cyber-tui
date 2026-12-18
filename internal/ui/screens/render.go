package screens

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/sanitize"
	"github.com/ragnar/cyber-tui/internal/ui/markdown"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
	"github.com/ragnar/cyber-tui/internal/ui/urlutil"
)

const postMaxBodyLines = 4

// timeNow is time.Now, swappable in tests that need event status text to
// change between renders.
var timeNow = time.Now

// RenderPost renders a model.Post as a bordered card matching the feed style.
// selected controls the border colour (active vs inactive).
// bookmarked adds a [★] badge; watched adds a [◉] badge — both in the header.
// width is the full terminal width; loc and timeFormat control the timestamp display.
// maxBodyLines caps body text at that many lines (postMaxBodyLines for list views,
// 0 for the reading pane where the full content should be shown).
// inlineImagesEnabled mirrors renderPostBody's parameter of the same name;
// the returned []postImageSlot is nil whenever it's false.
// imageSizeUncertain puts a text-art note in an audio track block's cover
// column instead of a cover image (see coverModeFor).
func RenderPost(p model.Post, selected bool, bookmarked bool, watched bool, width int, loc *time.Location, timeFormat string, maxBodyLines int, inlineImagesEnabled, imageSizeUncertain, revealCW bool) (string, []postImageSlot) {
	content, imgSlots := renderPostBody(p, bookmarked, watched, width, loc, timeFormat, maxBodyLines, inlineImagesEnabled, imageSizeUncertain, revealCW)
	boxStyle := theme.Border
	if selected {
		boxStyle = theme.ActiveBorder
	}
	if width-4 > 0 {
		boxStyle = boxStyle.Width(width - 2)
	}
	return boxStyle.Render(content), imgSlots
}

// renderPostBody renders everything in a post's card except the selection
// border (header, badges, title, markdown body, topics) — the part that's
// identical whether or not the post is selected. Split out from RenderPost
// so a caller re-rendering only because the selection moved (e.g. feed.go's
// arrow-key navigation) can cache this per post ID/width and skip the
// markdown re-parse, instead of rebuilding every loaded post on every
// keystroke.
func renderPostBody(p model.Post, bookmarked bool, watched bool, width int, loc *time.Location, timeFormat string, maxBodyLines int, inlineImagesEnabled, imageSizeUncertain, revealCW bool) (string, []postImageSlot) {
	innerWidth := width - 4

	left := lipgloss.JoinHorizontal(lipgloss.Top,
		theme.Highlight.Render("@"+p.AuthorUsername),
		theme.Subtle.Render("  "+displayTime(p.CreatedAt, loc, timeFormat, false)+editedSuffix(p.EditedAt)),
	) + imageIcon(p.Attachments, p.Content) + audioIcon(p.Attachments) + eventIcon(p.Event) + bookmarkIcon(bookmarked) + watchIcon(watched)
	var rightParts []string
	switch p.RepliesCount {
	case 1:
		rightParts = append(rightParts, theme.Subtle.Render("1 reply"))
	default:
		if p.RepliesCount > 0 {
			rightParts = append(rightParts, theme.Subtle.Render(fmt.Sprintf("%d replies", p.RepliesCount)))
		}
	}
	right := strings.Join(rightParts, " ")
	var header string
	if innerWidth > 0 {
		gap := innerWidth - lipgloss.Width(left) - lipgloss.Width(right)
		if gap > 0 {
			header = left + strings.Repeat(" ", gap) + right
		} else {
			header = left
		}
	} else {
		header = left
	}

	// Badges line: guild indicator, nsfw, public — omitted when none apply.
	var badgeParts []string
	if p.IsGuildThread && p.GuildSlug != "" {
		badgeParts = append(badgeParts, theme.Subtle.Render("[#"+p.GuildSlug+"]"))
	}
	if p.IsNSFW {
		badgeParts = append(badgeParts, theme.Error.Render("[nsfw]"))
	}
	if p.IsPublic {
		badgeParts = append(badgeParts, theme.Subtle.Render("[public]"))
	}
	if p.RepliesDisabled {
		badgeParts = append(badgeParts, theme.Subtle.Render("[replies off]"))
	}
	badges := strings.Join(badgeParts, "  ")

	rows := []string{header}
	if badges != "" {
		rows = append(rows, badges)
	}
	gated := cwGated(p, revealCW)
	if p.ContentWarning != "" {
		rows = append(rows, cwLabel(p.ContentWarning))
	}
	if p.Title != "" && !gated {
		rows = append(rows, theme.Highlight.Render(p.Title))
	}
	if p.Event != nil && !gated {
		rows = append(rows, eventCardLine(p, innerWidth, timeNow()))
	}
	// 1 = the card's own top border row, added by RenderPost/FeedModel.renderPost.
	lineBase := 1 + lipgloss.Height(lipgloss.JoinVertical(lipgloss.Left, rows...))

	var body string
	var imgSlots []postImageSlot
	if gated {
		body = cwHiddenBar("enter to open", innerWidth)
	} else if innerWidth > 0 {
		if inlineImagesEnabled {
			rendered, hits := markdown.RenderLocatingImages(p.Content, innerWidth)
			// Feed's card is compact and truncates body text to maxBodyLines,
			// so a post's later images can already fall past that cutoff and
			// simply not fit — capping to the first eligible image here keeps
			// Feed predictable rather than showing a variable 0..N of them.
			// PostDetail (no text truncation) still shows every eligible image.
			if len(hits) > 1 {
				hits = hits[:1]
			}
			lines := strings.Split(rendered, "\n")
			more := 0
			if maxBodyLines > 0 && len(lines) > maxBodyLines {
				more = len(lines) - maxBodyLines
				lines = lines[:maxBodyLines]
			}
			lines, imgSlots = spliceInlineImageBands(lines, hits, lineBase)
			body = strings.Join(lines, "\n")
			if more > 0 {
				body += "\n" + theme.Subtle.Render(fmt.Sprintf("  ▼ %d more lines", more))
			}
		} else {
			rendered := markdown.Render(p.Content, innerWidth)
			lines := strings.Split(rendered, "\n")
			if maxBodyLines > 0 && len(lines) > maxBodyLines {
				body = strings.Join(lines[:maxBodyLines], "\n")
				more := len(lines) - maxBodyLines
				body += "\n" + theme.Subtle.Render(fmt.Sprintf("  ▼ %d more lines", more))
			} else {
				body = rendered
			}
		}
	} else {
		body = markdown.Render(p.Content, 0)
	}

	var topicsSB strings.Builder
	for _, t := range p.Topics {
		topicsSB.WriteString(theme.Subtle.Render("#"+t) + " ")
	}
	topics := topicsSB.String()

	if len(imgSlots) == 0 {
		// Only safe when nothing was spliced in: an image band's reserved
		// rows are blank strings, and when the last image in a post has no
		// text after it (common — many posts end right on the image),
		// blindly trimming trailing "\n"s deletes that whole reservation,
		// shrinking the card below what VisibleInlineImages/App assume it
		// occupies and letting the image paint into the next post's card.
		body = strings.TrimRight(body, "\n")
	}
	if !gated {
		body, imgSlots = appendAttachments(body, imgSlots, lineBase, p.Attachments, innerWidth, coverModeFor(inlineImagesEnabled, imageSizeUncertain))
	}
	rows = append(rows, body)
	if topics != "" {
		rows = append(rows, "\n"+topics)
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...), imgSlots
}

// cwGated reports whether p's title, body and attachments must stay hidden:
// the API requires a content-warned post to reveal them only on request.
func cwGated(p model.Post, revealCW bool) bool { return p.ContentWarning != "" && !revealCW }

// cwLabel renders the "CW: <text>" line shown wherever a content-warned post
// appears, revealed or not.
func cwLabel(cw string) string { return theme.Error.Render("CW: " + cw) }

// cwHiddenBar renders the spoiler-style strip shown in place of a hidden
// post's title, body and attachments: a fixed-width ░ run (like cIRC's
// spoiler mask) with hint set into it on a shaded background.
func cwHiddenBar(hint string, innerWidth int) string {
	label := theme.SpoilerHint.Render(" " + hint + " ")
	pad := min(innerWidth, 32) - lipgloss.Width(label)
	if pad < 2 {
		return label
	}
	left := pad / 2
	return theme.Subtle.Render(strings.Repeat("░", left)) + label + theme.Subtle.Render(strings.Repeat("░", pad-left))
}

// cwPreview returns the one-line preview text for compact list rows: the CW
// label while gated, else the title or the first line of the body.
func cwPreview(p model.Post, revealCW bool) string {
	if cwGated(p, revealCW) {
		return "CW: " + p.ContentWarning
	}
	if p.Title != "" {
		return p.Title
	}
	return markdown.FirstLine(p.Content)
}

// imageIcon returns a 🖼 icon (with leading spaces) when any image is present
// — counting both structured image/gif Attachments and images embedded as
// markdown syntax in content (most real posts use the latter; see
// urlutil.CountImages) — else "". Audio attachments get their own icon (audioIcon).
func imageIcon(attachments []model.Attachment, content string) string {
	for _, a := range attachments {
		if a.Type == "image" || a.Type == "gif" {
			return "  " + theme.Highlight.Render("🖼")
		}
	}
	if urlutil.CountImages(content) > 0 {
		return "  " + theme.Highlight.Render("🖼")
	}
	return ""
}

// audioIcon returns a ♫ icon (with leading spaces) when any attachment is audio, else "".
func audioIcon(attachments []model.Attachment) string {
	for _, a := range attachments {
		if a.Type == "audio" {
			return "  " + theme.Highlight.Render("♫")
		}
	}
	return ""
}

// eventIcon returns a ◷ icon (with leading spaces) when the post has an event, else "".
func eventIcon(e *model.Event) string {
	if e == nil {
		return ""
	}
	return "  " + theme.Highlight.Render("◷")
}

// eventCardLine renders the one-line event summary under a card's title:
// "◷ <title> · Thu 24 Dec 19:00 UTC+1 · in 15d 4h · <location>". The event
// title is left out when it only repeats the post title.
func eventCardLine(p model.Post, innerWidth int, now time.Time) string {
	e := *p.Event
	line := "◷ "
	if e.Title != "" && !sameTitle(e.Title, p.Title) {
		line += e.Title + " · "
	}
	line += FormatEventTimeShort(e.StartAt, e.UTCOffsetMinutes) + " · " + EventStatusText(e, now)
	if e.Location != "" {
		line += " · " + e.Location
	}
	if innerWidth > 0 {
		line = ansi.Truncate(line, innerWidth, "…")
	}
	return theme.Subtle.Render(line)
}

// sameTitle compares titles loosely: real posts pair "saturday stream." with
// an event titled "saturday stream".
func sameTitle(a, b string) bool {
	norm := func(s string) string { return strings.TrimRight(strings.ToLower(strings.TrimSpace(s)), ".!?…:; ") }
	return norm(a) == norm(b)
}

// bookmarkIcon returns a ★ icon (with leading spaces) when bookmarked, else "".
func bookmarkIcon(bookmarked bool) string {
	if bookmarked {
		return "  " + theme.Highlight.Render("★")
	}
	return ""
}

// watchIcon returns a ◉ icon (with leading spaces) when the thread is watched, else "".
func watchIcon(watched bool) string {
	if watched {
		return "  " + theme.Highlight.Render("◉")
	}
	return ""
}

// editedSuffix returns " (edited)" when editedAt is set, for appending
// inside an existing theme.Subtle.Render call alongside the timestamp —
// else "".
func editedSuffix(editedAt time.Time) string {
	if editedAt.IsZero() {
		return ""
	}
	return " (edited)"
}

// appendAttachments appends a post's or reply's attachments to body, which
// starts at card row lineBase: the first audio attachment as a track block
// after exactly one blank row (an empty body is that row), its cover slot on
// the block's first row, then the other attachments' lines. body must already
// be in its final shape (trimmed or not), since the block's row is counted
// from its height.
func appendAttachments(body string, slots []postImageSlot, lineBase int, atts []model.Attachment, inner int, mode coverMode) (string, []postImageSlot) {
	audio, rest, ok := splitFirstAudio(atts)
	if ok {
		textW, withCover := trackLayout(inner, mode)
		block, cover := trackBlock(trackLines(audio, textW), withCover, mode, audio)
		blockLine := lineBase + 1
		if len(slots) == 0 && strings.TrimSpace(body) == "" {
			body = "\n" + block
		} else {
			blockLine += lipgloss.Height(body)
			body += "\n\n" + block
		}
		for i := range cover {
			cover[i].Line += blockLine
		}
		slots = append(slots, cover...)
	}
	if att := renderAttachments(rest); att != "" {
		body += "\n" + att
	}
	return body, slots
}

// renderAttachments returns a formatted block for each attachment,
// rendered below post/reply content. Returns "" when there are no attachments.
func renderAttachments(attachments []model.Attachment) string {
	if len(attachments) == 0 {
		return ""
	}
	linkStyle := lipgloss.NewStyle().Underline(true).Foreground(theme.ColorCyan)
	var lines []string
	for _, a := range attachments {
		switch a.Type {
		case "image":
			lines = append(lines, theme.Subtle.Render("[image]")+"  "+linkStyle.Render(a.Src))
		case "gif":
			lines = append(lines, theme.Subtle.Render("[gif]")+"  "+linkStyle.Render(a.Src))
		case "audio":
			label := a.Src
			if a.Artist != "" || a.Title != "" {
				label = a.Artist + " – " + a.Title
			}
			line := theme.Subtle.Render("[AUDIO]") + "  " + linkStyle.Render(label)
			if a.Genre != "" {
				line += theme.Subtle.Render(" (" + a.Genre + ")")
			}
			lines = append(lines, line)
		default:
			lines = append(lines, theme.Subtle.Render("[attachment]")+"  "+linkStyle.Render(a.Src))
		}
	}
	return strings.Join(lines, "\n")
}

// listFooter returns a styled "loading more…" or "— end —" line, or "" when neither applies.
func listFooter(loading, exhausted bool) string {
	if loading {
		return theme.Subtle.Render("  loading more…")
	}
	if exhausted {
		return theme.Subtle.Render("  — end —")
	}
	return ""
}

// renderCircMessages renders a list of chatroom messages in IRC style:
// <username>  message body                                     14:32
// The timestamp is right-aligned on the message's last line; the username is
// highlighted. Bodies word-wrap to fit viewportWidth, with room reserved on
// every wrapped line for the timestamp column so long messages never push it
// off-screen; continuation lines are indented to align under the body.
func renderCircMessages(msgs []model.Message, loc *time.Location, timeDisplayFormat string, viewportWidth int, currentUser string, muted map[string]bool) string {
	return renderCircMessagesStyled(msgs, loc, timeDisplayFormat, viewportWidth, currentUser, nil, 0, muted, false)
}

// otherNickStyle is how a username other than the current user's is drawn:
// the per-name colour when the colorNicknames setting is on, else Highlight.
func otherNickStyle(username string, colorNicks bool) lipgloss.Style {
	if colorNicks {
		return theme.NickStyle(username)
	}
	return theme.Highlight
}

// renderCircMessagesStyled is renderCircMessages plus style/attachment
// support: revealed gates which spoiler-styled messages show their real
// body and which l33t-styled messages show their original, unsubstituted
// text (keyed by message ID; nil means none revealed), and frame drives
// the slow/wave/glitch animated styles. renderCircMessages is a thin wrapper
// passing (nil, 0), so its many existing call sites are unaffected. muted
// (username, lowercased -> true) hides a sender's messages entirely — the
// message contributes no output, keeping msgs/offsets/heights 1:1.
// colorNicks is the colorNicknames setting (see otherNickStyle).
func renderCircMessagesStyled(msgs []model.Message, loc *time.Location, timeDisplayFormat string, viewportWidth int, currentUser string, revealed map[string]bool, frame int, muted map[string]bool, colorNicks bool) string {
	if viewportWidth < 20 {
		viewportWidth = 80
	}
	const tsGap = 2 // minimum space between the wrapped text and the timestamp
	var sb strings.Builder
	for _, msg := range msgs {
		if !msg.IsSystem && muted[strings.ToLower(msg.From.Username)] {
			continue
		}
		if msg.IsSystem {
			sb.WriteString(renderSystemNotice(msg.Body, viewportWidth))
			continue
		}
		ts := displayTime(msg.CreatedAt, loc, timeDisplayFormat, true)
		tsWidth := lipgloss.Width(ts)

		if slices.Contains(msg.Style, styleArt) {
			sb.WriteString(renderArtMessage(msg.From.Username, msg.Body, ts, viewportWidth, otherNickStyle(msg.From.Username, colorNicks && msg.From.Username != currentUser)))
			continue
		}

		if msg.Deleted {
			sb.WriteString(renderDeletedTombstone(msg.From.Username, ts, viewportWidth))
			continue
		}

		if msg.IsAction {
			sb.WriteString(renderActionLine(msg.From.Username, msg.Body, ts, viewportWidth, currentUser, colorNicks))
			continue
		}

		usernameStyle := otherNickStyle(msg.From.Username, colorNicks)
		if currentUser != "" && msg.From.Username == currentUser {
			usernameStyle = theme.MeHighlight
		}

		// Styled prefix: <username>  (plain width = len(username) + 4)
		styledPrefix := "<" + usernameStyle.Render(msg.From.Username) + ">  "
		rawPrefixWidth := len(msg.From.Username) + 4
		indent := strings.Repeat(" ", rawPrefixWidth)

		bodyWidth := max(viewportWidth-rawPrefixWidth-tsWidth-tsGap, 10)

		displayBody := messageDisplayBody(msg)
		att := renderAttachments(messageAttachments(msg))

		var lines []string
		switch {
		case displayBody == "" && att != "":
			// Attachment-only message: use the attachment block itself as
			// the "body" so the username/timestamp land on it directly
			// instead of leaving a blank-looking line above it. Still runs
			// through the same Width(bodyWidth).Render wrapping as normal
			// text bodies — skipping it left long URLs pushing the
			// timestamp far past viewportWidth instead of wrapping under it.
			lines = strings.Split(lipgloss.NewStyle().Width(bodyWidth).Render(att), "\n")
			att = ""
		case slices.Contains(msg.Style, styleSpoiler) && !revealed[msg.ID]:
			body := theme.Subtle.Render(maskSpoilerBody(strings.TrimRight(displayBody, "\n")))
			lines = strings.Split(lipgloss.NewStyle().Width(bodyWidth).Render(body), "\n")
		default:
			// l33t substitution is reveal-gated like spoiler's masking; every
			// other substitution/attribute style (cursive, flip, glitch,
			// blink, quiet, rainbow) is not, so only l33t is dropped once
			// the message is revealed.
			effectiveStyles := msg.Style
			if revealed[msg.ID] {
				effectiveStyles = slices.DeleteFunc(slices.Clone(msg.Style), func(s string) bool { return s == styleL33t })
			}
			raw := substituteChars(displayBody, msg.ID, effectiveStyles, frame)
			body := applyAttributeStyle(markdown.RenderInline(strings.TrimRight(raw, "\n"), currentUser), msg.Style)
			lines = strings.Split(lipgloss.NewStyle().Width(bodyWidth).Render(body), "\n")
		}

		// Blink toggling runs after wrapping, blanking each already-wrapped
		// line to its own rendered width, so hiding the message never
		// changes its line count/wrap structure (blanking pre-wrap risks
		// lipgloss collapsing an all-space string into fewer lines than the
		// real text wrapped to).
		if slices.Contains(msg.Style, styleBlink) && !blinkVisible(frame) {
			for i := range lines {
				lines[i] = strings.Repeat(" ", lipgloss.Width(lines[i]))
			}
		}
		last := len(lines) - 1

		for i, line := range lines {
			prefix := indent
			if i == 0 {
				prefix = styledPrefix
			}
			if i == last {
				sb.WriteString(prefix + line + strings.Repeat(" ", tsGap) + theme.Subtle.Render(ts) + "\n")
			} else {
				sb.WriteString(prefix + line + "\n")
			}
		}

		if att != "" {
			for line := range strings.SplitSeq(att, "\n") {
				sb.WriteString(indent + line + "\n")
			}
		}
	}
	return sb.String()
}

// circMsgImageKey and cmailMsgImageKey build a message's inline-image slot
// Key — single source of truth shared between VisibleInlineImages (which
// assigns it) and the band-sizing code in renderCircMessagesWithSelection/
// renderChatMessagesWithSelection (which needs to predict it to look up a
// possibly-already-known real row count before the slot officially exists).
// Chat messages only ever carry one inline image, so the trailing index is
// always 0 — unlike posts, which can have several per card.
func circMsgImageKey(msgID string) string  { return "circmsg:" + msgID + ":0" }
func cmailMsgImageKey(msgID string) string { return "cmailmsg:" + msgID + ":0" }

// chatImageBandRows returns how many blank lines to reserve for a chat
// message's inline image: one leading spacer line plus however many rows
// the image actually needs — its real fetched/fitted row count from
// realRows if already known (App.recordInlineImageRealRows), else the same
// fallback-max encode budget Feed/PostDetail use. There is deliberately no
// trailing spacer — unlike posts' inlineImageBandRows, chat images reserve
// exactly enough room and nothing more, so a message with a small image
// never leaves a wall of blank lines below it. This is still always safe
// against overlapping the next message even before the real size is known:
// the fallback figure IS the upper bound passed to the encoder as maxRows,
// so the image can never render taller than what's reserved.
func chatImageBandRows(realRows map[string]int, key string) int {
	rows := inlineImageEncodeMaxRows
	if known, ok := realRows[key]; ok && known > 0 && known < rows {
		rows = known
	}
	return 1 + rows
}

// circMessageTextIndent returns the left indent a cIRC message's own wrapped
// body text starts at — the same rawPrefixWidth formula
// renderCircMessagesStyled/renderActionLine use, so an inline image slot can
// line its left edge up with where that message's text actually begins
// instead of a generic guess. IsAction messages use "* " + " " (3) instead of
// "<>" + "  " (4); their username is sanitize.Strip'd first, matching
// renderActionLine.
func circMessageTextIndent(msg model.Message) int {
	if msg.IsAction {
		return len(sanitize.Strip(msg.From.Username)) + 3
	}
	return len(msg.From.Username) + 4
}

// renderDeletedTombstone renders a soft-deleted cIRC message: the author and
// original timestamp stay (per the API), but the body is replaced with a
// muted "[DELETED]" marker — no markdown, no attachments, no text style.
func renderDeletedTombstone(username, ts string, viewportWidth int) string {
	const tsGap = 2 // minimum space between the body and the timestamp
	const plainBody = "[DELETED]"
	tsWidth := lipgloss.Width(ts)
	prefix := "<" + theme.Subtle.Render(username) + ">  "
	rawPrefixWidth := len(username) + 4
	// Match renderCircMessages' layout exactly: reserve an elastic body field
	// of bodyFieldWidth (not the [DELETED] marker's own short width), so the
	// timestamp lands at the same right-aligned column as every other line.
	bodyFieldWidth := max(viewportWidth-rawPrefixWidth-tsWidth-tsGap, len(plainBody))
	pad := max(bodyFieldWidth-len(plainBody), 0) + tsGap
	return prefix + theme.Subtle.Render(plainBody) + strings.Repeat(" ", pad) + theme.Subtle.Render(ts) + "\n"
}

// chatBodyCacheEntry is a memoized single-message renderCircMessagesStyled
// result plus the inputs it was computed from, so a stale hit (width resize,
// theme switch, reveal toggle, mute change, inline-images setting, or an
// edited/tombstoned body) can be detected and recomputed instead of served.
// Never populated for messages with an animated style (see hasAnimatedStyle)
// — those must redraw every animation frame regardless.
type chatBodyCacheEntry struct {
	rendered            string
	width               int
	currentUser         string
	timeDisplayFormat   string
	revealed            bool
	muted               bool
	colorNicks          bool
	inlineImagesEnabled bool
	body                string
	deleted             bool
	themeName           string
}

// renderCircMessagesWithSelection renders msgs exactly like renderCircMessages
// (byte-identical when selectedID == ""), additionally returning each
// message's start-line offset and rendered line-height (1:1 with msgs, so
// indices stay aligned even though system notices are never selectable), and
// highlighting the message whose ID matches selectedID with theme.SelectedRow.
//
// The highlight can't simply wrap the normally-styled block: theme.Highlight/
// theme.MeHighlight/markdown.RenderInline already emit their own ANSI reset
// codes, which would terminate an outer background style mid-line. Instead,
// the selected message's block is stripped back to plain text (ansi.Strip)
// and only that plain text is wrapped in theme.SelectedRow — the same
// approach settings.go uses for its selected-row highlight.
// inlineImagesEnabled, when true, appends a reserved inline-image band (see
// inlineimage.go) right after any message carrying an eligible image URL
// (chatInlineImageURL), rendering that message from a sanitizeChatMessageForInlineImage
// copy so the text the image replaces (attachment badge, or a body that's
// nothing but the image URL) isn't shown redundantly underneath it — see
// that function's doc comment for exactly what is and isn't stripped.
// imgSlots is 1:1 with msgs, nil per message unless it got a band;
// ColIndent is left for the caller (VisibleInlineImages) to fill in,
// matching postImageSlot's convention elsewhere. realRows (keyed by
// circMsgImageKey) supplies each image's already-known real row count, if
// any — see chatImageBandRows.
func renderCircMessagesWithSelection(msgs []model.Message, loc *time.Location, timeDisplayFormat string, viewportWidth int, currentUser string, selectedID string, revealed map[string]bool, frame int, muted map[string]bool, colorNicks bool, inlineImagesEnabled bool, realRows map[string]int, cache map[string]chatBodyCacheEntry) (content string, offsets []int, heights []int, imgSlots [][]postImageSlot) {
	offsets = make([]int, len(msgs))
	heights = make([]int, len(msgs))
	imgSlots = make([][]postImageSlot, len(msgs))
	var sb strings.Builder
	var lineCount int
	for i, msg := range msgs {
		hasImage := inlineImagesEnabled && !msg.IsSystem && !muted[strings.ToLower(msg.From.Username)]
		url := ""
		renderMsg := msg
		if hasImage {
			url = chatInlineImageURL(msg)
			if url != "" {
				renderMsg = sanitizeChatMessageForInlineImage(msg, url)
			}
		}
		animated := hasAnimatedStyle(msg.Style)
		muteState := muted[strings.ToLower(msg.From.Username)]
		revealState := revealed[msg.ID]
		themeName := theme.CurrentName()

		rendered, ok := "", false
		if !animated {
			if e, hit := cache[msg.ID]; hit && e.width == viewportWidth && e.currentUser == currentUser &&
				e.timeDisplayFormat == timeDisplayFormat && e.revealed == revealState && e.muted == muteState &&
				e.colorNicks == colorNicks && e.inlineImagesEnabled == inlineImagesEnabled && e.body == msg.Body && e.deleted == msg.Deleted &&
				e.themeName == themeName {
				rendered, ok = e.rendered, true
			}
		}
		if !ok {
			rendered = renderCircMessagesStyled([]model.Message{renderMsg}, loc, timeDisplayFormat, viewportWidth, currentUser, revealed, frame, muted, colorNicks)
			if !animated && cache != nil {
				cache[msg.ID] = chatBodyCacheEntry{
					rendered: rendered, width: viewportWidth, currentUser: currentUser,
					timeDisplayFormat: timeDisplayFormat, revealed: revealState, muted: muteState, colorNicks: colorNicks,
					inlineImagesEnabled: inlineImagesEnabled, body: msg.Body, deleted: msg.Deleted, themeName: themeName,
				}
			}
		}
		if selectedID != "" && msg.ID == selectedID {
			plain := strings.TrimSuffix(ansi.Strip(rendered), "\n")
			rendered = theme.SelectedRow.Width(viewportWidth).Render(plain) + "\n"
		}
		if url != "" {
			bandLine := strings.Count(rendered, "\n")
			bandRows := chatImageBandRows(realRows, circMsgImageKey(msg.ID))
			if selectedID != "" && msg.ID == selectedID {
				// Extend the highlight into the image's reserved gutter so the
				// selection band visually wraps the image, not just the text
				// above it. Safe against the same corruption class the modal/
				// animation fix guarded against: this only changes these rows'
				// bytes when the selection moves onto/off msg, and that exact
				// case is already handled generically by selectionTouchesSlot/
				// inlineImagePaintGen (app.go), which forces the image to be
				// redrawn in place whenever a selection change recolors the row
				// range under it.
				blankRow := theme.SelectedRow.Width(viewportWidth).Render("") + "\n"
				rendered += strings.Repeat(blankRow, bandRows)
			} else {
				rendered += strings.Repeat("\n", bandRows)
			}
			imgSlots[i] = []postImageSlot{{URL: url, Line: bandLine + 1}}
		}
		offsets[i] = lineCount
		// Not lipgloss.Height: it's strings.Count(s, "\n")+1, which treats
		// rendered's own trailing "\n" as a phantom extra line. That's right
		// for a whole-content string measured once, but wrong per-message
		// here — concatenating N such strings and re-splitting on "\n" (as
		// the viewport does) yields N real lines + 1 trailing empty line
		// total, not N*(realLines+1). Summing the inflated per-message
		// heights desyncs these offsets from the viewport's actual line
		// count, which silently breaks scrolling (pageNav computes a
		// YOffset the viewport's own maxYOffset() clamps right back down).
		h := strings.Count(rendered, "\n")
		heights[i] = h
		lineCount += h
		sb.WriteString(rendered)
	}
	return sb.String(), offsets, heights, imgSlots
}

// renderActionLine renders a /me-style action message in classic IRC form:
// "* username body *", right-aligned timestamp trailing the last wrapped
// line — no username bracket, matching how real IRC clients narrate actions
// in the third person. The API returns IsAction messages with Body already
// stripped of the username (just the action text), so it's assembled here.
func renderActionLine(username, body, ts string, viewportWidth int, currentUser string, colorNicks bool) string {
	username = sanitize.Strip(username)
	const suffix = " *"
	tsWidth := lipgloss.Width(ts)
	const tsGap = 2

	usernameStyle := otherNickStyle(username, colorNicks)
	if currentUser != "" && username == currentUser {
		usernameStyle = theme.MeHighlight
	}

	prefix := "* " + usernameStyle.Render(username) + " "
	rawPrefixWidth := len(username) + 3 // "* " + " "
	indent := strings.Repeat(" ", rawPrefixWidth)

	bodyWidth := max(viewportWidth-rawPrefixWidth-len(suffix)-tsWidth-tsGap, 10)

	body = markdown.RenderInline(strings.TrimRight(body, "\n"), currentUser)
	lines := strings.Split(lipgloss.NewStyle().Width(bodyWidth).Render(body), "\n")
	last := len(lines) - 1

	var sb strings.Builder
	for i, line := range lines {
		p := indent
		if i == 0 {
			p = prefix
		}
		if i == last {
			// lipgloss pads every wrapped line to bodyWidth; trim that back off
			// so the closing "*" sits right after the text instead of being
			// pushed out to the right edge, then re-pad after it so the
			// timestamp still lands flush right.
			trimmed := strings.TrimRight(line, " ")
			content := trimmed + suffix
			pad := max(bodyWidth+len(suffix)-lipgloss.Width(content), 0)
			sb.WriteString(p + content + strings.Repeat(" ", pad) + strings.Repeat(" ", tsGap) + theme.Subtle.Render(ts) + "\n")
		} else {
			sb.WriteString(p + line + "\n")
		}
	}
	return sb.String()
}

// renderSystemNotice renders a local-only notice (e.g. a /help reply) as a
// muted, word-wrapped block prefixed with "*** " — distinct from real chat
// messages: no username bracket/bubble, no timestamp column, since it was
// never sent to or stored by the server.
func renderSystemNotice(body string, viewportWidth int) string {
	if viewportWidth < 10 {
		viewportWidth = 80
	}
	const prefix = "*** "
	bodyWidth := max(viewportWidth-len(prefix), 10)
	indent := strings.Repeat(" ", len(prefix))

	lines := strings.Split(lipgloss.NewStyle().Width(bodyWidth).Render(strings.TrimRight(body, "\n")), "\n")
	var sb strings.Builder
	for i, line := range lines {
		p := indent
		if i == 0 {
			p = prefix
		}
		sb.WriteString(theme.Subtle.Render(p+line) + "\n")
	}
	return sb.String()
}

// renderChatMessages renders a list of chat messages as bordered bubbles sized
// to their content (up to 75% of viewportWidth).
// Messages from currentUser use ActiveBorder (cyan) and are right-aligned.
// Others use Border (dim green) on the left.
// Pass currentUser="" to render all messages left-aligned (chatrooms).
func renderChatMessages(msgs []model.Message, currentUser string, loc *time.Location, timeDisplayFormat string, viewportWidth int) string {
	return renderChatMessagesStyled(msgs, currentUser, loc, timeDisplayFormat, viewportWidth, 0)
}

// renderChatMessagesStyled is renderChatMessages plus style/attachment
// support; frame drives the slow/wave/glitch animated styles.
// renderChatMessages is a thin wrapper passing 0, so its existing call sites
// are unaffected. Unlike cIRC's renderCircMessagesStyled, this has no
// spoiler handling; "art" is drawn verbatim inside the bubble.
func renderChatMessagesStyled(msgs []model.Message, currentUser string, loc *time.Location, timeDisplayFormat string, viewportWidth int, frame int) string {
	if viewportWidth < 8 {
		viewportWidth = 80
	}
	// Maximum inner content width: 3/4 of viewport, minus 4 for border(2) + padding(2).
	maxContentW := max(viewportWidth*3/4-4, 4)

	var sb strings.Builder
	for _, msg := range msgs {
		if msg.IsSystem {
			sb.WriteString(renderSystemNotice(msg.Body, viewportWidth))
			sb.WriteString("\n")
			continue
		}
		if msg.Deleted {
			// Before the IsAction check: a deleted /me must render as a tombstone.
			msg = model.Message{ID: msg.ID, From: msg.From, CreatedAt: msg.CreatedAt, Body: "[DELETED]", Deleted: true}
		}
		ts := displayTime(msg.CreatedAt, loc, timeDisplayFormat, true)
		if msg.IsAction {
			sb.WriteString(renderActionLine(msg.From.Username, msg.Body, ts, viewportWidth, currentUser, false))
			sb.WriteString("\n")
			continue
		}
		isMe := currentUser != "" && msg.From.Username == currentUser
		username := sanitize.Strip(msg.From.Username)

		var header string
		if isMe {
			header = theme.Subtle.Render(ts) + "  " + theme.Highlight.Render("@"+username)
		} else {
			header = theme.Highlight.Render("@"+username) + "  " + theme.Subtle.Render(ts)
		}

		displayBody := messageDisplayBody(msg)
		attachments := renderAttachments(messageAttachments(msg))
		// ASCII art is column-sensitive: drawn verbatim, never wrapped, and
		// allowed past the 3/4 cap (it is up to 80 columns); lines too wide
		// for the screen are cut instead.
		art := slices.Contains(msg.Style, styleArt)
		capW := maxContentW
		if art {
			capW = max(viewportWidth-4, 4)
			lines := strings.Split(strings.TrimRight(msg.Body, "\n"), "\n")
			for i, l := range lines {
				lines[i] = ansi.Truncate(l, capW, "")
			}
			displayBody = strings.Join(lines, "\n")
		}

		// Natural inner width: widest of the header, each raw body line, and
		// each attachment line, capped at max.
		naturalW := lipgloss.Width(header)
		for line := range strings.SplitSeq(displayBody, "\n") {
			if w := lipgloss.Width(line); w > naturalW {
				naturalW = w
			}
		}
		for line := range strings.SplitSeq(attachments, "\n") {
			if w := lipgloss.Width(line); w > naturalW {
				naturalW = w
			}
		}
		naturalW = min(naturalW, capW)

		body := displayBody
		if msg.Deleted {
			body = theme.Subtle.Render(displayBody)
		} else if !art {
			raw := hardBreaks(substituteChars(displayBody, msg.ID, msg.Style, frame))
			body = applyAttributeStyle(strings.TrimRight(markdown.Render(raw, naturalW), "\n"), msg.Style)
		}
		if slices.Contains(msg.Style, styleBlink) && !blinkVisible(frame) {
			bodyLines := strings.Split(body, "\n")
			for i := range bodyLines {
				bodyLines[i] = strings.Repeat(" ", lipgloss.Width(bodyLines[i]))
			}
			body = strings.Join(bodyLines, "\n")
		}
		rows := []string{header}
		if body != "" {
			rows = append(rows, body)
		}
		if attachments != "" {
			rows = append(rows, attachments)
		}
		content := lipgloss.JoinVertical(lipgloss.Left, rows...)

		if isMe {
			bubble := theme.ActiveBorder.Render(content)
			leftPad := strings.Repeat(" ", max(viewportWidth-naturalW-4, 0))
			for line := range strings.SplitSeq(bubble, "\n") {
				sb.WriteString(leftPad + line + "\n")
			}
		} else {
			sb.WriteString(theme.Border.Render(content) + "\n")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// cmailBodyCacheEntry mirrors chatBodyCacheEntry (Chatrooms' equivalent
// cache) minus the revealed/muted fields — C-Mail has no spoiler-reveal or
// mute concept, confirmed by renderChatMessagesWithSelection's signature
// taking neither. Never populated for messages with an animated style (see
// hasAnimatedStyle) — those must redraw every animation frame regardless.
type cmailBodyCacheEntry struct {
	rendered            string
	width               int
	currentUser         string
	timeDisplayFormat   string
	inlineImagesEnabled bool
	body                string
	deleted             bool
	themeName           string
}

// renderChatMessagesWithSelection renders msgs exactly like
// renderChatMessagesStyled (byte-identical when selectedID == ""),
// additionally returning each message's start-line offset and rendered
// line-height (1:1 with msgs), and highlighting the message whose ID
// matches selectedID with theme.SelectedRow — the same approach
// renderCircMessagesWithSelection uses.
// inlineImagesEnabled behaves exactly as documented on
// renderCircMessagesWithSelection — additive image bands, never replacing
// existing content, imgSlots 1:1 with msgs. realRows (keyed by
// cmailMsgImageKey) supplies each image's already-known real row count, if
// any — see chatImageBandRows. cache memoizes each non-animated message's
// rendered body by ID, mirroring renderCircMessagesWithSelection's cache —
// critical since styleAnimTickMsg calls this ~6.7x/sec for as long as any
// animated-style message is loaded.
func renderChatMessagesWithSelection(msgs []model.Message, currentUser string, loc *time.Location, timeDisplayFormat string, viewportWidth int, frame int, selectedID string, inlineImagesEnabled bool, realRows map[string]int, cache map[string]cmailBodyCacheEntry) (content string, offsets []int, heights []int, imgSlots [][]postImageSlot) {
	offsets = make([]int, len(msgs))
	heights = make([]int, len(msgs))
	imgSlots = make([][]postImageSlot, len(msgs))
	var sb strings.Builder
	var lineCount int
	for i, msg := range msgs {
		url := ""
		renderMsg := msg
		if inlineImagesEnabled && !msg.IsSystem {
			url = chatInlineImageURL(msg)
			if url != "" {
				renderMsg = sanitizeChatMessageForInlineImage(msg, url)
			}
		}
		animated := hasAnimatedStyle(msg.Style)
		themeName := theme.CurrentName()

		rendered, ok := "", false
		if !animated {
			if e, hit := cache[msg.ID]; hit && e.width == viewportWidth && e.currentUser == currentUser &&
				e.timeDisplayFormat == timeDisplayFormat && e.inlineImagesEnabled == inlineImagesEnabled &&
				e.body == msg.Body && e.deleted == msg.Deleted && e.themeName == themeName {
				rendered, ok = e.rendered, true
			}
		}
		if !ok {
			rendered = renderChatMessagesStyled([]model.Message{renderMsg}, currentUser, loc, timeDisplayFormat, viewportWidth, frame)
			if !animated && cache != nil {
				cache[msg.ID] = cmailBodyCacheEntry{
					rendered: rendered, width: viewportWidth, currentUser: currentUser,
					timeDisplayFormat: timeDisplayFormat, inlineImagesEnabled: inlineImagesEnabled,
					body: msg.Body, deleted: msg.Deleted, themeName: themeName,
				}
			}
		}
		if selectedID != "" && msg.ID == selectedID {
			plain := strings.TrimSuffix(ansi.Strip(rendered), "\n")
			rendered = theme.SelectedRow.Width(viewportWidth).Render(plain) + "\n"
		}
		if url != "" {
			bandLine := strings.Count(rendered, "\n")
			bandRows := chatImageBandRows(realRows, cmailMsgImageKey(msg.ID))
			rendered += strings.Repeat("\n", bandRows)
			imgSlots[i] = []postImageSlot{{URL: url, Line: bandLine + 1}}
		}
		offsets[i] = lineCount
		h := strings.Count(rendered, "\n")
		heights[i] = h
		lineCount += h
		sb.WriteString(rendered)
	}
	return sb.String(), offsets, heights, imgSlots
}
