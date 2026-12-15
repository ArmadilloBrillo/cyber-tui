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

func trackPost(id string) model.Post {
	return model.Post{ID: id, AuthorUsername: "hal", RepliesCount: 3, Title: "Post title " + id, Content: "post body " + id,
		Attachments: []model.Attachment{{Type: "audio", Src: "https://youtu.be/dQw4w9WgXcQ", Title: "Song " + id, Artist: "Ramones", Genre: "punk"}}}
}

func imagesOn(m screens.JukeboxModel) screens.JukeboxModel {
	m, _ = m.Update(screens.SharedConfigMsg{InlineImagesEnabled: true})
	return m
}

// The card shows the track, like the website's Jukebox, not the post.
func TestJukebox_CardShowsTrackNotPost(t *testing.T) {
	for _, on := range []bool{false, true} {
		m := readyJukebox()
		if on {
			m = imagesOn(m)
		}
		m = m.SetPosts("", []model.Post{trackPost("a1")}, "")
		view := ansi.Strip(m.View())
		for _, want := range []string{"Song a1", "Ramones", "[punk]", "@hal (3 ↩)"} {
			if !strings.Contains(view, want) {
				t.Errorf("images=%v: view lacks %q:\n%s", on, want, view)
			}
		}
		for _, unwanted := range []string{"post body a1", "Post title a1"} {
			if strings.Contains(view, unwanted) {
				t.Errorf("images=%v: view shows post content %q:\n%s", on, unwanted, view)
			}
		}
	}
}

func TestJukebox_CoverSlot(t *testing.T) {
	m := imagesOn(readyJukebox())
	m = m.SetPosts("", []model.Post{trackPost("a1")}, "")
	slots := m.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("slots = %#v, want one cover", slots)
	}
	s := slots[0]
	if s.URL != "https://img.youtube.com/vi/dQw4w9WgXcQ/mqdefault.jpg" || s.ColIndent != 2 || s.MaxCols != 27 || s.MaxRows != 6 || !s.Cover || s.Key != "jukebox:a1:cover" {
		t.Errorf("slot = %#v, want the thumbnail at col 2, 27x6, Cover", s)
	}
}

func TestJukebox_NoCoverSlot(t *testing.T) {
	cases := []struct {
		name  string
		m     screens.JukeboxModel
		posts []model.Post
	}{
		{"images off", readyJukebox(), []model.Post{trackPost("a1")}},
	}
	narrow := screens.NewJukeboxModel()
	narrow, _ = narrow.Update(tea.WindowSizeMsg{Width: 50, Height: 24})
	cases = append(cases, struct {
		name  string
		m     screens.JukeboxModel
		posts []model.Post
	}{"narrow terminal", imagesOn(narrow), []model.Post{trackPost("a1")}})
	for _, tc := range cases {
		m := tc.m.SetPosts("", tc.posts, "")
		if slots := m.VisibleInlineImages(); len(slots) != 0 {
			t.Errorf("%s: slots = %#v, want none", tc.name, slots)
		}
	}
}

func TestJukebox_LongTitleWrapsToTwoLines(t *testing.T) {
	p := trackPost("a1")
	p.Attachments[0].Title = strings.Repeat("word ", 40) + "LASTWORD"
	m := readyJukebox().SetPosts("", []model.Post{p}, "")
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "…") || strings.Contains(view, "LASTWORD") {
		t.Errorf("want the title cut with …:\n%s", view)
	}
	if n := strings.Count(view, "word"); n == 0 || n >= 40 {
		t.Errorf("title shown %d times in pieces, want a two-line cut:\n%s", n, view)
	}
}

// The Jukebox shows only tracks; a content warning is left to post detail.
func TestJukebox_ContentWarningNotShown(t *testing.T) {
	cw := trackPost("a1")
	cw.ContentWarning = "loud"
	m := imagesOn(readyJukebox()).SetPosts("", []model.Post{cw}, "")
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Song a1") || strings.Contains(view, "CW:") || strings.Contains(view, "loud") {
		t.Errorf("want the track without its content warning:\n%s", view)
	}
	if slots := m.VisibleInlineImages(); len(slots) != 1 {
		t.Errorf("slots = %#v, want the cover", slots)
	}
}

// The API filters on audio; a post without an audio attachment is left out.
func TestJukebox_PostWithoutAudioNotListed(t *testing.T) {
	m := readyJukebox().SetPosts("", []model.Post{{ID: "x", Content: "no track here"}, trackPost("a1")}, "")
	view := ansi.Strip(m.View())
	if strings.Contains(view, "no track here") || !strings.Contains(view, "Song a1") {
		t.Errorf("want only the track:\n%s", view)
	}
}

// Where an image could overflow its box (Sixel without a known cell size),
// the cover column shows a text note and nothing is fetched.
func TestJukebox_UncertainImageSize_TextNote(t *testing.T) {
	m := readyJukebox()
	m, _ = m.Update(screens.SharedConfigMsg{InlineImagesEnabled: true, ImageSizeUncertain: true})
	m = m.SetPosts("", []model.Post{trackPost("a1")}, "")
	if slots := m.VisibleInlineImages(); len(slots) != 0 {
		t.Errorf("slots = %#v, want none", slots)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "▄▄█  ▄▄█") || !strings.Contains(view, "Song a1") {
		t.Errorf("want the text note beside the track:\n%s", view)
	}
}

func TestJukebox_UndocumentedPagerKeys_DoNotScroll(t *testing.T) {
	newJukebox := func() screens.JukeboxModel {
		posts := make([]model.Post, 30)
		for i := range posts {
			posts[i] = audioPost(strconv.Itoa(i))
		}
		return readyJukebox().SetPosts("", posts, "")
	}

	keys := map[string]tea.KeyMsg{
		"space":  {Type: tea.KeySpace},
		"ctrl+d": {Type: tea.KeyCtrlD},
	}
	for name, k := range keys {
		m := newJukebox()
		before := m.View()
		m, _ = m.Update(k)
		if m.View() != before {
			t.Errorf("%s scrolled the jukebox", name)
		}
	}

	m := newJukebox()
	before := m.View()
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.View() == before {
		t.Fatal("pgdown did not change the view; test setup cannot detect scrolling")
	}
}
