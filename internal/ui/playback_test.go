package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/player"
)

type fakePlayer struct {
	calls   []string
	tracks  []player.Track
	start   int
	playErr error
	state   player.State
	changes chan struct{}
}

func newFakePlayer() *fakePlayer { return &fakePlayer{changes: make(chan struct{}, 1)} }

func (f *fakePlayer) Play(tracks []player.Track, start int) error {
	f.calls = append(f.calls, "play")
	f.tracks, f.start = tracks, start
	return f.playErr
}
func (f *fakePlayer) TogglePause() { f.calls = append(f.calls, "pause") }
func (f *fakePlayer) Next()        { f.calls = append(f.calls, "next") }
func (f *fakePlayer) Prev()        { f.calls = append(f.calls, "prev") }
func (f *fakePlayer) Volume(d int) {
	f.calls = append(f.calls, map[int]string{5: "vol+", -5: "vol-"}[d])
}
func (f *fakePlayer) Stop()                    { f.calls = append(f.calls, "stop") }
func (f *fakePlayer) State() player.State      { return f.state }
func (f *fakePlayer) Changes() <-chan struct{} { return f.changes }

func appWithPlayer() (App, *fakePlayer) {
	f := newFakePlayer()
	return loggedInApp().WithPlayer(f), f
}

func jukeboxApp() (App, *fakePlayer) {
	a, f := appWithPlayer()
	a.active = screenJukebox
	a.jukebox, _ = a.jukebox.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.jukebox = a.jukebox.SetPosts("", []model.Post{
		{ID: "1", Attachments: []model.Attachment{{Type: "audio", Origin: "youtube", Src: "https://youtu.be/aaaaaaaaaaa", Title: "One", Artist: "A"}}},
		{ID: "2", Attachments: []model.Attachment{{Type: "audio", Origin: "latex", Src: "https://latex.gg/share/x.mp3", Title: "Two"}}},
	}, "")
	return a, f
}

func press(a *App, key tea.KeyMsg) (*App, tea.Cmd) {
	a2, cmd, _ := a.handleKeys(key)
	return a2, cmd
}

func TestPlayerKeys_WorkOnEveryTab(t *testing.T) {
	keys := map[string]string{"s": "pause", "S": "stop", ">": "next", "<": "prev", "]": "vol+", "[": "vol-"}
	for _, s := range []screen{screenFeed, screenGuilds, screenJukebox, screenSettings} {
		for key, want := range keys {
			a, f := appWithPlayer()
			a.active = s
			press(&a, keyMsg(key))
			if len(f.calls) != 1 || f.calls[0] != want {
				t.Errorf("screen %v key %q: calls %v, want [%s]", s, key, f.calls, want)
			}
		}
	}
}

func TestPlayerKeys_IgnoredOnLogin(t *testing.T) {
	a, f := appWithPlayer()
	a.active = screenLogin
	for _, k := range []string{"s", "S", ">", "<", "]", "["} {
		press(&a, keyMsg(k))
	}
	if len(f.calls) != 0 {
		t.Errorf("player called on login: %v", f.calls)
	}
}

func TestPlayerKeys_WhileTypingOnlyCtrlY(t *testing.T) {
	a, f := appWithPlayer()
	a.active = screenSearch
	a.search = a.search.FocusQuery()
	if !a.activeScreenHasFocusedInput() {
		t.Fatal("search query not focused")
	}
	press(&a, keyMsg("s"))
	if len(f.calls) != 0 {
		t.Errorf("bare s reached the player while typing: %v", f.calls)
	}
	press(&a, tea.KeyMsg{Type: tea.KeyCtrlY})
	if len(f.calls) != 1 || f.calls[0] != "pause" {
		t.Errorf("ctrl+y while typing: calls %v, want [pause]", f.calls)
	}
}

func TestPlayerKeys_NoPlayerFallsThrough(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	if _, _, handled := a.handleKeys(keyMsg("s")); handled {
		t.Error("s consumed globally without a player")
	}
}

