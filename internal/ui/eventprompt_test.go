package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/screens"
)

func feedPanelOpenApp(t *testing.T) App {
	t.Helper()
	a := loggedInApp()
	a.feed, _ = a.feed.Update(keyMsg("n"))
	if !a.feed.PanelActive() {
		t.Fatal("setup: expected Feed's new-post panel open after 'n'")
	}
	return a
}

func pressEventKey(t *testing.T, a App, msg tea.KeyMsg) App {
	t.Helper()
	got, _, _ := a.handleKeys(msg)
	return *got
}

func typeEvent(t *testing.T, a App, s string) App {
	t.Helper()
	for _, r := range s {
		if r == '\t' {
			a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyTab})
			continue
		}
		a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return a
}

func TestHandleKeys_CtrlE_OpensEventPrompt_FromFeedPanel(t *testing.T) {
	a := feedPanelOpenApp(t)
	got, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlE})
	if !consumed || !got.eventPromptOpen {
		t.Errorf("consumed = %v, eventPromptOpen = %v; want both true", consumed, got.eventPromptOpen)
	}
}

func TestHandleKeys_CtrlE_OpensEventPrompt_FromGuildPanel(t *testing.T) {
	a := setupGuildPanelOpen(t, loggedInApp())
	got, _, _ := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlE})
	if !got.eventPromptOpen {
		t.Error("expected ctrl+e to open the event prompt from the guild new-thread panel")
	}
}

func TestHandleKeys_CtrlE_OpensEventPrompt_PrefilledFromPostDetailEdit(t *testing.T) {
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	a := loggedInApp()
	a.currentUser = model.User{Username: "op", IsSupporter: true}
	a.active = screenPostDetail
	a.postDetail = a.postDetail.
		SetCurrentUsername("op").
		SetCurrentUserIsSupporter(true).
		SetPost(model.Post{ID: "p1", AuthorUsername: "op", Content: "body", CreatedAt: time.Now(),
			Event: &model.Event{Title: "party", StartAt: start, UTCOffsetMinutes: 60}})
	m, _ := a.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	a = m.(App)
	m, _ = a.Update(keyMsg("e"))
	a = m.(App)
	if !a.postDetail.EditPanelActive() {
		t.Fatal("setup: expected PostDetail's edit panel open after 'e'")
	}
	got, _, _ := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlE})
	if !got.eventPromptOpen {
		t.Fatal("expected ctrl+e to open the event prompt from the edit panel")
	}
	ev, err := got.eventPrompt.Build()
	if err != nil || ev.Title != "party" || !ev.StartAt.Equal(start) {
		t.Errorf("prefilled Build() = %+v, %v; want the post's event", ev, err)
	}
}

func TestHandleKeys_CtrlE_NoComposePanel_DoesNotOpen(t *testing.T) {
	a := loggedInApp()
	got, _, _ := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlE})
	if got.eventPromptOpen {
		t.Error("ctrl+e must not open the event prompt without a compose panel")
	}
}

func TestEventPromptKeys_AttachRemoveCancel(t *testing.T) {
	a := pressEventKey(t, feedPanelOpenApp(t), tea.KeyMsg{Type: tea.KeyCtrlE})

	a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyCtrlX})
	if !a.eventPromptOpen {
		t.Error("ctrl+x with no event to remove must keep the prompt open")
	}
	a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyCtrlS})
	if !a.eventPromptOpen {
		t.Fatal("ctrl+s on an invalid event must keep the prompt open")
	}

	date := time.Now().AddDate(0, 1, 0).Format("20060102")
	a = typeEvent(t, a, "party\t"+date+"\t1900")
	a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyCtrlS})
	if a.eventPromptOpen {
		t.Fatal("ctrl+s on a valid event must close the prompt")
	}
	pending, _ := a.feed.PanelEvent()
	if pending == nil || pending.Title != "party" {
		t.Fatalf("panel event = %+v, want party", pending)
	}

	a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyCtrlE})
	a = typeEvent(t, a, "!!!")
	a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyEsc})
	if pending, _ := a.feed.PanelEvent(); a.eventPromptOpen || pending == nil || pending.Title != "party" {
		t.Errorf("esc must close without changes; open = %v, event = %+v", a.eventPromptOpen, pending)
	}

	a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyCtrlE})
	a = pressEventKey(t, a, tea.KeyMsg{Type: tea.KeyCtrlX})
	if pending, _ := a.feed.PanelEvent(); a.eventPromptOpen || pending != nil {
		t.Errorf("ctrl+x must close and remove; open = %v, event = %+v", a.eventPromptOpen, pending)
	}
}

func TestFeedSubmit_CarriesEvent(t *testing.T) {
	a := feedPanelOpenApp(t)
	ev := model.Event{Title: "party"}
	a.feed = a.feed.SetPanelEvent(&ev)
	_, cmd := a.feed.Update(screens.ComposeSubmitMsg{Content: "hi"})
	msg, ok := cmd().(screens.SubmitNewPostMsg)
	if !ok || msg.Event == nil || msg.Event.Title != "party" {
		t.Errorf("submit = %+v, want SubmitNewPostMsg with the event", msg)
	}
}

