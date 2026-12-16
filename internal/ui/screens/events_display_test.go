package screens

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ragnar/cyber-tui/internal/model"
)

var evNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func evPost() model.Post {
	return model.Post{
		ID: "p1", AuthorUsername: "op", Title: "saturday stream.", Content: "body",
		Event: &model.Event{
			Title:            "saturday stream",
			StartAt:          time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC),
			UTCOffsetMinutes: 60,
			Location:         "cIRC #music",
		},
	}
}

func withNow(t *testing.T, now time.Time) {
	t.Helper()
	prev := timeNow
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = prev })
}

func TestEventCardLine_TitleDedupAndLocation(t *testing.T) {
	p := evPost()
	got := ansi.Strip(eventCardLine(p, 200, evNow))
	if want := "◷ Thu 24 Dec 19:00 UTC+1 · in 15d 6h · cIRC #music"; got != want {
		t.Errorf("deduped line = %q, want %q", got, want)
	}

	p.Event = &model.Event{Title: "release party", StartAt: p.Event.StartAt, UTCOffsetMinutes: 60}
	got = ansi.Strip(eventCardLine(p, 200, evNow))
	if want := "◷ release party · Thu 24 Dec 19:00 UTC+1 · in 15d 6h"; got != want {
		t.Errorf("distinct-title line = %q, want %q", got, want)
	}

	if got := ansi.Strip(eventCardLine(p, 20, evNow)); ansi.StringWidth(got) > 20 {
		t.Errorf("line not truncated to width: %q", got)
	}
}

func TestRenderPostBody_EventLineHiddenBehindCW(t *testing.T) {
	withNow(t, evNow)
	p := evPost()
	p.ContentWarning = "spoilers"

	gated, _ := renderPostBody(p, false, false, 100, time.UTC, "datetime", postMaxBodyLines, false, false, false)
	gated = ansi.Strip(gated)
	if !strings.Contains(gated, "◷") {
		t.Error("gated card should still show the ◷ header icon")
	}
	if strings.Contains(gated, "UTC+1") {
		t.Errorf("gated card should not show the event line:\n%s", gated)
	}

	revealed, _ := renderPostBody(p, false, false, 100, time.UTC, "datetime", postMaxBodyLines, false, false, true)
	if !strings.Contains(ansi.Strip(revealed), "Thu 24 Dec 19:00 UTC+1 · in 15d 6h") {
		t.Errorf("revealed card should show the event line:\n%s", ansi.Strip(revealed))
	}
}

func TestFeedRenderPost_EventStatusRefreshesEachMinute(t *testing.T) {
	p := evPost()
	p.Event.StartAt = evNow.Add(2 * time.Hour)
	m := NewFeedModel()
	m.width = 100

	withNow(t, evNow)
	first, _ := m.renderPost(p, false)
	if !strings.Contains(ansi.Strip(first), "in 2h") {
		t.Fatalf("first render missing \"in 2h\":\n%s", ansi.Strip(first))
	}

	withNow(t, evNow.Add(time.Minute))
	second, _ := m.renderPost(p, false)
	if !strings.Contains(ansi.Strip(second), "in 1h 59m") {
		t.Errorf("render a minute later should show \"in 1h 59m\" (stale cache?):\n%s", ansi.Strip(second))
	}
}

func evDetail(t *testing.T, loc *time.Location, user string) PostDetailModel {
	t.Helper()
	withNow(t, evNow)
	m := NewPostDetailModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
	m = m.SetCurrentUsername(user)
	m = m.SetLocation(loc)
	m = m.SetPost(evPost())
	return m
}

func pdText(m PostDetailModel) string { return ansi.Strip(m.View()) }

