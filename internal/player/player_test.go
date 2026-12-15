package player_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/ragnar/cyber-tui/internal/player"
)

// fakeMPV answers every command with success and gives each loadfile the
// next playlist_entry_id. Replies and test events share one ordered queue,
// so a reply is always handled before an event sent after it.
type fakeMPV struct {
	conn  net.Conn
	out   chan string
	mu    sync.Mutex
	loads []string
	cmds  [][]any
}

func newFake(t *testing.T) (*fakeMPV, func() (net.Conn, error)) {
	t.Helper()
	f := &fakeMPV{out: make(chan string, 100)}
	start := func() (net.Conn, error) {
		ours, theirs := net.Pipe()
		f.conn = theirs
		go f.serve(theirs)
		return ours, nil
	}
	return f, start
}

func (f *fakeMPV) serve(c net.Conn) {
	go func() {
		for line := range f.out {
			if _, err := c.Write([]byte(line + "\n")); err != nil {
				return
			}
		}
	}()
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		var m struct {
			Command   []any `json:"command"`
			RequestID int   `json:"request_id"`
		}
		json.Unmarshal(sc.Bytes(), &m)
		f.mu.Lock()
		f.cmds = append(f.cmds, m.Command)
		if m.Command[0] == "loadfile" {
			f.loads = append(f.loads, m.Command[1].(string))
			f.out <- fmt.Sprintf(`{"data":{"playlist_entry_id":%d},"request_id":%d,"error":"success"}`, len(f.loads), m.RequestID)
		} else {
			f.out <- fmt.Sprintf(`{"request_id":%d,"error":"success"}`, m.RequestID)
		}
		f.mu.Unlock()
	}
}

func (f *fakeMPV) event(s string) { f.out <- s }

func (f *fakeMPV) loaded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.loads...)
}

