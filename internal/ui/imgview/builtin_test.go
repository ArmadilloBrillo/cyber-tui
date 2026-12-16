package imgview_test

import (
	"context"
	"testing"

	"github.com/ragnar/cyber-tui/internal/ui/imgview"
)

// Built-in images are drawn locally; a network call would fail here only if
// the URL were sent to the HTTP path, which rejects the builtin: scheme.
func TestFetch_BuiltinImages(t *testing.T) {
	for _, u := range []string{imgview.MusicNoteURL, imgview.MusicNoteGoneURL} {
		img, err := imgview.Fetch(context.Background(), u)
		if err != nil {
			t.Fatalf("Fetch(%q): %v", u, err)
		}
		if b := img.Bounds(); b.Dx()*9 != b.Dy()*16 {
			t.Errorf("Fetch(%q) bounds = %v, want 16:9", u, b)
		}
	}
	if _, err := imgview.Fetch(context.Background(), imgview.BuiltinURLPrefix+"nope"); err == nil {
		t.Error("an unknown built-in name should fail")
	}
}

// The struck note must differ from the plain one: the strike is the only
// signal that the cover is gone for good.
func TestFetch_BuiltinGoneHasRedStrike(t *testing.T) {
	img, err := imgview.Fetch(context.Background(), imgview.MusicNoteGoneURL)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(4, 2).RGBA()
	if r>>8 < 180 || g>>8 > 60 || b>>8 > 60 {
		t.Errorf("pixel near the top-left corner = (%d,%d,%d), want red", r>>8, g>>8, b>>8)
	}
	plain, _ := imgview.Fetch(context.Background(), imgview.MusicNoteURL)
	if r, g, b, _ := plain.At(4, 2).RGBA(); r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("plain note corner = (%d,%d,%d), want white", r>>8, g>>8, b>>8)
	}
}
