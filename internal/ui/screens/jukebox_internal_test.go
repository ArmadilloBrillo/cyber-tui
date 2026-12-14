package screens

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/imgview"
)

func TestJukeboxCover(t *testing.T) {
	const thumb = "https://img.youtube.com/vi/dQw4w9WgXcQ/mqdefault.jpg"
	cases := []struct {
		name string
		a    model.Attachment
		want string
	}{
		{"cover set", model.Attachment{Src: "https://latex.gg/share/x.mp3", Cover: "https://bunker.cyberspace.online/c.webp"}, "https://bunker.cyberspace.online/c.webp"},
		{"cover beats youtube", model.Attachment{Src: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Cover: "https://x/c.jpg"}, "https://x/c.jpg"},
		{"www.youtube.com", model.Attachment{Src: "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}, thumb},
		{"youtube.com", model.Attachment{Src: "https://youtube.com/watch?v=dQw4w9WgXcQ"}, thumb},
		{"youtu.be with si", model.Attachment{Src: "https://youtu.be/dQw4w9WgXcQ?si=abc"}, thumb},
		{"music.youtube.com", model.Attachment{Src: "https://music.youtube.com/watch?v=dQw4w9WgXcQ&si=abc&drli=1"}, thumb},
		{"latex without cover", model.Attachment{Src: "https://latex.gg/share/x.mp3"}, imgview.MusicNoteURL},
		{"unknown host", model.Attachment{Src: "https://example.com/watch?v=dQw4w9WgXcQ"}, imgview.MusicNoteURL},
		{"bad id", model.Attachment{Src: "https://youtu.be/../../x"}, imgview.MusicNoteURL},
		{"empty", model.Attachment{}, imgview.MusicNoteURL},
	}
	for _, tc := range cases {
		if got := jukeboxCover(tc.a); got != tc.want {
			t.Errorf("%s: jukeboxCover = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// ensureSelectedVisible measures cards unselected, and VisibleInlineImages
// assumes every card with a cover column is jukeboxCoverRows tall inside.
func TestRenderJukeboxCard_FixedHeight(t *testing.T) {
	short := model.Post{ID: "a", AuthorUsername: "hal", Attachments: []model.Attachment{{Type: "audio", Title: "Hi"}}}
	long := model.Post{ID: "b", AuthorUsername: "hal", ContentWarning: "loud", IsNSFW: true,
		Attachments: []model.Attachment{{Type: "audio", Title: strings.Repeat("long title ", 30), Artist: "Ramones", Genre: "punk"}}}
	want := jukeboxCoverRows + 2 // plus the top and bottom border
	for _, mode := range []coverMode{coverImage, coverText} {
		for _, p := range []model.Post{short, long} {
			for _, selected := range []bool{false, true} {
				card, _ := renderJukeboxCard(p, selected, 80, mode, true)
				if h := lipgloss.Height(card); h != want {
					t.Errorf("mode %d post %s selected=%v: height %d, want %d", mode, p.ID, selected, h, want)
				}
			}
		}
	}
	plain, _ := renderJukeboxCard(short, false, 80, coverNone, false)
	sel, _ := renderJukeboxCard(short, true, 80, coverNone, false)
	if lipgloss.Height(plain) != lipgloss.Height(sel) {
		t.Error("text-only card height depends on selection")
	}
}

// A long artist is cut so the genre stays visible.
func TestJukeboxArtistLine(t *testing.T) {
	cases := []struct{ artist, genre, want string }{
		{"Ramones", "punk", "Ramones [punk]"},
		{"Ramones", "", "Ramones"},
		{"", "punk", "[punk]"},
		{strings.Repeat("x", 40), "punk", strings.Repeat("x", 12) + "… [punk]"},
	}
	for _, tc := range cases {
		if got := ansi.Strip(jukeboxArtistLine(tc.artist, tc.genre, 20)); got != tc.want {
			t.Errorf("jukeboxArtistLine(%q, %q) = %q, want %q", tc.artist, tc.genre, got, tc.want)
		}
	}
}
