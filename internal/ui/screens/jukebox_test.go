package screens_test

import (
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/screens"
)

func readyJukebox() screens.JukeboxModel {
	m := screens.NewJukeboxModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return m
}

func TestJukebox_ShowsTracks(t *testing.T) {
	m := readyJukebox()
	m = m.SetPosts("", []model.Post{audioPost("a1")}, "")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Song a1") {
		t.Errorf("view does not show the track:\n%s", view)
	}
}

// hideAudioInFeed is a feed setting; the Jukebox lists audio posts by design.
func TestJukebox_IgnoresHideAudioInFeed(t *testing.T) {
	m := readyJukebox()
	m, _ = m.Update(hideAudioMsg(true))
	m = m.SetPosts("", []model.Post{audioPost("a1")}, "")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Song a1") {
		t.Errorf("hideAudioInFeed hid a jukebox track:\n%s", view)
	}
}

func TestJukebox_F_OpensGenrePrompt(t *testing.T) {
	m := readyJukebox()
	m = m.SetFetching("ambient")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	if cmd == nil {
		t.Fatal("f should emit OpenGenrePromptMsg")
	}
	if got, ok := cmd().(screens.OpenGenrePromptMsg); !ok || got.Genre != "ambient" {
		t.Errorf("cmd() = %#v, want OpenGenrePromptMsg{Genre: ambient}", cmd())
	}
}

// A page fetched for an earlier genre can arrive after the filter changed.
func TestJukebox_DropsStalePages(t *testing.T) {
	m := readyJukebox()
	m = m.SetFetching("ambient")
	m = m.SetPosts("", []model.Post{audioPost("old")}, "")
	if view := ansi.Strip(m.View()); strings.Contains(view, "Song old") {
		t.Error("a page for the old genre was shown")
	}
	m = m.SetPosts("ambient", []model.Post{audioPost("new")}, "c1")
	m = m.AppendPosts("", []model.Post{audioPost("stale")}, "")
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Song new") || strings.Contains(view, "Song stale") {
		t.Errorf("want only the current genre's pages:\n%s", view)
	}
}

func TestJukebox_EmptyStates(t *testing.T) {
	m := readyJukebox()
	m = m.SetPosts("", nil, "")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "no tracks yet") {
		t.Errorf("want 'no tracks yet':\n%s", view)
	}
	m = m.SetFetching("polka")
	m = m.SetPosts("polka", nil, "")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "no tracks in genre polka") {
		t.Errorf("want 'no tracks in genre polka':\n%s", view)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "genre: polka") {
		t.Errorf("want the active genre shown:\n%s", view)
	}
}

func TestJukebox_LoadMore(t *testing.T) {
	m := readyJukebox()
	m = m.SetFetching("ambient")
	m = m.SetPosts("ambient", []model.Post{audioPost("a1")}, "c1")
	m, cmd := m.LoadMoreIfShort()
	if cmd == nil {
		t.Fatal("a short page with a cursor should load the next page")
	}
	if got, ok := cmd().(screens.LoadMoreJukeboxMsg); !ok || got.Genre != "ambient" || got.Cursor != "c1" {
		t.Errorf("cmd() = %#v, want LoadMoreJukeboxMsg{ambient, c1}", cmd())
	}
	if _, again := m.LoadMoreIfShort(); again != nil {
		t.Error("must not load again while a page is loading")
	}

	full := make([]model.Post, 30)
	for i := range full {
		full[i] = audioPost(strconv.Itoa(i))
	}
	m2 := readyJukebox()
	m2 = m2.SetPosts("", full, "c1")
	if _, cmd := m2.LoadMoreIfShort(); cmd != nil {
		t.Error("a full screen should not load automatically")
	}
}

func TestJukebox_EnterOpensPost(t *testing.T) {
	m := readyJukebox()
	m = m.SetPosts("", []model.Post{audioPost("a1")}, "")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter should open the post")
	}
	if got, ok := cmd().(screens.ShowPostMsg); !ok || got.Post.ID != "a1" {
		t.Errorf("cmd() = %#v, want ShowPostMsg for a1", cmd())
	}
}
