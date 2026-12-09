package screens

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
)

type eventField int

const (
	eventFieldTitle eventField = iota
	eventFieldDate
	eventFieldStart
	eventFieldEnd
	eventFieldOffset
	eventFieldLocation
	eventFieldLink
	eventFieldCount
)

// Limits from docs/00-latest-api-reference.md ("Events").
const (
	eventTitleCharLimit    = 100
	eventLocationCharLimit = 100
	eventLinkCharLimit     = 500
)

// EventPromptModel is the ctrl+e "event" modal for the post compose panel:
// title, date, start, optional end, a fixed UTC offset, location and link.
// It never talks to the network; App reads Build on ctrl+s.
type EventPromptModel struct {
	inputs    [eventFieldCount]textinput.Model // offset slot unused
	offsetIdx int                              // index into EventOffsets
	focus     eventField
	origStart time.Time // the post's current event start on edit; zero otherwise
	now       func() time.Time
}

// NewEventPromptModel builds an empty event prompt.
func NewEventPromptModel() EventPromptModel {
	m := EventPromptModel{now: time.Now}
	placeholders := [eventFieldCount]string{"title", "YYYY-MM-DD", "HH:MM", "HH:MM (optional)", "", "location (optional)", "https://... (optional)"}
	limits := [eventFieldCount]int{eventTitleCharLimit, 10, 5, 5, 0, eventLocationCharLimit, eventLinkCharLimit}
	for i := range m.inputs {
		ti := textinput.New()
		ti.Prompt = ""
		ti.Placeholder = placeholders[i]
		ti.CharLimit = limits[i]
		ti.Width = 40
		m.inputs[i] = ti
	}
	return m
}

// Open fills the fields from ev (nil = empty, offset defaulting to loc's
// current offset) and focuses the title. origStart is the post's saved
// event start when editing, which may stay in the past (API rule).
func (m EventPromptModel) Open(ev *model.Event, origStart time.Time, loc *time.Location) (EventPromptModel, tea.Cmd) {
	m.focus = eventFieldTitle
	m.origStart = origStart
	for i := range m.inputs {
		m.inputs[i].SetValue("")
		m.inputs[i].Blur()
	}
	offset := OffsetMinutesAt(m.now(), loc)
	if ev != nil {
		offset = ev.UTCOffsetMinutes
		at := ev.StartAt.In(time.FixedZone("", offset*60))
		m.inputs[eventFieldTitle].SetValue(ev.Title)
		m.inputs[eventFieldDate].SetValue(at.Format("2006-01-02"))
		m.inputs[eventFieldStart].SetValue(at.Format("15:04"))
		if !ev.EndAt.IsZero() {
			m.inputs[eventFieldEnd].SetValue(ev.EndAt.In(at.Location()).Format("15:04"))
		}
		m.inputs[eventFieldLocation].SetValue(ev.Location)
		m.inputs[eventFieldLink].SetValue(ev.Link)
	}
	m.offsetIdx = nearestOffsetIdx(offset)
	return m, m.inputs[eventFieldTitle].Focus()
}

func nearestOffsetIdx(mins int) int {
	dist := func(i int) int { return max(EventOffsets[i]-mins, mins-EventOffsets[i]) }
	best := 0
	for i := range EventOffsets {
		if dist(i) < dist(best) {
			best = i
		}
	}
	return best
}

// Build validates the fields and returns the event, or the first error.
func (m EventPromptModel) Build() (model.Event, error) {
	title := strings.TrimSpace(m.inputs[eventFieldTitle].Value())
	if title == "" {
		return model.Event{}, errors.New("title required")
	}
	offset := EventOffsets[m.offsetIdx]
	zone := time.FixedZone("", offset*60)
	date := m.inputs[eventFieldDate].Value()
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return model.Event{}, errors.New("date must be YYYY-MM-DD")
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", date+" "+m.inputs[eventFieldStart].Value(), zone)
	if err != nil {
		return model.Event{}, errors.New("start must be HH:MM")
	}
	ev := model.Event{
		Title:            title,
		Location:         strings.TrimSpace(m.inputs[eventFieldLocation].Value()),
		Link:             strings.TrimSpace(m.inputs[eventFieldLink].Value()),
		StartAt:          start,
		UTCOffsetMinutes: offset,
	}
	if endRaw := m.inputs[eventFieldEnd].Value(); endRaw != "" {
		end, err := time.ParseInLocation("2006-01-02 15:04", date+" "+endRaw, zone)
		if err != nil {
			return model.Event{}, errors.New("end must be HH:MM or empty")
		}
		if !end.After(start) {
			end = end.Add(24 * time.Hour)
		}
		ev.EndAt = end
	}
	if !start.After(m.now()) && !start.Equal(m.origStart) {
		return model.Event{}, errors.New("start must be in the future")
	}
	if ev.Link != "" && (!strings.HasPrefix(ev.Link, "https://") || len(ev.Link) == len("https://")) {
		return model.Event{}, errors.New("link must start with https://")
	}
	return ev, nil
}

