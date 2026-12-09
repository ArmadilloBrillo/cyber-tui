package screens

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ragnar/cyber-tui/internal/model"
)

var eventTestNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func newTestEventPrompt(t *testing.T, ev *model.Event, origStart time.Time, loc *time.Location) EventPromptModel {
	t.Helper()
	m := NewEventPromptModel()
	m.now = func() time.Time { return eventTestNow }
	m, _ = m.Open(ev, origStart, loc)
	return m
}

func setEventFields(m EventPromptModel, title, date, start, end, link string) EventPromptModel {
	m.inputs[eventFieldTitle].SetValue(title)
	m.inputs[eventFieldDate].SetValue(date)
	m.inputs[eventFieldStart].SetValue(start)
	m.inputs[eventFieldEnd].SetValue(end)
	m.inputs[eventFieldLink].SetValue(link)
	return m
}

func TestEventPromptBuild_Validation(t *testing.T) {
	pastStart := time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	tests := []struct {
		name                          string
		origStart                     time.Time
		title, date, start, end, link string
		wantErr                       string
	}{
		{"valid", time.Time{}, "party", "2026-12-24", "19:00", "22:00", "https://example.com", ""},
		{"missing title", time.Time{}, "  ", "2026-12-24", "19:00", "", "", "title required"},
		{"bad date", time.Time{}, "party", "2026-12", "19:00", "", "", "date must be YYYY-MM-DD"},
		{"impossible date", time.Time{}, "party", "2026-02-30", "19:00", "", "", "date must be YYYY-MM-DD"},
		{"bad start", time.Time{}, "party", "2026-12-24", "25:00", "", "", "start must be HH:MM"},
		{"bad end", time.Time{}, "party", "2026-12-24", "19:00", "2", "", "end must be HH:MM or empty"},
		{"past start on create", time.Time{}, "party", "2026-12-01", "18:00", "", "", "start must be in the future"},
		{"past start unchanged on edit", pastStart, "party", "2026-12-01", "18:00", "", "", ""},
		{"past start changed on edit", pastStart, "party", "2026-12-01", "18:30", "", "", "start must be in the future"},
		{"link without https", time.Time{}, "party", "2026-12-24", "19:00", "", "http://example.com", "link must start with https://"},
		{"bare https link", time.Time{}, "party", "2026-12-24", "19:00", "", "https://", "link must start with https://"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestEventPrompt(t, nil, tt.origStart, time.UTC)
			m = setEventFields(m, tt.title, tt.date, tt.start, tt.end, tt.link)
			_, err := m.Build()
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tt.wantErr {
				t.Errorf("Build() error = %q, want %q", got, tt.wantErr)
			}
		})
	}
}

func TestEventPromptBuild_EndNotAfterStartRollsToNextDay(t *testing.T) {
	for _, end := range []string{"01:00", "19:00"} {
		m := newTestEventPrompt(t, nil, time.Time{}, time.UTC)
		m = setEventFields(m, "party", "2026-12-24", "19:00", end, "")
		ev, err := m.Build()
		if err != nil {
			t.Fatalf("end %s: Build() error = %v", end, err)
		}
		if ev.EndAt.Day() != 25 {
			t.Errorf("end %s: EndAt = %v, want on 25 Dec", end, ev.EndAt)
		}
	}
}

func TestEventPromptBuild_UsesSelectedOffset(t *testing.T) {
	m := newTestEventPrompt(t, nil, time.Time{}, time.FixedZone("", 3600))
	m = setEventFields(m, "party", "2026-12-24", "19:00", "", "")
	ev, err := m.Build()
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if ev.UTCOffsetMinutes != 60 {
		t.Errorf("UTCOffsetMinutes = %d, want 60", ev.UTCOffsetMinutes)
	}
	if want := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC); !ev.StartAt.Equal(want) {
		t.Errorf("StartAt = %v, want %v", ev.StartAt, want)
	}
}

func TestEventPromptOpen_DefaultOffsetSnapsToNearest(t *testing.T) {
	m := newTestEventPrompt(t, nil, time.Time{}, time.FixedZone("", 65*60))
	if got := EventOffsets[m.offsetIdx]; got != 60 {
		t.Errorf("offset = %d, want 60", got)
	}
}

