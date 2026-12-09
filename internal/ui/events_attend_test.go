package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/screens"
)

// attendApp returns an App with an upcoming event post open in PostDetail,
// attendance fetched (12 going, not attending) and an optimistic 'a' applied.
func attendApp(t *testing.T) *App {
	t.Helper()
	a := newTestApp()
	a.active = screenPostDetail
	a.postDetail, _ = a.postDetail.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
	a.postDetail = a.postDetail.SetCurrentUsername("me")
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", AuthorUsername: "op", Content: "x", Event: &model.Event{
		Title: "party", StartAt: time.Now().Add(48 * time.Hour), UTCOffsetMinutes: 0,
	}})
	a.postDetail = a.postDetail.SetAttendance("p1", model.Attendance{PostID: "p1", AttendeesCount: 12, Open: true})
	var cmd tea.Cmd
	a.postDetail, cmd = a.postDetail.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if cmd == nil {
		t.Fatal("a produced no ToggleAttendMsg")
	}
	return &a
}

func detailText(a *App) string { return ansi.Strip(a.postDetail.View()) }

func TestStep_FetchesAttendanceOncePerOpenedPost(t *testing.T) {
	a := newTestApp()
	a.postDetail = a.postDetail.SetCurrentUsername("me")
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", Event: &model.Event{StartAt: time.Now().Add(time.Hour)}})
	if cmd := a.step(tea.FocusMsg{}); cmd == nil {
		t.Fatal("step issued no attendance fetch for a newly opened event post")
	}
	if a.postDetail.NeedsAttendance() {
		t.Error("attendance still marked as needed after the fetch was issued")
	}
	if cmd := a.step(tea.FocusMsg{}); cmd != nil {
		t.Error("attendance fetched again on a later step")
	}
}

func TestAttendResult_409ShowsClosedAndRefetches(t *testing.T) {
	a := attendApp(t)
	err := &api.APIError{Code: "CONFLICT", Status: 409, Message: "closed"}
	a2, cmd, ok := a.handlePostDetail(attendResultMsg{postID: "p1", err: err})
	if !ok || cmd == nil {
		t.Fatal("409 not handled or no re-fetch cmd")
	}
	if a2.notifyText != "attendance has closed" {
		t.Errorf("notifyText = %q", a2.notifyText)
	}
	if !strings.Contains(detailText(a2), "attendance closed · 12 went") {
		t.Errorf("closed state not shown:\n%s", detailText(a2))
	}
}

func TestAttendResult_403RevertsAndNotifies(t *testing.T) {
	a := attendApp(t)
	err := &api.APIError{Code: "FORBIDDEN", Status: 403, Message: "blocked"}
	a2, _, _ := a.handlePostDetail(attendResultMsg{postID: "p1", err: err})
	if !strings.Contains(a2.notifyText, "blocked you") {
		t.Errorf("notifyText = %q", a2.notifyText)
	}
	if !strings.Contains(detailText(a2), "[a] attend · 12 going") {
		t.Errorf("optimistic toggle not reverted:\n%s", detailText(a2))
	}
}

func TestAttendResult_SuccessRefetchesOpenAttendeeList(t *testing.T) {
	a := attendApp(t)
	a.postDetail, _ = a.postDetail.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	a2, cmd, _ := a.handlePostDetail(attendResultMsg{postID: "p1", att: model.Attendance{PostID: "p1", Attending: true, AttendeesCount: 13, Open: true}})
	if cmd == nil {
		t.Fatal("no attendee re-fetch while the list is open")
	}
	if _, ok := cmd().(attendeesLoadedMsg); !ok {
		t.Error("re-fetch cmd did not load attendees")
	}
	if !strings.Contains(detailText(a2), "[a] attending ✓ · 13 going") {
		t.Errorf("server attendance not adopted:\n%s", detailText(a2))
	}
}

func TestAttendResult_StalePostIgnored(t *testing.T) {
	a := attendApp(t)
	a2, _, _ := a.handlePostDetail(attendResultMsg{postID: "other", att: model.Attendance{AttendeesCount: 99, Open: true}})
	if strings.Contains(detailText(a2), "99") {
		t.Error("result for another post was applied")
	}
}

func TestFetchAttendees_AlsoRefetchesCount(t *testing.T) {
	a := newTestApp()
	_, cmd, _ := a.handlePostDetail(screens.FetchAttendeesMsg{PostID: "p1"})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("cmd() = %T, want tea.BatchMsg", cmd())
	}
	var gotList, gotCount bool
	for _, c := range batch {
		switch c().(type) {
		case attendeesLoadedMsg:
			gotList = true
		case attendanceLoadedMsg:
			gotCount = true
		}
	}
	if !gotList || !gotCount {
		t.Errorf("attendees fetched = %v, attendance fetched = %v; want both", gotList, gotCount)
	}
}