func (f *fakeMPV) sent(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cmds {
		if c[0] == name {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitLoads(t *testing.T, f *fakeMPV, n int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("%d loadfile commands", n), func() bool { return len(f.loaded()) >= n })
}

// settle gives the player time to act on events that must not change
// anything; a later waitFor would miss a wrong extra loadfile otherwise.
func settle() { time.Sleep(50 * time.Millisecond) }

func yt(id string) player.Track {
	return player.Track{Origin: "youtube", URL: "https://www.youtube.com/watch?v=" + id, Title: id}
}

func TestAllowed_OriginAndHost(t *testing.T) {
	cases := []struct {
		track player.Track
		want  bool
	}{
		{player.Track{Origin: "youtube", URL: "https://www.youtube.com/watch?v=abc"}, true},
		{player.Track{Origin: "youtube", URL: "https://music.youtube.com/watch?v=abc&si=x"}, true},
		{player.Track{Origin: "youtube", URL: "https://youtu.be/abc?si=x"}, true},
		{player.Track{Origin: "youtube", URL: "https://M.YouTube.com/watch?v=abc"}, true},
		{player.Track{Origin: "latex", URL: "https://latex.gg/share/nY7wftdj.mp3"}, true},
		{player.Track{Origin: "youtube", URL: "https://latex.gg/share/x.mp3"}, false},
		{player.Track{Origin: "latex", URL: "https://www.youtube.com/watch?v=abc"}, false},
		{player.Track{Origin: "youtube", URL: "https://youtube.com.evil.example/watch?v=abc"}, false},
		{player.Track{Origin: "youtube", URL: "http://127.0.0.1/watch?v=abc"}, false},
		{player.Track{Origin: "latex", URL: "file:///etc/passwd"}, false},
		{player.Track{Origin: "latex", URL: "lavfi://sine"}, false},
		{player.Track{Origin: "soundcloud", URL: "https://soundcloud.com/x"}, false},
	}
	for _, c := range cases {
		if got := player.Allowed(c.track); got != c.want {
			t.Errorf("Allowed(%+v) = %v, want %v", c.track, got, c.want)
		}
	}
}

func TestPlay_SkipsDisallowedTracks(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	bad := player.Track{Origin: "youtube", URL: "http://192.168.1.1/x"}
	if err := p.Play([]player.Track{yt("a"), bad, yt("c"), yt("d")}, 2); err != nil {
		t.Fatal(err)
	}
	waitLoads(t, f, 1)
	s := p.State()
	if s.Index != 1 || s.Count != 3 || s.Track.Title != "c" {
		t.Errorf("state = index %d count %d track %q, want 1, 3, c", s.Index, s.Count, s.Track.Title)
	}
	if got := f.loaded()[0]; got != yt("c").URL {
		t.Errorf("loaded %q, want track c", got)
	}
}

func TestPlay_DisallowedStart(t *testing.T) {
	_, start := newFake(t)
	p := player.NewWithStart(start)
	bad := player.Track{Origin: "latex", URL: "https://example.com/x.mp3"}
	if err := p.Play([]player.Track{bad}, 0); !errors.Is(err, player.ErrNotAllowed) {
		t.Errorf("err = %v, want ErrNotAllowed", err)
	}
}

func TestPlay_StartError(t *testing.T) {
	p := player.NewWithStart(func() (net.Conn, error) { return nil, player.ErrNotFound })
	if err := p.Play([]player.Track{yt("a")}, 0); !errors.Is(err, player.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if p.State().Active {
		t.Error("player active after a failed start")
	}
}

func TestEndFile_EOFAdvances(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"end-file","reason":"eof","playlist_entry_id":1}`)
	waitLoads(t, f, 2)
	if got := p.State().Track.Title; got != "b" {
		t.Errorf("current = %q, want b", got)
	}
}

func TestEndFile_StaleEOFIgnored(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b"), yt("c")}, 0)
	waitLoads(t, f, 1)
	p.Next()
	waitLoads(t, f, 2)
	f.event(`{"event":"end-file","reason":"eof","playlist_entry_id":1}`)
	settle()
	if n := len(f.loaded()); n != 2 {
		t.Errorf("%d loadfile commands, want 2 (stale eof skipped a track)", n)
	}
	if got := p.State().Track.Title; got != "b" {
		t.Errorf("current = %q, want b", got)
	}
}

func TestEndFile_ErrorShowsYtdlMessageAndSkips(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"log-message","prefix":"ytdl_hook","level":"error","text":"ERROR: [youtube] a: This video is unavailable\n"}`)
	f.event(`{"event":"log-message","prefix":"ytdl_hook","level":"error","text":"youtube-dl failed: unexpected error occurred\n"}`)
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":1,"file_error":"unrecognized file format"}`)
	waitLoads(t, f, 2)
	s := p.State()
	if s.Err != "track failed: [youtube] a: This video is unavailable" || s.ErrSeq != 1 {
		t.Errorf("err = %q seq %d", s.Err, s.ErrSeq)
	}
	if s.Track.Title != "b" {
		t.Errorf("current = %q, want b", s.Track.Title)
	}
}

func TestEndFile_ErrorFallsBackToFileError(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":1,"file_error":"loading failed"}`)
	waitLoads(t, f, 2)
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":2,"file_error":"loading failed"}`)
	waitFor(t, "error", func() bool { return p.State().ErrSeq == 1 })
	if s := p.State(); s.Err != "track failed: loading failed" || s.Active {
		t.Errorf("err = %q active %v, want track failed: loading failed, inactive", s.Err, s.Active)
	}
}

func TestEndFile_LastTrackClears(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"end-file","reason":"eof","playlist_entry_id":1}`)
	waitFor(t, "inactive", func() bool { return !p.State().Active })
}

func TestEndFile_StopIgnored(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"end-file","reason":"stop","playlist_entry_id":1}`)
	settle()
	if n := len(f.loaded()); n != 1 || !p.State().Active {
		t.Errorf("%d loads, active %v; want 1, true", n, p.State().Active)
	}
}

func TestPrevNext_AtEnds(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	p.Prev()
	p.Next()
	p.Next()
	waitLoads(t, f, 2)
	settle()
	if n := len(f.loaded()); n != 2 {
		t.Errorf("%d loadfile commands, want 2", n)
	}
	p.Prev()
	waitLoads(t, f, 3)
	if got := p.State().Track.Title; got != "a" {
		t.Errorf("current = %q, want a", got)
	}
}

func TestStop_ClearsAndNextDoesNothing(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	p.Stop()
	p.Next()
	settle()
	if s := p.State(); s.Active || s.Count != 0 {
		t.Errorf("after Stop: active %v count %d", s.Active, s.Count)
	}
	if n := len(f.loaded()); n != 1 {
		t.Errorf("%d loadfile commands, want 1", n)
	}
	if !f.sent("stop") {
		t.Error("stop not sent to mpv")
	}
}