func TestEventPromptOffset_CyclingStopsAtBounds(t *testing.T) {
	m := newTestEventPrompt(t, nil, time.Time{}, time.FixedZone("", -720*60))
	m.focus = eventFieldOffset
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if m.offsetIdx != 0 {
		t.Errorf("offsetIdx after left at start = %d, want 0", m.offsetIdx)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.offsetIdx != 1 {
		t.Errorf("offsetIdx after right = %d, want 1", m.offsetIdx)
	}
	m.offsetIdx = len(EventOffsets) - 1
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.offsetIdx != len(EventOffsets)-1 {
		t.Errorf("offsetIdx after right at end = %d, want %d", m.offsetIdx, len(EventOffsets)-1)
	}
}

func TestEventPromptOpen_PrefillsExistingEvent(t *testing.T) {
	ev := &model.Event{
		Title:            "party",
		Location:         "cIRC #music",
		Link:             "https://example.com",
		StartAt:          time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC),
		EndAt:            time.Date(2026, 12, 24, 21, 0, 0, 0, time.UTC),
		UTCOffsetMinutes: 60,
	}
	m := newTestEventPrompt(t, ev, ev.StartAt, time.UTC)
	got, err := m.Build()
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if got.Title != ev.Title || got.Location != ev.Location || got.Link != ev.Link ||
		!got.StartAt.Equal(ev.StartAt) || !got.EndAt.Equal(ev.EndAt) || got.UTCOffsetMinutes != 60 {
		t.Errorf("Build() = %+v, want %+v", got, *ev)
	}
	if v := m.inputs[eventFieldStart].Value(); v != "19:00" {
		t.Errorf("start field = %q, want 19:00 (author offset)", v)
	}
}

