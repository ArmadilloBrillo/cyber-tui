package screens

import (
	"testing"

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
