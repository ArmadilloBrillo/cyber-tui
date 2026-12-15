package ui

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ragnar/cyber-tui/internal/player"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
)

// playerChangedMsg reports that the player's state changed; the handler
// reads the new snapshot.
type playerChangedMsg struct{}

// waitPlayerCmd blocks until the player signals a change. One is outstanding
// at a time: the first Play starts it and every playerChangedMsg re-arms it.
func (a App) waitPlayerCmd() tea.Cmd {
	ch := a.player.Changes()
	return func() tea.Msg {
		<-ch
		return playerChangedMsg{}
	}
}

func (a *App) handlePlayerChanged() (*App, tea.Cmd) {
	a.playerState = a.player.State()
	cmd := a.waitPlayerCmd()
	if s := a.playerState; s.ErrSeq > a.playerErrSeq {
		a.playerErrSeq = s.ErrSeq
		var n tea.Cmd
		*a, n = a.notify(notifyWarn, "track failed: "+strings.TrimPrefix(s.Err, "ERROR: "))
		cmd = tea.Batch(cmd, n)
	}
	return a, cmd
}

// playSelectedTrack plays the Jukebox selection and queues the rest of the
// list. Without mpv the track opens in the browser instead.
func (a *App) playSelectedTrack() (*App, tea.Cmd, bool) {
	if a.player == nil {
		if a.ephemeral {
			var cmd tea.Cmd
			*a, cmd = a.notify(notifyInfo, "Playback is disabled in SSH sessions")
			return a, cmd, true
		}
		return a, nil, true
	}
	atts, start := a.jukebox.Tracks()
	if start < 0 {
		return a, nil, true
	}
	tracks := make([]player.Track, len(atts))
	for i, at := range atts {
		tracks[i] = player.Track{Origin: at.Origin, URL: at.Src, Title: at.Title, Artist: at.Artist}
	}
	var cmd tea.Cmd
	switch err := a.player.Play(tracks, start); {
	case err == nil:
		if !a.playerWaiting {
			a.playerWaiting = true
			cmd = a.waitPlayerCmd()
		}
	case errors.Is(err, player.ErrNotFound):
		*a, cmd = a.notify(notifyWarn, "mpv not found, opening in browser")
		cmd = tea.Batch(cmd, openExternalURL(tracks[start].URL))
	case errors.Is(err, player.ErrUnsupported):
		*a, cmd = a.notify(notifyWarn, "playback is not supported on this OS yet, opening in browser")
		cmd = tea.Batch(cmd, openExternalURL(tracks[start].URL))
	case errors.Is(err, player.ErrNotAllowed):
		*a, cmd = a.notify(notifyWarn, "this track can't be played here")
	default:
		*a, cmd = a.notify(notifyError, "mpv: "+err.Error())
	}
	return a, cmd, true
}

// renderNowPlaying draws the player line for the separator row. When narrow,
// volume goes first, then the time, then the title is cut.
func renderNowPlaying(s player.State, width int) string {
	left := s.Track.Title
	if left == "" {
		left = "untitled"
	}
	if s.Track.Artist != "" {
		left += " · " + s.Track.Artist
	}
	switch {
	case s.Loading:
		left = "♫ loading… " + left
	case s.Paused:
		left = "♫ paused " + left
	default:
		left = "♫ " + left
	}
	var right []string
	if !s.Loading && s.Duration > 0 {
		right = append(right, clock(s.Pos)+" / "+clock(s.Duration))
	}
	right = append(right, fmt.Sprintf("vol %d", s.Volume))
	const gap = 3
	for len(right) > 0 && lipgloss.Width(left)+gap+lipgloss.Width(strings.Join(right, "   ")) > width {
		right = right[:len(right)-1]
	}
	if len(right) == 0 {
		return theme.Highlight.Render(ansi.Truncate(left, max(0, width), "…"))
	}
	r := strings.Join(right, "   ")
	pad := width - lipgloss.Width(left) - lipgloss.Width(r)
	return theme.Highlight.Render(left) + strings.Repeat(" ", pad) + theme.Subtle.Render(r)
}

// clock formats seconds as m:ss, or h:mm:ss from an hour.
func clock(sec float64) string {
	t := int(sec)
	if t >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}