func typeIntoEvent(m EventPromptModel, s string) EventPromptModel {
	for _, r := range s {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m
}

func TestEventPrompt_DigitMasking(t *testing.T) {
	m := newTestEventPrompt(t, nil, time.Time{}, time.UTC)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = typeIntoEvent(m, "2026x1224999")
	if v := m.inputs[eventFieldDate].Value(); v != "2026-12-24" {
		t.Errorf("date = %q, want 2026-12-24", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = typeIntoEvent(m, "193")
	if v := m.inputs[eventFieldStart].Value(); v != "19:3" {
		t.Errorf("start = %q, want 19:3", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if v := m.inputs[eventFieldStart].Value(); v != "19" {
		t.Errorf("start after backspace = %q, want 19 (dangling separator dropped)", v)
	}
	m = typeIntoEvent(m, "30")
	if v := m.inputs[eventFieldStart].Value(); v != "19:30" {
		t.Errorf("start = %q, want 19:30", v)
	}
}

func TestEventPromptPreview(t *testing.T) {
	m := newTestEventPrompt(t, nil, time.Time{}, time.UTC)
	if got, ok := m.Preview(); ok || got != "title required" {
		t.Errorf("Preview() = %q, %v; want the title error", got, ok)
	}
	m = setEventFields(m, "party", "2026-12-24", "19:00", "22:00", "")
	got, ok := m.Preview()
	if !ok || got != "Thu, 24 Dec 2026, 19:00 UTC · 3h · in 15d 7h" {
		t.Errorf("Preview() = %q, %v", got, ok)
	}
}

func TestPostComposePanel_EventRowAndHeight(t *testing.T) {
	p := NewPostComposePanel(80)
	p, _ = p.Open(true)
	base := p.PanelHeight()
	ev := &model.Event{Title: "party", StartAt: time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC), UTCOffsetMinutes: 60}
	p = p.SetPendingEvent(ev)
	if p.PanelHeight() != base+1 {
		t.Errorf("PanelHeight() = %d, want %d", p.PanelHeight(), base+1)
	}
	if !strings.Contains(p.View(), "event  party · Thu 24 Dec 19:00 UTC+1") {
		t.Errorf("View() missing event row:\n%s", p.View())
	}
	if got := strings.Count(p.View(), "\n") + 1; got != p.PanelHeight() {
		t.Errorf("rendered %d rows, PanelHeight() = %d", got, p.PanelHeight())
	}
	p, _ = p.Open(true)
	if p.PendingEvent() != nil || p.EventTouched() {
		t.Error("Open() must reset the event state")
	}
}

func TestPostComposePanel_OpenForEdit_LoadsEventAndDropsEventsTopic(t *testing.T) {
	ev := &model.Event{Title: "party", StartAt: time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)}
	p := NewPostComposePanel(80)
	p, _ = p.OpenForEdit(model.Post{Topics: []string{"music", "events"}, Event: ev})
	if p.TopicsRaw() != "music" {
		t.Errorf("TopicsRaw() = %q, want music", p.TopicsRaw())
	}
	if p.PendingEvent() != ev || p.OriginalEvent() != ev || p.EventTouched() {
		t.Error("OpenForEdit() must load the event untouched")
	}
	p = p.SetPendingEvent(nil)
	if p.PendingEvent() != nil || !p.EventTouched() {
		t.Error("removing the post's event must mark it touched")
	}
}

func TestPostComposePanel_RemoveWithoutEventStaysUntouched(t *testing.T) {
	p := NewPostComposePanel(80)
	p, _ = p.OpenForEdit(model.Post{})
	p = p.SetPendingEvent(nil)
	if p.EventTouched() {
		t.Error("removing an event the post never had must not touch the event field")
	}
}

func TestParseTopics_DropsEvents(t *testing.T) {
	if got := ParseTopics("music, Events, go"); !slices.Equal(got, []string{"music", "go"}) {
		t.Errorf("ParseTopics() = %v, want [music go]", got)
	}
}

func TestApplyPostEdit_MergesEvent(t *testing.T) {
	ev := &model.Event{Title: "party"}
	post := model.Post{ID: "p1", Topics: []string{"music", "events"}, Event: ev}

	d := NewPostDetailModel().SetPost(post)
	d = d.ApplyPostEdit("c", "t", "", []string{"music"}, true, false, time.Now(), nil, false, nil, false)
	if d.post.Event != ev || !slices.Equal(d.post.Topics, []string{"music", "events"}) {
		t.Errorf("untouched edit: Event = %v, Topics = %v; want event kept and events topic", d.post.Event, d.post.Topics)
	}
	d = d.ApplyPostEdit("c", "t", "", []string{"music"}, true, false, time.Now(), nil, false, nil, true)
	if d.post.Event != nil || !slices.Equal(d.post.Topics, []string{"music"}) {
		t.Errorf("removed event: Event = %v, Topics = %v; want nil and no events topic", d.post.Event, d.post.Topics)
	}

	f := NewFeedModel().SetPosts([]model.Post{{ID: "p1", Topics: []string{"music"}}}, "")
	f = f.ApplyPostEdit("p1", "c", "t", "", []string{"music"}, true, false, time.Now(), nil, false, ev, true)
	if f.posts[0].Event != ev || !slices.Equal(f.posts[0].Topics, []string{"music", "events"}) {
		t.Errorf("feed: Event = %v, Topics = %v; want new event and events topic", f.posts[0].Event, f.posts[0].Topics)
	}
}

func TestEventPrompt_DigitMaskingEditsAtCursor(t *testing.T) {
	m := newTestEventPrompt(t, nil, time.Time{}, time.UTC)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = typeIntoEvent(m, "20261224")
	date := func() (string, int) { return m.inputs[eventFieldDate].Value(), m.inputs[eventFieldDate].Position() }
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	for range 5 {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	}
	if _, pos := date(); pos != 5 {
		t.Fatalf("cursor = %d, want 5 (before the month)", pos)
	}
	m = typeIntoEvent(m, "0")
	if v, pos := date(); v != "2026-02-24" || pos != 6 {
		t.Errorf("overwrite: date = %q pos %d, want 2026-02-24 pos 6", v, pos)
	}
	m = typeIntoEvent(m, "3")
	if v, pos := date(); v != "2026-03-24" || pos != 8 {
		t.Errorf("overwrite across separator: date = %q pos %d, want 2026-03-24 pos 8", v, pos)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if v, pos := date(); v != "2026-02-4" || pos != 6 {
		t.Errorf("backspace in middle: date = %q pos %d, want 2026-02-4 pos 6", v, pos)
	}
}

func TestEventPrompt_TypedSeparators(t *testing.T) {
	m := newTestEventPrompt(t, nil, time.Time{}, time.UTC)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	date := func() (string, int) { return m.inputs[eventFieldDate].Value(), m.inputs[eventFieldDate].Position() }

	m = typeIntoEvent(m, "2026-")
	if v, pos := date(); v != "2026-" || pos != 5 {
		t.Errorf("typed separator: date = %q pos %d, want 2026- pos 5", v, pos)
	}
	m = typeIntoEvent(m, "-")
	if v, _ := date(); v != "2026-" {
		t.Errorf("second separator: date = %q, want 2026-", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if v, _ := date(); v != "2026" {
		t.Errorf("backspace: date = %q, want 2026 (only the separator removed)", v)
	}
	m = typeIntoEvent(m, "-12-24")
	if v, _ := date(); v != "2026-12-24" {
		t.Errorf("typed with separators: date = %q, want 2026-12-24", v)
	}
	m = typeIntoEvent(m, "-")
	if v, _ := date(); v != "2026-12-24" {
		t.Errorf("separator after the last group: date = %q, want 2026-12-24", v)
	}

	// cursor on the separator before the month: "-" steps over it
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	for range 4 {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	}
	m = typeIntoEvent(m, "-")
	if v, pos := date(); v != "2026-12-24" || pos != 5 {
		t.Errorf("step over: date = %q pos %d, want 2026-12-24 pos 5", v, pos)
	}
	m = typeIntoEvent(m, "0")
	if v, _ := date(); v != "2026-02-24" {
		t.Errorf("overwrite after step: date = %q, want 2026-02-24", v)
	}

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = typeIntoEvent(m, "19:30")
	if v := m.inputs[eventFieldStart].Value(); v != "19:30" {
		t.Errorf("start = %q, want 19:30", v)
	}
}
