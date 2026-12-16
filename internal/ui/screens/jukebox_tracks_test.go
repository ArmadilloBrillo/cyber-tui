package screens_test

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/screens"
)

func TestJukeboxTracks_FlattensAndStartsAtSelection(t *testing.T) {
	m := readyJukebox()
	noAudio := model.Post{ID: "n", Attachments: []model.Attachment{{Type: "image", Src: "https://x/y.png"}}}
	two := trackPost("b")
	two.Attachments = append(two.Attachments, model.Attachment{Type: "audio", Origin: "latex", Src: "https://latex.gg/share/x.mp3", Title: "B2"})
	m = m.SetPosts("", []model.Post{trackPost("a"), noAudio, two, trackPost("c")}, "")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})

	tracks, start := m.Tracks()
	if len(tracks) != 4 {
		t.Fatalf("got %d tracks, want 4 (post without audio dropped, both of b's kept)", len(tracks))
	}
	if start != 1 || tracks[start].Title != "Song b" {
		t.Errorf("start = %d (%q), want 1 (Song b)", start, tracks[start].Title)
	}
	if tracks[2].Title != "B2" || tracks[3].Title != "Song c" {
		t.Errorf("order = %q, %q; want B2, Song c", tracks[2].Title, tracks[3].Title)
	}
}

func TestJukeboxTracks_Empty(t *testing.T) {
	if tracks, start := readyJukebox().Tracks(); len(tracks) != 0 || start != -1 {
		t.Errorf("got %d tracks, start %d; want 0, -1", len(tracks), start)
	}
}

func TestJukeboxTracksFunc_AppliesListFilters(t *testing.T) {
	nsfw := trackPost("nsfw")
	nsfw.IsNSFW = true
	muted := trackPost("muted")
	muted.Topics = []string{"spoilers"}
	noAudio := model.Post{ID: "n"}
	posts := []model.Post{trackPost("a"), nsfw, muted, noAudio, trackPost("b")}

	got := screens.JukeboxTracks(posts, true, []string{"spoilers"})
	if len(got) != 2 || got[0].Title != "Song a" || got[1].Title != "Song b" {
		t.Errorf("filtered = %v, want Song a, Song b", got)
	}
	if got := screens.JukeboxTracks(posts, false, nil); len(got) != 4 {
		t.Errorf("unfiltered = %d tracks, want 4", len(got))
	}
}

func TestFeedSelectedTrack(t *testing.T) {
	two := trackPost("a")
	two.Attachments = append([]model.Attachment{{Type: "image", Src: "https://x/y.png"}}, two.Attachments...)
	m := screens.NewFeedModel().SetPosts([]model.Post{two, {ID: "n"}}, "")
	if at, ok := m.SelectedTrack(); !ok || at.Title != "Song a" {
		t.Errorf("SelectedTrack = %q, %v; want Song a", at.Title, ok)
	}
	if _, ok := screens.NewFeedModel().SelectedTrack(); ok {
		t.Error("empty feed has a track")
	}
}

func TestPostDetailTrack(t *testing.T) {
	m := screens.NewPostDetailModel().SetPost(trackPost("a"))
	if at, ok := m.Track(); !ok || at.Title != "Song a" {
		t.Errorf("Track = %q, %v; want Song a", at.Title, ok)
	}
	if _, ok := screens.NewPostDetailModel().SetPost(model.Post{ID: "x"}).Track(); ok {
		t.Error("post without audio has a track")
	}
}