func TestProperties_UpdateState(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"property-change","id":1,"name":"time-pos"}`)
	f.event(`{"event":"file-loaded"}`)
	f.event(`{"event":"property-change","id":2,"name":"duration","data":285.5}`)
	f.event(`{"event":"property-change","id":1,"name":"time-pos","data":12.3}`)
	f.event(`{"event":"property-change","id":3,"name":"pause","data":true}`)
	waitFor(t, "paused", func() bool { return p.State().Paused })
	s := p.State()
	if s.Loading || s.Duration != 285.5 || s.Pos != 12.3 {
		t.Errorf("state = loading %v duration %v pos %v", s.Loading, s.Duration, s.Pos)
	}
}

func TestVolume_Clamps(t *testing.T) {
	_, start := newFake(t)
	p := player.NewWithStart(start)
	p.Volume(5)
	if v := p.State().Volume; v != 100 {
		t.Errorf("volume = %d, want 100", v)
	}
	for range 25 {
		p.Volume(-5)
	}
	if v := p.State().Volume; v != 0 {
		t.Errorf("volume = %d, want 0", v)
	}
}

func TestMPVExit_ClearsAndRestartsOnPlay(t *testing.T) {
	f, start := newFake(t)
	starts := 0
	p := player.NewWithStart(func() (net.Conn, error) { starts++; return start() })
	defer p.Close()
	p.Play([]player.Track{yt("a")}, 0)
	waitLoads(t, f, 1)
	f.conn.Close()
	waitFor(t, "inactive after mpv exit", func() bool { return !p.State().Active })
	if err := p.Play([]player.Track{yt("b")}, 0); err != nil {
		t.Fatal(err)
	}
	if starts != 2 {
		t.Errorf("mpv started %d times, want 2", starts)
	}
}

func TestChanges_Signals(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a")}, 0)
	waitLoads(t, f, 1)
	select {
	case <-p.Changes():
	case <-time.After(time.Second):
		t.Fatal("no change signal after Play")
	}
}

func TestEndFile_StreamErrorRetriesOnce(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":1,"file_error":"no audio or video data played"}`)
	waitLoads(t, f, 2)
	if got := f.loaded()[1]; got != yt("a").URL {
		t.Fatalf("second load = %q, want a again", got)
	}
	if s := p.State(); s.ErrSeq != 0 || s.Track.Title != "a" {
		t.Errorf("after retry: err seq %d, track %q; want 0, a", s.ErrSeq, s.Track.Title)
	}
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":2,"file_error":"no audio or video data played"}`)
	waitLoads(t, f, 3)
	if s := p.State(); s.ErrSeq != 1 || s.Track.Title != "b" {
		t.Errorf("after second failure: err seq %d, track %q; want 1, b", s.ErrSeq, s.Track.Title)
	}
}

func TestEndFile_RetryResetsPerTrack(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":1,"file_error":"x"}`)
	waitLoads(t, f, 2)
	f.event(`{"event":"end-file","reason":"eof","playlist_entry_id":2}`)
	waitLoads(t, f, 3)
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":3,"file_error":"x"}`)
	waitLoads(t, f, 4)
	if got := f.loaded()[3]; got != yt("b").URL || p.State().ErrSeq != 0 {
		t.Errorf("b was not retried: load %q, err seq %d", got, p.State().ErrSeq)
	}
}

func TestAppend_GrowsQueue(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a")}, 0)
	waitLoads(t, f, 1)
	<-p.Changes()
	p.Append([]player.Track{yt("b"), {Origin: "youtube", URL: "http://10.0.0.1/x"}})
	if s := p.State(); s.Count != 2 {
		t.Errorf("count = %d, want 2 (disallowed track dropped)", s.Count)
	}
	p.Next()
	waitLoads(t, f, 2)
	if got := p.State().Track.Title; got != "b" {
		t.Errorf("current = %q, want b", got)
	}
}

func TestAppend_EmptySignals(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a")}, 0)
	waitLoads(t, f, 1)
	<-p.Changes()
	p.Append(nil)
	select {
	case <-p.Changes():
	case <-time.After(time.Second):
		t.Fatal("no change signal after an empty Append")
	}
}

func TestAppend_IgnoredWhenStopped(t *testing.T) {
	_, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Append([]player.Track{yt("a")})
	if s := p.State(); s.Active || s.Count != 0 {
		t.Errorf("stopped player grew: active %v count %d", s.Active, s.Count)
	}
}