func TestPlayKey_PlaysJukeboxSnapshot(t *testing.T) {
	a, f := jukeboxApp()
	a.jukebox, _ = a.jukebox.Update(tea.KeyMsg{Type: tea.KeyDown})
	a2, cmd := press(&a, keyMsg("P"))
	if len(f.tracks) != 2 || f.start != 1 {
		t.Fatalf("Play(%d tracks, %d), want 2 tracks from 1", len(f.tracks), f.start)
	}
	if got := f.tracks[1]; got.Origin != "latex" || got.URL != "https://latex.gg/share/x.mp3" || got.Title != "Two" {
		t.Errorf("track = %+v", got)
	}
	if cmd == nil || !a2.playerWaiting {
		t.Error("first play did not start waiting for player changes")
	}
	_, cmd = press(a2, keyMsg("P"))
	if cmd != nil {
		t.Error("second play started another wait")
	}
}

func TestPlayKey_OnlyOnJukebox(t *testing.T) {
	a, f := appWithPlayer()
	a.active = screenGuilds
	press(&a, keyMsg("P"))
	if len(f.calls) != 0 {
		t.Errorf("P on Guilds reached the player: %v", f.calls)
	}
}

func TestPlayKey_Errors(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{player.ErrNotFound, "mpv not found"},
		{player.ErrUnsupported, "not supported"},
		{player.ErrNotAllowed, "can't be played"},
	}
	for _, c := range cases {
		a, f := jukeboxApp()
		f.playErr = c.err
		a2, _ := press(&a, keyMsg("P"))
		if !strings.Contains(a2.notifyText, c.want) {
			t.Errorf("%v: notify %q, want %q", c.err, a2.notifyText, c.want)
		}
		if a2.playerWaiting {
			t.Errorf("%v: waiting after a failed play", c.err)
		}
	}
}

func TestPlayKey_SSH(t *testing.T) {
	a := NewApp(api.NewMockClient()).WithEphemeralSession()
	a.active = screenJukebox
	a2, _ := press(&a, keyMsg("P"))
	if !strings.Contains(a2.notifyText, "disabled in SSH") {
		t.Errorf("notify %q", a2.notifyText)
	}
}

func TestPlayerChanged_ErrorToastOnce(t *testing.T) {
	a, f := appWithPlayer()
	f.state = player.State{Active: true, Err: "ERROR: [youtube] x: This video is unavailable", ErrSeq: 1}
	a2, _ := a.handlePlayerChanged()
	if a2.notifyText != "track failed: [youtube] x: This video is unavailable" {
		t.Errorf("notify %q", a2.notifyText)
	}
	a2.notifyText = ""
	a3, _ := a2.handlePlayerChanged()
	if a3.notifyText != "" {
		t.Errorf("same error shown twice: %q", a3.notifyText)
	}
	if !a3.playerState.Active {
		t.Error("state not copied")
	}
}

func TestUnauthorized_StopsPlayback(t *testing.T) {
	// handleUnauthorized clears the saved refresh token through saveConfig.
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	a, f := appWithPlayer()
	a.handleUnauthorized(errMsg{err: api.ErrUnauthorized})
	if len(f.calls) != 1 || f.calls[0] != "stop" {
		t.Errorf("calls %v, want [stop]", f.calls)
	}
}

func TestSeparatorRow_BarOnlyWhilePlaying(t *testing.T) {
	a, _ := appWithPlayer()
	a.width = 80
	a.active = screenJukebox
	a.playerState = player.State{Active: true, Track: player.Track{Title: "One"}, Volume: 100}
	got := ansi.Strip((TabsLayout{}).renderSeparatorRow(&a))
	bar := ansi.Strip(renderNowPlaying(a.playerState, 80))
	if want := strings.Repeat(" ", (80-lipgloss.Width(bar))/2) + bar; got != want {
		t.Errorf("row = %q, want the bar centred %q", got, want)
	}
	a.playerState = player.State{}
	if got := (TabsLayout{}).renderSeparatorRow(&a); got != "" {
		t.Errorf("row = %q, want empty when nothing plays", got)
	}
}

