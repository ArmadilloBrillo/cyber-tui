package imgview

import (
	"fmt"
	"image"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// BuiltinURLPrefix marks an InlineImageSlot.URL as an image drawn locally
// (e.g. "builtin:music-note") rather than fetched; Fetch dispatches on it.
const BuiltinURLPrefix = "builtin:"

// Built-in placeholder covers for Jukebox tracks: a plain note when no cover
// is known (or it could not be fetched), a struck note when the cover's
// server answered 404.
const (
	MusicNoteURL     = BuiltinURLPrefix + "music-note"
	MusicNoteGoneURL = BuiltinURLPrefix + "music-note-gone"
)

// builtinW x builtinH is 16:9, the shape of a YouTube mqdefault thumbnail,
// so placeholder and real covers fit the same box.
const (
	builtinW = 320
	builtinH = 180
)

const musicNoteSVG = `<rect x="0" y="0" width="320" height="180" fill="#ffffff"/>
<ellipse cx="142" cy="140" rx="29" ry="21" fill="#000000" transform="rotate(-20 142 140)"/>
<rect x="160" y="13" width="10" height="127" fill="#000000"/>
<path d="M170 13 C181 49 222 60 209 112 C215 78 196 62 170 60 Z" fill="#000000"/>`

const strikeSVG = `<line x1="0" y1="0" x2="320" y2="180" stroke="#d00000" stroke-width="12"/>`

var builtinSVG = map[string]string{
	"music-note":      musicNoteSVG,
	"music-note-gone": musicNoteSVG + strikeSVG,
}

func builtinImage(name string) (image.Image, error) {
	body, ok := builtinSVG[name]
	if !ok {
		return nil, fmt.Errorf("imgview: unknown built-in image %q", name)
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d">%s</svg>`, builtinW, builtinH, body)
	icon, err := oksvg.ReadIconStream(strings.NewReader(svg))
	if err != nil {
		return nil, fmt.Errorf("imgview: parse built-in image %q: %w", name, err)
	}
	icon.SetTarget(0, 0, builtinW, builtinH)
	img := image.NewRGBA(image.Rect(0, 0, builtinW, builtinH))
	scanner := rasterx.NewScannerGV(builtinW, builtinH, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(builtinW, builtinH, scanner), 1.0)
	return img, nil
}
