package screens

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/ragnar/cyber-tui/internal/model"
)

func trackAudio(title string) model.Attachment {
	return model.Attachment{Type: "audio", Src: "https://youtu.be/dQw4w9WgXcQ", Title: title, Artist: "Ramones", Genre: "punk"}
}

func renderTrackPost(t *testing.T, p model.Post, width int, imagesOn, uncertain bool) ([]string, []postImageSlot) {
	t.Helper()
	card, slots := RenderPost(p, false, false, false, width, time.UTC, "datetime", postMaxBodyLines, imagesOn, uncertain, false)
	return strings.Split(ansi.Strip(card), "\n"), slots
}

func coverSlot(slots []postImageSlot) (postImageSlot, bool) {
	for _, s := range slots {
		if s.Cover {
			return s, true
		}
	}
	return postImageSlot{}, false
}

// The cover slot must sit on the block's first row (the title's row),
// whatever comes above it in the card.
func TestRenderPost_TrackBlockCoverRow(t *testing.T) {
	cases := []struct {
		name, content string
	}{
		{"text", "Listening to this all week."},
		{"body image above", "look\n\n![a](https://example.com/a.png)\n\nand listen"},
		{"truncated body", strings.Repeat("line\n\n", 10)},
		{"audio only", ""},
	}
	for _, tc := range cases {
		p := model.Post{ID: "p1", AuthorUsername: "hal", Content: tc.content, Topics: []string{"music"},
			Attachments: []model.Attachment{trackAudio("Song One")}}
		lines, slots := renderTrackPost(t, p, 80, true, false)
		cover, ok := coverSlot(slots)
		if !ok {
			t.Fatalf("%s: no cover slot in %+v", tc.name, slots)
		}
		if cover.Line >= len(lines) || !strings.Contains(lines[cover.Line], "Song One") {
			t.Errorf("%s: cover slot on row %d, want the title's row:\n%s", tc.name, cover.Line, strings.Join(lines, "\n"))
		}
		if strings.Contains(strings.Join(lines, "\n"), "[AUDIO]") {
			t.Errorf("%s: the track is still listed as an [AUDIO] line", tc.name)
		}
		if cover.Line+jukeboxCoverRows >= len(lines) {
			t.Errorf("%s: the cover band runs past the card", tc.name)
		}
		if strings.Trim(lines[cover.Line-1], "│ ") != "" || strings.Trim(lines[cover.Line-2], "│ ") == "" {
			t.Errorf("%s: want exactly one blank row above the block:\n%s", tc.name, strings.Join(lines, "\n"))
		}
	}
}

func TestRenderPost_TrackBlockWithoutCover(t *testing.T) {
	p := model.Post{ID: "p1", AuthorUsername: "hal", Content: "hi", Attachments: []model.Attachment{trackAudio("Song One")}}
	cases := []struct {
		name                string
		width               int
		imagesOn, uncertain bool
		wantNote            bool
	}{
		{"images off", 80, false, false, false},
		{"narrow terminal", 50, true, false, false},
		{"sixel size unknown", 80, true, true, true},
	}
	for _, tc := range cases {
		lines, slots := renderTrackPost(t, p, tc.width, tc.imagesOn, tc.uncertain)
		view := strings.Join(lines, "\n")
		if len(slots) != 0 {
			t.Errorf("%s: slots = %+v, want none", tc.name, slots)
		}
		if !strings.Contains(view, "Song One") || !strings.Contains(view, "Ramones") || !strings.Contains(view, "[punk]") || strings.Contains(view, "Ramones [punk]") || strings.Contains(view, "[AUDIO]") {
			t.Errorf("%s: want the track block (genre under the artist), not an [AUDIO] line:\n%s", tc.name, view)
		}
		if got := strings.Contains(view, "▄▄█  ▄▄█"); got != tc.wantNote {
			t.Errorf("%s: text-art note shown = %v, want %v", tc.name, got, tc.wantNote)
		}
	}
}

func TestRenderPost_TrackBlockHiddenByContentWarning(t *testing.T) {
	p := model.Post{ID: "p1", AuthorUsername: "hal", Content: "hi", ContentWarning: "loud", Attachments: []model.Attachment{trackAudio("Song One")}}
	lines, slots := renderTrackPost(t, p, 80, true, false)
	if len(slots) != 0 || strings.Contains(strings.Join(lines, "\n"), "Song One") {
		t.Errorf("a content-warned post must hide its track and fetch no cover: slots %+v", slots)
	}
}

// Only the first audio attachment becomes a block, as on the website.
func TestRenderPost_SecondAudioStaysALine(t *testing.T) {
	p := model.Post{ID: "p1", AuthorUsername: "hal", Content: "hi",
		Attachments: []model.Attachment{trackAudio("Song One"), {Type: "audio", Src: "https://youtu.be/xxxxxxxxxxx", Artist: "Other", Title: "Song Two"}}}
	lines, slots := renderTrackPost(t, p, 80, true, false)
	view := strings.Join(lines, "\n")
	if len(slots) != 1 || !strings.Contains(view, "[AUDIO]  Other – Song Two") {
		t.Errorf("want one cover and an [AUDIO] line for the second track (slots %+v):\n%s", slots, view)
	}
}

func TestFeed_TrackCoverSlot(t *testing.T) {
	m := NewFeedModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	m, _ = m.Update(SharedConfigMsg{InlineImagesEnabled: true})
	m = m.SetPosts([]model.Post{{ID: "p1", AuthorUsername: "hal", Content: "hi", Attachments: []model.Attachment{trackAudio("Song One")}}}, "")
	slots := m.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("slots = %+v, want one cover", slots)
	}
	s := slots[0]
	if s.Key != "post:p1:cover" || !s.Cover || s.MaxCols != jukeboxCoverCols || s.MaxRows != jukeboxCoverRows || s.ColIndent != 2 {
		t.Errorf("slot = %+v, want the feed cover geometry", s)
	}
}