func (m EventPromptModel) moveFocus(delta int) (EventPromptModel, tea.Cmd) {
	m.inputs[m.focus].Blur()
	m.focus = eventField((int(m.focus) + delta + int(eventFieldCount)) % int(eventFieldCount))
	if m.focus == eventFieldOffset {
		return m, nil
	}
	return m, m.inputs[m.focus].Focus()
}

// Update handles field input; App intercepts esc, ctrl+s and ctrl+x itself.
func (m EventPromptModel) Update(msg tea.KeyMsg) (EventPromptModel, tea.Cmd) {
	switch msg.String() {
	case "tab", "enter":
		return m.moveFocus(1)
	case "shift+tab":
		return m.moveFocus(-1)
	}
	switch m.focus {
	case eventFieldOffset:
		switch msg.String() {
		case "left":
			m.offsetIdx = max(m.offsetIdx-1, 0)
		case "right":
			m.offsetIdx = min(m.offsetIdx+1, len(EventOffsets)-1)
		}
		return m, nil
	case eventFieldDate, eventFieldStart, eventFieldEnd:
		return m.updateMasked(msg), nil
	}
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	return m, cmd
}

// updateMasked keeps the date/time fields to digits, re-inserting the
// separators after every key so only the digits are ever really edited.
func (m EventPromptModel) updateMasked(msg tea.KeyMsg) EventPromptModel {
	in := &m.inputs[m.focus]
	if msg.Type == tea.KeyRunes {
		in.SetValue(in.Value() + string(msg.Runes))
	} else {
		*in, _ = in.Update(msg)
	}
	var formatted string
	if m.focus == eventFieldDate {
		formatted = maskDigits(in.Value(), []int{4, 2, 2}, "-")
	} else {
		formatted = maskDigits(in.Value(), []int{2, 2}, ":")
	}
	if formatted != in.Value() {
		in.SetValue(formatted)
		in.CursorEnd()
	}
	return m
}

// maskDigits keeps the digits of s, at most the sum of groups, and joins
// the groups with sep, opening a group only once its first digit exists.
func maskDigits(s string, groups []int, sep string) string {
	var digits []rune
	for _, r := range s {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	var b strings.Builder
	for i, n := range groups {
		if len(digits) == 0 {
			break
		}
		if i > 0 {
			b.WriteString(sep)
		}
		n = min(n, len(digits))
		b.WriteString(string(digits[:n]))
		digits = digits[n:]
	}
	return b.String()
}

// Preview is the line under the fields: start, duration and status, or the
// first validation error.
func (m EventPromptModel) Preview() (string, bool) {
	ev, err := m.Build()
	if err != nil {
		return err.Error(), false
	}
	parts := []string{FormatEventTime(ev.StartAt, ev.UTCOffsetMinutes)}
	if d := EventDuration(ev); d != "" {
		parts = append(parts, d)
	}
	parts = append(parts, EventStatusText(ev, m.now()))
	return strings.Join(parts, " · "), true
}

// View renders the modal.
func (m EventPromptModel) View() string {
	labels := [eventFieldCount]string{"title", "date", "start", "end", "offset", "location", "link"}
	rows := []string{theme.Title.Render("Event"), ""}
	for i := range m.inputs {
		style := theme.Subtle
		if eventField(i) == m.focus {
			style = theme.Base
		}
		value := m.inputs[i].View()
		if eventField(i) == eventFieldOffset {
			value = "‹ " + OffsetLabel(EventOffsets[m.offsetIdx]) + " ›"
		}
		rows = append(rows, style.Render(fmt.Sprintf("%-9s› ", labels[i]))+value)
	}
	preview, ok := m.Preview()
	previewStyle := theme.Base
	if !ok {
		previewStyle = theme.Error
	}
	rows = append(rows, "", previewStyle.Render(preview), "",
		theme.Subtle.Render("tab next field   ←/→ offset   ctrl+s attach   ctrl+x remove   esc cancel"))
	return theme.ActiveBorder.Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}