func TestEndFile_YtdlMissingStops(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"log-message","prefix":"ytdl_hook","level":"error","text":"Subprocess failed: init\n"}`)
	f.event(`{"event":"log-message","prefix":"ytdl_hook","level":"error","text":"youtube-dl failed: not found or not enough permissions\n"}`)
	f.event(`{"event":"end-file","reason":"error","playlist_entry_id":1,"file_error":"unrecognized file format"}`)
	waitFor(t, "stop", func() bool { return !p.State().Active })
	settle()
	s := p.State()
	if s.Err != player.YtdlMissing || s.ErrSeq != 1 {
		t.Errorf("err = %q seq %d, want YtdlMissing, 1", s.Err, s.ErrSeq)
	}
	if n := len(f.loaded()); n != 1 {
		t.Errorf("%d loadfile commands, want 1 (no retry, no skip)", n)
	}
}

// failTrack makes the track loaded as entry id fail with a yt-dlp error, so
// it is skipped without a retry.
func failTrack(f *fakeMPV, id int) {
	f.event(`{"event":"log-message","prefix":"ytdl_hook","level":"error","text":"ERROR: [youtube] x: Requested format is not available\n"}`)
	f.event(fmt.Sprintf(`{"event":"end-file","reason":"error","playlist_entry_id":%d,"file_error":"unrecognized file format"}`, id))
}

func TestFail_StopsAfterThreeInARow(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b"), yt("c"), yt("d")}, 0)
	for i := 1; i <= 3; i++ {
		waitLoads(t, f, i)
		failTrack(f, i)
	}
	waitFor(t, "stop", func() bool { return !p.State().Active })
	settle()
	s := p.State()
	if s.Err != "stopped after 3 failed tracks: [youtube] x: Requested format is not available" || s.ErrSeq != 3 {
		t.Errorf("err = %q seq %d", s.Err, s.ErrSeq)
	}
	if n := len(f.loaded()); n != 3 {
		t.Errorf("%d loadfile commands, want 3 (d never loaded)", n)
	}
}

func TestFail_PlayingTrackResetsCount(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b"), yt("c"), yt("d"), yt("e")}, 0)
	waitLoads(t, f, 1)
	failTrack(f, 1)
	waitLoads(t, f, 2)
	failTrack(f, 2)
	waitLoads(t, f, 3)
	f.event(`{"event":"property-change","id":1,"name":"time-pos","data":1.5}`)
	f.event(`{"event":"end-file","reason":"eof","playlist_entry_id":3}`)
	waitLoads(t, f, 4)
	failTrack(f, 4)
	waitLoads(t, f, 5)
	if s := p.State(); !s.Active || s.Track.Title != "e" {
		t.Errorf("active %v track %q; want still playing e", s.Active, s.Track.Title)
	}
}

func TestFail_PlayResetsCount(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b"), yt("c")}, 0)
	waitLoads(t, f, 1)
	failTrack(f, 1)
	waitLoads(t, f, 2)
	failTrack(f, 2)
	waitLoads(t, f, 3)
	p.Play([]player.Track{yt("x"), yt("y")}, 0)
	waitLoads(t, f, 4)
	failTrack(f, 4)
	waitLoads(t, f, 5)
	if s := p.State(); !s.Active || s.Track.Title != "y" {
		t.Errorf("active %v track %q; want playing y after a fresh P", s.Active, s.Track.Title)
	}
}

func (f *fakeMPV) commands() [][]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]any(nil), f.cmds...)
}

// unpausedBeforeLoad reports whether "set_property pause false" was sent
// right before the n-th loadfile (1-based).
func unpausedBeforeLoad(f *fakeMPV, n int) bool {
	cmds := f.commands()
	seen := 0
	for i, c := range cmds {
		if c[0] != "loadfile" {
			continue
		}
		if seen++; seen == n {
			if i == 0 {
				return false
			}
			prev := cmds[i-1]
			return prev[0] == "set_property" && prev[1] == "pause" && prev[2] == false
		}
	}
	return false
}

func TestLoad_UnpausesForANewTrack(t *testing.T) {
	f, start := newFake(t)
	p := player.NewWithStart(start)
	defer p.Close()
	p.Play([]player.Track{yt("a"), yt("b"), yt("c")}, 0)
	waitLoads(t, f, 1)
	f.event(`{"event":"property-change","id":3,"name":"pause","data":true}`)
	waitFor(t, "paused", func() bool { return p.State().Paused })

	p.Play([]player.Track{yt("x")}, 0)
	waitLoads(t, f, 2)
	p.Next()
	p.Play([]player.Track{yt("y"), yt("z")}, 0)
	waitLoads(t, f, 3)
	p.Next()
	waitLoads(t, f, 4)
	for n := 1; n <= 4; n++ {
		if !unpausedBeforeLoad(f, n) {
			t.Errorf("loadfile %d not preceded by unpause", n)
		}
	}
	if p.State().Paused {
		t.Error("state still paused after a new track")
	}
}
