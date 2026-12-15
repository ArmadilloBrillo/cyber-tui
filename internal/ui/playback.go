package ui

import (
	"errors"
	"fmt"
	"log"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/player"
	"github.com/ragnar/cyber-tui/internal/ui/screens"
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

// queuePageMsg is a Jukebox page the player fetched for its queue.
type queuePageMsg struct {
	gen    int
	posts  []model.Post
	cursor string
	err    error
}

// queueAhead is how close to the end of the queue the next page is fetched.
const queueAhead = 2

func (a *App) handlePlayerChanged() (*App, tea.Cmd) {
	a.playerState = a.player.State()
	cmd := tea.Batch(a.waitPlayerCmd(), a.fetchQueuePageCmd())
	if s := a.playerState; s.ErrSeq > a.playerErrSeq {
		a.playerErrSeq = s.ErrSeq
		var n tea.Cmd
		*a, n = a.notify(notifyWarn, s.Err)
		cmd = tea.Batch(cmd, n)
	}
	return a, cmd
}

// fetchQueuePageCmd fetches the queue's next page when the current track is
// within queueAhead of the end.
func (a *App) fetchQueuePageCmd() tea.Cmd {
	s := a.playerState
	if !s.Active || a.queueLoading || a.queueCursor == "" || s.Index < s.Count-queueAhead {
		return nil
	}
	a.queueLoading = true
	gen, genre, cursor := a.queueGen, a.queueGenre, a.queueCursor
	return func() tea.Msg {
		posts, next, err := a.client.GetJukebox(genre, cursor)
		return queuePageMsg{gen: gen, posts: posts, cursor: next, err: err}
	}
}

func (a *App) handleQueuePage(m queuePageMsg) (*App, tea.Cmd) {
	if m.gen != a.queueGen {
		return a, nil
	}
	a.queueLoading = false
	if m.err != nil {
		// ponytail: no retry; the queue stops growing until the next P.
		log.Printf("player: queue page: %v", m.err)
		a.queueCursor = ""
		return a, nil
	}
	a.queueCursor = m.cursor
	// Append signals a change even when the page was all filtered out, and
	// the handler then fetches the next one.
	a.player.Append(toTracks(screens.JukeboxTracks(m.posts, a.settings.FilterNSFW, a.settings.MutedTopics)))
	return a, nil
}

func toTracks(atts []model.Attachment) []player.Track {
	tracks := make([]player.Track, len(atts))
	for i, at := range atts {
		tracks[i] = player.Track{Origin: at.Origin, URL: at.Src, Title: at.Title, Artist: at.Artist}
	}
	return tracks
}

// playerOn reports whether in-app playback is available: a local session
// with the "play music in app" setting on.
func (a App) playerOn() bool { return a.player != nil && a.audioPlayback }

// playSelectedTrack plays the selected track. On the Jukebox it queues the
// rest of the list, and further pages of the same genre follow
// (fetchQueuePageCmd); on the Feed and Post Detail it plays that one track.
// Without mpv the track opens in the browser instead.
func (a *App) playSelectedTrack() (*App, tea.Cmd, bool) {
	switch a.active {
	case screenJukebox:
		atts, start := a.jukebox.Tracks()
		return a.playTracks(atts, start, a.jukebox.Genre(), a.jukebox.NextCursor())
	case screenFeed:
		if at, ok := a.feed.SelectedTrack(); ok {
			return a.playTracks([]model.Attachment{at}, 0, "", "")
		}
	case screenPostDetail:
		if at, ok := a.postDetail.Track(); ok {
			return a.playTracks([]model.Attachment{at}, 0, "", "")
		}
	}
	return a, nil, false
}

// playTracks plays atts from start. genre and cursor set where the queue
// fetches more ("" cursor: nothing follows).
func (a *App) playTracks(atts []model.Attachment, start int, genre, cursor string) (*App, tea.Cmd, bool) {
	if a.player == nil {
		if a.ephemeral {
			var cmd tea.Cmd
			*a, cmd = a.notify(notifyInfo, "Playback is disabled in SSH sessions")
			return a, cmd, true
		}
		return a, nil, true
	}
	if start < 0 {
		return a, nil, true
	}
	if !a.audioPlayback {
		return a, openExternalURL(atts[start].Src), true
	}
	tracks := toTracks(atts)
	var cmd tea.Cmd
	switch err := a.player.Play(tracks, start); {
	case err == nil:
		a.queueGen++
		a.queueGenre, a.queueCursor, a.queueLoading = genre, cursor, false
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

// renderNowPlaying draws the player at its natural width, at most width
// columns: controls, the queue's genre, title and artist, time, volume. When narrow, volume
// goes first, then the time, then the title is cut.
func renderNowPlaying(s player.State, genre string, width int) string {
	toggle := "⏸"
	if s.Paused {
		toggle = "▶"
	}
	left := "⏮  " + toggle + "  ⏭   "
	if genre != "" {
		left += "[" + genre + "]  "
	}
	if s.Loading {
		left += "loading… "
	}
	if s.Track.Title == "" {
		left += "untitled"
	} else {
		left += s.Track.Title
	}
	if s.Track.Artist != "" {
		left += " · " + s.Track.Artist
	}
	var right []string
	if !s.Loading && s.Duration > 0 {
		right = append(right, clock(s.Pos)+" / "+clock(s.Duration))
	}
	right = append(right, fmt.Sprintf("vol %d", s.Volume))
	// Reverse video, one colour, one space of padding on either side.
	hl := theme.Highlight.Reverse(true)
	width -= 2
	const gap = "   "
	for len(right) > 0 && lipgloss.Width(left+gap+strings.Join(right, gap)) > width {
		right = right[:len(right)-1]
	}
	if len(right) == 0 {
		return hl.Render(" " + ansi.Truncate(left, max(0, width), "…") + " ")
	}
	return hl.Render(" " + left + gap + strings.Join(right, gap) + " ")
}

// clock formats seconds as m:ss, or h:mm:ss from an hour.
func clock(sec float64) string {
	t := int(sec)
	if t >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}