func TestPostDetail_EventBox_YouLine(t *testing.T) {
	same := pdText(evDetail(t, time.FixedZone("CET", 3600), "me"))
	if !strings.Contains(same, "Thu, 24 Dec 2026, 19:00 UTC+1") {
		t.Errorf("box missing author-offset start:\n%s", same)
	}
	if strings.Contains(same, "You:") {
		t.Error("You: line shown although viewer offset equals author offset")
	}
	if !strings.Contains(same, "⌖ cIRC #music") || !strings.Contains(same, "in 15d 6h") {
		t.Errorf("box missing location or status:\n%s", same)
	}

	other := pdText(evDetail(t, time.UTC, "me"))
	if !strings.Contains(other, "You: Thu, 24 Dec 2026, 18:00 UTC") {
		t.Errorf("You: line missing for a different viewer offset:\n%s", other)
	}
}

func TestPostDetail_EventBox_HiddenBehindCW(t *testing.T) {
	withNow(t, evNow)
	m := NewPostDetailModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
	m = m.SetCurrentUsername("me")
	p := evPost()
	p.ContentWarning = "spoilers"
	m = m.SetPost(p)
	if strings.Contains(pdText(m), "UTC+1") {
		t.Error("event box shown behind an unrevealed CW")
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")}); cmd != nil {
		t.Error("A should do nothing while the event is hidden")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(pdText(m), "UTC+1") {
		t.Error("event box missing after revealing the CW")
	}
}

func TestPostDetail_Attend_OptimisticRevertAndClosed(t *testing.T) {
	m := evDetail(t, time.UTC, "me")
	if !m.NeedsAttendance() {
		t.Fatal("NeedsAttendance() = false for a fresh event post")
	}
	if strings.Contains(pdText(m), "going") {
		t.Error("count shown before attendance was fetched")
	}
	if _, cmd := m.Update(keyRune('a')); cmd != nil {
		t.Error("a should be ignored before attendance is fetched")
	}

	m = m.SetAttendance("p1", model.Attendance{PostID: "p1", AttendeesCount: 12, Open: true})
	if !strings.Contains(pdText(m), "[a] attend · 12 going · [A] attendees") {
		t.Errorf("action line wrong:\n%s", pdText(m))
	}

	m, cmd := m.Update(keyRune('a'))
	if cmd == nil {
		t.Fatal("a returned no cmd")
	}
	if got, ok := cmd().(ToggleAttendMsg); !ok || got.PostID != "p1" || !got.Attend {
		t.Errorf("cmd() = %#v, want ToggleAttendMsg{p1, true}", got)
	}
	if !strings.Contains(pdText(m), "[a] attending ✓ · 13 going") {
		t.Errorf("optimistic state not shown:\n%s", pdText(m))
	}
	if _, cmd := m.Update(keyRune('a')); cmd != nil {
		t.Error("a should be ignored while a request is in flight")
	}

	reverted := m.AttendFailed("p1", false)
	if !strings.Contains(pdText(reverted), "[a] attend · 12 going") {
		t.Errorf("not reverted on failure:\n%s", pdText(reverted))
	}

	closed := m.AttendFailed("p1", true)
	if !strings.Contains(pdText(closed), "attendance closed · 12 went") {
		t.Errorf("409 should show the closed state:\n%s", pdText(closed))
	}
	if _, cmd := closed.Update(keyRune('a')); cmd != nil {
		t.Error("a should be ignored once attendance closed")
	}

	if stale := m.SetAttendance("other", model.Attendance{AttendeesCount: 99, Open: true}); strings.Contains(pdText(stale), "99") {
		t.Error("attendance for another post was applied")
	}
}

func TestPostDetail_Attend_AuthorHasNoToggle(t *testing.T) {
	m := evDetail(t, time.UTC, "op")
	m = m.SetAttendance("p1", model.Attendance{PostID: "p1", AttendeesCount: 4, Open: true})
	text := pdText(m)
	if strings.Contains(text, "[a]") || !strings.Contains(text, "4 going · [A] attendees") {
		t.Errorf("author action line wrong:\n%s", text)
	}
	if _, cmd := m.Update(keyRune('a')); cmd != nil {
		t.Error("a should be ignored for the post's author")
	}
}

func TestPostDetail_AttendeeList(t *testing.T) {
	m := evDetail(t, time.UTC, "me")
	m, cmd := m.Update(keyRune('A'))
	if cmd == nil {
		t.Fatal("A returned no cmd")
	}
	if got, ok := cmd().(FetchAttendeesMsg); !ok || got.PostID != "p1" {
		t.Errorf("cmd() = %#v, want FetchAttendeesMsg{p1}", got)
	}
	if !strings.Contains(pdText(m), "loading attendees") {
		t.Error("open list should show loading before the fetch lands")
	}
	m = m.SetAttendees("p1", []model.Attendee{{Username: "case"}, {Username: "molly"}}, nil)
	if !strings.Contains(pdText(m), "@case, @molly") {
		t.Errorf("attendees not listed:\n%s", pdText(m))
	}
	m, cmd = m.Update(keyRune('A'))
	if cmd != nil || m.AttendeesOpen() || strings.Contains(pdText(m), "@case") {
		t.Error("second A should close the list without fetching")
	}
	m, cmd = m.Update(keyRune('A'))
	if cmd == nil || !strings.Contains(pdText(m), "loading attendees") {
		t.Error("reopening the list should refetch instead of showing the old one")
	}
}

func keyRune(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

func TestPostDetail_ApplyPostEdit_EventChangeRefetchesAttendance(t *testing.T) {
	m := evDetail(t, time.UTC, "me")
	m = m.MarkAttendanceRequested()
	m = m.SetAttendance("p1", model.Attendance{PostID: "p1", AttendeesCount: 12, Open: true})

	untouched := m.ApplyPostEdit("c", "t", "", nil, false, false, time.Now(), nil, false, nil, false)
	if untouched.NeedsAttendance() {
		t.Error("an edit that leaves the event alone should not refetch attendance")
	}

	ev := *m.post.Event
	ev.StartAt = ev.StartAt.Add(time.Hour)
	moved := m.ApplyPostEdit("c", "t", "", nil, false, false, time.Now(), nil, false, &ev, true)
	if !moved.NeedsAttendance() {
		t.Error("a rescheduled event should refetch attendance")
	}
	if strings.Contains(pdText(moved), "12 going") {
		t.Error("pre-edit attendance still shown after the event changed")
	}
}

func TestPostDetail_EventBox_FitsContent(t *testing.T) {
	m := evDetail(t, time.UTC, "me")
	for _, line := range strings.Split(pdText(m), "\n") {
		if i := strings.Index(line, "╭─ ◷"); i >= 0 {
			if w := ansi.StringWidth(strings.TrimRight(line[i:], " │")); w >= 90 {
				t.Errorf("event box top is %d columns in a 100-column view, want fitted to content:\n%s", w, line)
			}
			return
		}
	}
	t.Fatalf("event box not found:\n%s", pdText(m))
}

func TestListIcons_ProfileAndBookmarks(t *testing.T) {
	p := evPost()
	p.Attachments = []model.Attachment{{Type: "image"}, {Type: "audio"}}
	reply := model.Reply{Content: "re", Attachments: []model.Attachment{{Type: "audio"}}}

	prof := NewProfileModel()
	prof, _ = prof.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if got := ansi.Strip(prof.renderPostItem(p, false)); !strings.Contains(got, "🖼  ♫  ◷") {
		t.Errorf("profile post icons missing:\n%s", got)
	}
	if got := ansi.Strip(prof.renderReplyItem(reply, false)); !strings.Contains(got, "↩  ♫ re") {
		t.Errorf("profile reply icon missing:\n%s", got)
	}

	bm := NewBookmarksModel()
	bm, _ = bm.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if got := ansi.Strip(bm.renderItem(model.Bookmark{Type: "post", Post: &p}, false)); !strings.Contains(got, "🖼  ♫  ◷") {
		t.Errorf("bookmark icons missing:\n%s", got)
	}
}