func TestSeparatorRow_FeedLabelAndBar(t *testing.T) {
	a, _ := appWithPlayer()
	a.active = screenFeed
	a.feed = a.feed.SetPendingNew([]model.Post{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}})
	label := ansi.Strip((TabsLayout{}).renderFeedPendingBar(&a))
	if label == "" {
		t.Fatal("no pending label staged")
	}
	a.playerState = player.State{Active: true, Track: player.Track{Title: "A long enough title to need room", Artist: "Ramones"}, Volume: 100}

	a.width = 120
	got := ansi.Strip((TabsLayout{}).renderSeparatorRow(&a))
	if !strings.HasPrefix(got, label+"  ") || !strings.Contains(got, "⏮  ⏸  ⏭   A long") || lipgloss.Width(got) > a.width {
		t.Errorf("wide row = %q", got)
	}

	a.width = lipgloss.Width(label) + 2 + 23
	if got := ansi.Strip((TabsLayout{}).renderSeparatorRow(&a)); got != label {
		t.Errorf("narrow row = %q, want the label only", got)
	}
}

func TestRenderNowPlaying_Widths(t *testing.T) {
	s := player.State{Active: true, Pos: 72, Duration: 185, Volume: 60,
		Track: player.Track{Title: "Merry Christmas (I Don't Wanna Fight Tonight)", Artist: "Ramones"}}
	cases := []struct {
		width      int
		has, hasnt []string
	}{
		{88, []string{"⏮  ⏸  ⏭   Merry Christmas", "· Ramones", "1:12 / 3:05", "vol 60"}, nil},
		{87, []string{"1:12 / 3:05"}, []string{"vol 60"}},
		{78, []string{"· Ramones"}, []string{"1:12", "vol"}},
		{40, []string{"⏮  ⏸  ⏭   Merry", "…"}, []string{"Ramones", "1:12", "vol"}},
	}
	for _, c := range cases {
		got := ansi.Strip(renderNowPlaying(s, c.width))
		if w := lipgloss.Width(got); w > c.width || strings.Contains(got, "\n") {
			t.Errorf("width %d: rendered %d cols or wrapped: %q", c.width, w, got)
		}
		for _, h := range c.has {
			if !strings.Contains(got, h) {
				t.Errorf("width %d: %q lacks %q", c.width, got, h)
			}
		}
		for _, h := range c.hasnt {
			if strings.Contains(got, h) {
				t.Errorf("width %d: %q has %q", c.width, got, h)
			}
		}
	}
}

func TestRenderNowPlaying_States(t *testing.T) {
	base := player.Track{Title: "T"}
	if got := ansi.Strip(renderNowPlaying(player.State{Active: true, Loading: true, Duration: 10, Track: base}, 80)); !strings.HasPrefix(got, "⏮  ⏸  ⏭   loading… T") || strings.Contains(got, "0:10") {
		t.Errorf("loading: %q", got)
	}
	if got := ansi.Strip(renderNowPlaying(player.State{Active: true, Paused: true, Track: base}, 80)); !strings.HasPrefix(got, "⏮  ▶  ⏭   T") {
		t.Errorf("paused: %q", got)
	}
	if got := ansi.Strip(renderNowPlaying(player.State{Active: true}, 80)); !strings.HasPrefix(got, "⏮  ⏸  ⏭   untitled") {
		t.Errorf("untitled: %q", got)
	}
}

func TestClock(t *testing.T) {
	cases := map[float64]string{0: "0:00", 59.9: "0:59", 185: "3:05", 3725: "1:02:05"}
	for in, want := range cases {
		if got := clock(in); got != want {
			t.Errorf("clock(%v) = %q, want %q", in, got, want)
		}
	}
}