func TestGuildSubmit_CarriesEvent(t *testing.T) {
	a := setupGuildPanelOpen(t, loggedInApp())
	ev := model.Event{Title: "party"}
	a.guilds = a.guilds.SetPanelEvent(&ev)
	_, cmd := a.guilds.Update(screens.ComposeSubmitMsg{Content: "hi"})
	msg, ok := cmd().(screens.SubmitGuildPostMsg)
	if !ok || msg.Event == nil || msg.Event.Title != "party" {
		t.Errorf("submit = %+v, want SubmitGuildPostMsg with the event", msg)
	}
}

type eventRecordingClient struct {
	*api.MockClient
	gotEvent        *model.Event
	gotEventTouched bool
	editErr         error
}

func (c *eventRecordingClient) CreatePost(content, title, slug string, topics []string, isPublic, isNSFW, repliesDisabled bool, contentWarning string, attachment *model.Attachment, event *model.Event) (model.Post, error) {
	c.gotEvent = event
	return c.MockClient.CreatePost(content, title, slug, topics, isPublic, isNSFW, repliesDisabled, contentWarning, attachment, event)
}

func (c *eventRecordingClient) CreateGuildPost(slug, content, title, postSlug string, topics []string, event *model.Event) (model.Post, error) {
	c.gotEvent = event
	return model.Post{}, nil
}

func (c *eventRecordingClient) EditPost(postID, content, title string, topics []string, isPublic, isNSFW bool, contentWarning string, attachments []model.Attachment, attachmentTouched bool, event *model.Event, eventTouched bool) error {
	c.gotEvent, c.gotEventTouched = event, eventTouched
	return c.editErr
}

func TestCreatePostCmds_PassEvent(t *testing.T) {
	ev := &model.Event{Title: "party"}
	client := &eventRecordingClient{MockClient: api.NewMockClient()}
	a := NewApp(client)

	a.createPostCmd("hi", "", "", "", nil, true, false, false, nil, ev)()
	if client.gotEvent != ev {
		t.Errorf("CreatePost event = %v, want %v", client.gotEvent, ev)
	}
	client.gotEvent = nil
	a.createGuildPostCmd("g1", "hi", "", "", nil, ev)()
	if client.gotEvent != ev {
		t.Errorf("CreateGuildPost event = %v, want %v", client.gotEvent, ev)
	}
}

func TestEditPostCmd_PassesEventAndTouched(t *testing.T) {
	ev := &model.Event{Title: "party"}
	tests := []struct {
		name    string
		event   *model.Event
		touched bool
	}{
		{"untouched", nil, false},
		{"set", ev, true},
		{"removed", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &eventRecordingClient{MockClient: api.NewMockClient()}
			a := NewApp(client)
			msg := a.editPostCmd("p1", "c", "t", "", nil, true, false, false, nil, nil, tt.event, tt.touched)()
			if client.gotEvent != tt.event || client.gotEventTouched != tt.touched {
				t.Errorf("EditPost got (%v, %v), want (%v, %v)", client.gotEvent, client.gotEventTouched, tt.event, tt.touched)
			}
			edited, ok := msg.(postEditedMsg)
			if !ok || edited.event != tt.event || edited.eventTouched != tt.touched {
				t.Errorf("postEditedMsg = %+v, want event %v touched %v", msg, tt.event, tt.touched)
			}
		})
	}
}

func TestEditPostCmd_EventEdit403_Surfaced(t *testing.T) {
	client := &eventRecordingClient{MockClient: api.NewMockClient(), editErr: &api.APIError{Status: 403}}
	a := NewApp(client)
	msg := a.editPostCmd("p1", "c", "t", "", nil, true, false, false, nil, nil, nil, true)()
	if n, ok := msg.(notifyMsg); !ok || n.level != notifyError {
		t.Errorf("editPostCmd() = %#v, want an error notifyMsg", msg)
	}
}

func TestScreenHints_CtrlE_OnlyWhereEventsCanBeAttached(t *testing.T) {
	hasEventHint := func(a App) bool {
		for _, h := range (TabsLayout{}).screenHints(&a) {
			if h.key == "Ctrl+e" {
				return true
			}
		}
		return false
	}
	if a := feedPanelOpenApp(t); !hasEventHint(a) {
		t.Error("feed new-post panel: Ctrl+e hint missing")
	}
	if a := setupGuildPanelOpen(t, loggedInApp()); !hasEventHint(a) {
		t.Error("guild new-thread panel: Ctrl+e hint missing")
	}
	if a := setupFeedFlagPromptOpen(loggedInApp()); hasEventHint(a) {
		t.Error("feed flag prompt: Ctrl+e hint shown where ctrl+e does nothing")
	}
}
