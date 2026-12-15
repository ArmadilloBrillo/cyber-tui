package ui

import "github.com/ragnar/cyber-tui/internal/player"

// musicPlayer is the part of *player.Player the App drives; tests swap in a
// fake so no mpv is started.
type musicPlayer interface {
	Play(tracks []player.Track, start int) error
	TogglePause()
	Next()
	Prev()
	Volume(delta int)
	Stop()
	State() player.State
	Changes() <-chan struct{}
}
