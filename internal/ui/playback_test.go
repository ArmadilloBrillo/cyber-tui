package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/config"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/player"
	"github.com/ragnar/cyber-tui/internal/ui/screens"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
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
func (f *fakePlayer) Append(tracks []player.Track) {
	f.calls = append(f.calls, "append")
	f.tracks = append(f.tracks, tracks...)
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

func TestPlayKey_NotOnGuilds(t *testing.T) {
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
	f.state = player.State{Active: true, Err: "track failed: [youtube] x: This video is unavailable", ErrSeq: 1}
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
	bar := ansi.Strip(renderNowPlaying(a.playerState, "", 80))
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
		{90, []string{" ⏮  ⏸  ⏭   Merry Christmas", "· Ramones", "1:12 / 3:05", "vol 60 "}, nil},
		{89, []string{"1:12 / 3:05"}, []string{"vol 60"}},
		{80, []string{"· Ramones"}, []string{"1:12", "vol"}},
		{40, []string{"⏮  ⏸  ⏭   Merry", "…"}, []string{"Ramones", "1:12", "vol"}},
	}
	for _, c := range cases {
		got := ansi.Strip(renderNowPlaying(s, "", c.width))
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
	if got := ansi.Strip(renderNowPlaying(player.State{Active: true, Loading: true, Duration: 10, Track: base}, "", 80)); !strings.HasPrefix(got, " ⏮  ⏸  ⏭   loading… T") || strings.Contains(got, "0:10") {
		t.Errorf("loading: %q", got)
	}
	if got := ansi.Strip(renderNowPlaying(player.State{Active: true, Paused: true, Track: base}, "", 80)); !strings.HasPrefix(got, " ⏮  ▶  ⏭   T") {
		t.Errorf("paused: %q", got)
	}
	if got := ansi.Strip(renderNowPlaying(player.State{Active: true}, "", 80)); !strings.HasPrefix(got, " ⏮  ⏸  ⏭   untitled") {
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

func genreJukeboxApp(genre, cursor string) (App, *fakePlayer) {
	a, f := appWithPlayer()
	a.active = screenJukebox
	a.jukebox, _ = a.jukebox.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.jukebox = a.jukebox.SetFetching(genre)
	a.jukebox = a.jukebox.SetPosts(genre, []model.Post{
		{ID: "1", Attachments: []model.Attachment{{Type: "audio", Origin: "youtube", Src: "https://youtu.be/aaaaaaaaaaa", Title: "One"}}},
	}, cursor)
	return a, f
}

func TestPlayKey_TakesGenreAndCursorFromJukebox(t *testing.T) {
	a, _ := genreJukeboxApp("rnb", "c2")
	a2, _ := press(&a, keyMsg("P"))
	if a2.queueGenre != "rnb" || a2.queueCursor != "c2" || a2.queueGen != 1 {
		t.Errorf("queue = genre %q cursor %q gen %d; want rnb, c2, 1", a2.queueGenre, a2.queueCursor, a2.queueGen)
	}
	a2.queueLoading = true
	a3, _ := press(a2, keyMsg("P"))
	if a3.queueGen != 2 || a3.queueLoading {
		t.Errorf("second P: gen %d loading %v; want 2, false", a3.queueGen, a3.queueLoading)
	}
}

func TestPlayKey_LastPageHasNoCursor(t *testing.T) {
	a, _ := genreJukeboxApp("", "")
	a2, _ := press(&a, keyMsg("P"))
	if a2.queueCursor != "" {
		t.Errorf("cursor %q, want none", a2.queueCursor)
	}
}

func TestQueueFetch_OnlyNearTheEnd(t *testing.T) {
	cases := []struct {
		index, count int
		cursor       string
		loading      bool
		want         bool
	}{
		{0, 5, "c", false, false},
		{3, 5, "c", false, true},
		{4, 5, "c", false, true},
		{4, 5, "", false, false},
		{4, 5, "c", true, false},
	}
	for _, c := range cases {
		a, _ := appWithPlayer()
		a.playerState = player.State{Active: true, Index: c.index, Count: c.count}
		a.queueCursor, a.queueLoading = c.cursor, c.loading
		if got := a.fetchQueuePageCmd() != nil; got != c.want {
			t.Errorf("index %d/%d cursor %q loading %v: fetch %v, want %v", c.index, c.count, c.cursor, c.loading, got, c.want)
		}
	}
}

// jukeboxRecorder records GetJukebox calls.
type jukeboxRecorder struct {
	*api.MockClient
	genre, cursor string
}

func (r *jukeboxRecorder) GetJukebox(genre, cursor string) ([]model.Post, string, error) {
	r.genre, r.cursor = genre, cursor
	return nil, "next", nil
}

func TestQueueFetch_UsesQueueGenreAndGen(t *testing.T) {
	rec := &jukeboxRecorder{MockClient: api.NewMockClient()}
	f := newFakePlayer()
	a := NewApp(rec).WithPlayer(f)
	a.playerState = player.State{Active: true, Index: 0, Count: 1}
	a.queueGenre, a.queueCursor, a.queueGen = "punk", "c", 7
	msg, ok := a.fetchQueuePageCmd()().(queuePageMsg)
	if !ok || msg.gen != 7 || msg.cursor != "next" {
		t.Fatalf("msg = %#v", msg)
	}
	if rec.genre != "punk" || rec.cursor != "c" {
		t.Errorf("GetJukebox(%q, %q), want punk, c", rec.genre, rec.cursor)
	}
	if !a.queueLoading {
		t.Error("not marked loading")
	}
}

func TestQueuePage_AppendsFilteredTracks(t *testing.T) {
	a, f := appWithPlayer()
	a.queueGen, a.queueLoading = 3, true
	a.settings.FilterNSFW = true
	audio := func(id string, nsfw bool) model.Post {
		return model.Post{ID: id, IsNSFW: nsfw, Attachments: []model.Attachment{{Type: "audio", Origin: "latex", Src: "https://latex.gg/share/" + id + ".mp3", Title: id}}}
	}
	a2, _ := a.handleQueuePage(queuePageMsg{gen: 3, posts: []model.Post{audio("a", false), audio("n", true)}, cursor: "c3"})
	if len(f.tracks) != 1 || f.tracks[0].Title != "a" {
		t.Errorf("appended %v, want only a", f.tracks)
	}
	if a2.queueCursor != "c3" || a2.queueLoading {
		t.Errorf("cursor %q loading %v; want c3, false", a2.queueCursor, a2.queueLoading)
	}
}

func TestQueuePage_EmptyPageStillAppends(t *testing.T) {
	a, f := appWithPlayer()
	a.handleQueuePage(queuePageMsg{posts: nil, cursor: "c4"})
	if len(f.calls) != 1 || f.calls[0] != "append" {
		t.Errorf("calls %v, want one append so the player signals and the next page is fetched", f.calls)
	}
}

func TestQueuePage_StaleDropped(t *testing.T) {
	a, f := appWithPlayer()
	a.queueGen, a.queueCursor, a.queueLoading = 2, "c", true
	a2, _ := a.handleQueuePage(queuePageMsg{gen: 1, posts: []model.Post{{ID: "x"}}, cursor: "old"})
	if len(f.calls) != 0 || a2.queueCursor != "c" || !a2.queueLoading {
		t.Errorf("stale page applied: calls %v cursor %q loading %v", f.calls, a2.queueCursor, a2.queueLoading)
	}
}

func TestQueuePage_ErrorStopsGrowing(t *testing.T) {
	a, f := appWithPlayer()
	a.queueCursor, a.queueLoading = "c", true
	a2, _ := a.handleQueuePage(queuePageMsg{err: errors.New("boom")})
	if a2.queueCursor != "" || a2.queueLoading || len(f.calls) != 0 {
		t.Errorf("after error: cursor %q loading %v calls %v", a2.queueCursor, a2.queueLoading, f.calls)
	}
}

func TestJukeboxReload_LeavesQueueAlone(t *testing.T) {
	a, _ := genreJukeboxApp("rnb", "c2")
	a2, _ := press(&a, keyMsg("P"))
	a3, _ := a2.updateInner(jukeboxLoadedMsg{genre: "rnb", posts: nil, cursor: "other"})
	a3.jukebox = a3.jukebox.SetFetching("punk")
	if a3.queueGenre != "rnb" || a3.queueCursor != "c2" || a3.queueGen != 1 {
		t.Errorf("queue changed by the tab: genre %q cursor %q gen %d", a3.queueGenre, a3.queueCursor, a3.queueGen)
	}
}

func TestRenderNowPlaying_Genre(t *testing.T) {
	s := player.State{Active: true, Volume: 100, Track: player.Track{Title: "A fairly long title for this test", Artist: "Someone"}}
	if got := ansi.Strip(renderNowPlaying(s, "rnb", 100)); !strings.HasPrefix(got, " ⏮  ⏸  ⏭   [rnb]  A fairly") {
		t.Errorf("wide: %q", got)
	}
	if got := ansi.Strip(renderNowPlaying(s, "rnb", 25)); !strings.Contains(got, "[rnb]") {
		t.Errorf("narrow lost the genre: %q", got)
	}
	if got := ansi.Strip(renderNowPlaying(s, "", 100)); strings.Contains(got, "[") {
		t.Errorf("no genre shows brackets: %q", got)
	}
}

func TestSeparatorRow_ShowsQueueGenre(t *testing.T) {
	a, _ := appWithPlayer()
	a.width, a.active = 100, screenGuilds
	a.queueGenre = "rnb"
	a.playerState = player.State{Active: true, Track: player.Track{Title: "One"}, Volume: 100}
	if got := ansi.Strip((TabsLayout{}).renderSeparatorRow(&a)); !strings.Contains(got, "[rnb]  One") {
		t.Errorf("row = %q", got)
	}
}

func TestRenderNowPlaying_OneReversedStyle(t *testing.T) {
	s := player.State{Active: true, Pos: 1, Duration: 60, Volume: 50, Track: player.Track{Title: "T"}}
	got := renderNowPlaying(s, "", 80)
	want := theme.Highlight.Reverse(true).Render(ansi.Strip(got))
	if got != want {
		t.Errorf("bar is not one reversed span:\n got %q\nwant %q", got, want)
	}
}

func TestPlayerChanged_YtdlMissingShown(t *testing.T) {
	a, f := appWithPlayer()
	f.state = player.State{Err: player.YtdlMissing, ErrSeq: 1}
	a2, _ := a.handlePlayerChanged()
	if a2.notifyText != player.YtdlMissing {
		t.Errorf("notify %q, want %q", a2.notifyText, player.YtdlMissing)
	}
}

func TestPlaybackOff_PKeyOpensBrowserInstead(t *testing.T) {
	a, f := jukeboxApp()
	a.audioPlayback = false
	_, cmd := press(&a, keyMsg("P"))
	if len(f.calls) != 0 {
		t.Errorf("player used with playback off: %v", f.calls)
	}
	if cmd == nil {
		t.Error("no browser command")
	}
}

func TestPlaybackOff_PlayerKeysFallThrough(t *testing.T) {
	a, f := appWithPlayer()
	a.audioPlayback = false
	for _, k := range []string{"s", "S", ">", "<", "]", "["} {
		if _, _, handled := a.handleKeys(keyMsg(k)); handled {
			t.Errorf("%q consumed with playback off", k)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("player used: %v", f.calls)
	}
}

func TestPlaybackOff_HintAndHelpHidden(t *testing.T) {
	a, _ := appWithPlayer()
	a.active, a.width = screenJukebox, 120
	has := func(a App) (hint, help bool) {
		for _, h := range (TabsLayout{}).screenHints(&a) {
			hint = hint || h.key == "P"
		}
		help = strings.Contains(ansi.Strip(strings.Join((TabsLayout{}).helpLines(a), "\n")), "player")
		return
	}
	if hint, help := has(a); !hint || !help {
		t.Errorf("playback on: hint %v help %v, want both", hint, help)
	}
	a.audioPlayback = false
	if hint, help := has(a); hint || help {
		t.Errorf("playback off: hint %v help %v, want neither", hint, help)
	}
}

func TestPlaybackSetting_SaveOffStopsAndPersists(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := config.Save(config.Config{}); err != nil {
		t.Fatalf("config.Save: %v", err)
	}
	a, f := appWithPlayer()
	a.settingsLoaded = true
	m, cmd := a.Update(screens.SaveSettingsMsg{Settings: a.settings, Prefs: screens.LocalPrefs{AudioPlayback: false, ShowGlobeTab: true, ShowJukeboxTab: true}})
	m, cmd = m.(App).Update(cmd())
	cmdYields[struct{}](cmd)
	if m.(App).audioPlayback {
		t.Error("audioPlayback still on")
	}
	if !slices.Contains(f.calls, "stop") {
		t.Errorf("calls %v, want a stop", f.calls)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if !cfg.NoAudioPlayback {
		t.Error("config NoAudioPlayback not saved")
	}
}

func TestPlaybackSetting_FromConfig(t *testing.T) {
	if !newTestApp().audioPlayback {
		t.Error("playback off by default")
	}
	if newTestApp().WithSavedPreferences(config.Config{NoAudioPlayback: true}).audioPlayback {
		t.Error("NoAudioPlayback in config left playback on")
	}
}

func audioPost(id string, tracks ...string) model.Post {
	p := model.Post{ID: id, Content: "listening"}
	for _, t := range tracks {
		p.Attachments = append(p.Attachments, model.Attachment{Type: "audio", Origin: "latex", Src: "https://latex.gg/share/" + t + ".mp3", Title: t})
	}
	return p
}

func feedApp(posts ...model.Post) (App, *fakePlayer) {
	a, f := appWithPlayer()
	a.active = screenFeed
	a.feed = a.feed.SetPosts(posts, "")
	return a, f
}

func TestPlayKey_FeedPlaysOnlyThatTrack(t *testing.T) {
	a, f := feedApp(audioPost("1", "first", "second"), audioPost("2", "other"))
	a.queueGenre, a.queueCursor = "rnb", "c9"
	a2, _ := press(&a, keyMsg("P"))
	if len(f.tracks) != 1 || f.tracks[0].Title != "first" || f.start != 0 {
		t.Fatalf("Play(%v, %d), want only the post's first track", f.tracks, f.start)
	}
	if a2.queueGenre != "" || a2.queueCursor != "" {
		t.Errorf("queue genre %q cursor %q, want none: nothing should follow", a2.queueGenre, a2.queueCursor)
	}
}

func TestPlayKey_FeedPostWithoutAudio(t *testing.T) {
	a, f := feedApp(model.Post{ID: "1", Content: "no music"})
	press(&a, keyMsg("P"))
	if len(f.calls) != 0 {
		t.Errorf("player used for a post without audio: %v", f.calls)
	}
}

func TestPlayKey_FeedPlaybackOffOpensBrowser(t *testing.T) {
	a, f := feedApp(audioPost("1", "first"))
	a.audioPlayback = false
	_, cmd := press(&a, keyMsg("P"))
	if len(f.calls) != 0 || cmd == nil {
		t.Errorf("calls %v cmd %v; want no player call and a browser command", f.calls, cmd != nil)
	}
}

func TestPlayKey_PostDetailPlaysThePostsTrack(t *testing.T) {
	a, f := appWithPlayer()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(audioPost("1", "song"))
	a2, _ := press(&a, keyMsg("P"))
	if len(f.tracks) != 1 || f.tracks[0].Title != "song" {
		t.Fatalf("Play(%v), want the post's track", f.tracks)
	}
	if a2.queueCursor != "" {
		t.Errorf("queue cursor %q, want none", a2.queueCursor)
	}
}

func TestPlayHint_FeedAndPostDetail(t *testing.T) {
	hasP := func(a App) bool {
		for _, h := range (TabsLayout{}).screenHints(&a) {
			if h.key == "P" {
				return true
			}
		}
		return false
	}
	a, _ := feedApp(audioPost("1", "song"))
	if !hasP(a) {
		t.Error("feed: no P hint on an audio post")
	}
	a.audioPlayback = false
	if hasP(a) {
		t.Error("feed: P hint with playback off")
	}
	b, _ := feedApp(model.Post{ID: "1"})
	if hasP(b) {
		t.Error("feed: P hint on a post without audio")
	}
	c, _ := appWithPlayer()
	c.active = screenPostDetail
	c.postDetail = c.postDetail.SetPost(audioPost("1", "song"))
	if !hasP(c) {
		t.Error("post detail: no P hint on an audio post")
	}
}
