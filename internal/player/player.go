// Package player plays Jukebox tracks through a background mpv process,
// controlled over mpv's JSON IPC.
package player

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	neturl "net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/ragnar/cyber-tui/internal/ui/urlutil"
)

var (
	// ErrNotFound means mpv is not on PATH.
	ErrNotFound = errors.New("player: mpv not found")
	// ErrUnsupported means playback is not implemented on this OS.
	ErrUnsupported = errors.New("player: not supported on this OS")
	// ErrNotAllowed means the track's origin or host is not playable.
	ErrNotAllowed = errors.New("player: track not playable")
)

// YtdlMissing is State.Err when mpv could not run yt-dlp; playback stops.
const YtdlMissing = "yt-dlp not found, install it to play YouTube tracks"

// --ytdl-format because --vid=no alone may still fetch video; --sid=no
// because ytdl_hook otherwise fetches every subtitle track.
var mpvArgs = []string{
	"--idle=yes", "--vid=no", "--sid=no", "--ytdl-format=bestaudio/best",
	"--terminal=no", "--no-config",
}

const writeTimeout = time.Second

// Track is one playable audio attachment.
type Track struct {
	Origin string // "youtube" or "latex"
	URL    string
	Title  string
	Artist string
}

// Allowed reports whether t may be handed to mpv. Any other http URL would
// make mpv or yt-dlp fetch it from the user's machine (localhost, the LAN).
func Allowed(t Track) bool {
	if !urlutil.HTTPURL(t.URL) {
		return false
	}
	u, err := neturl.Parse(t.URL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch t.Origin {
	case "youtube":
		switch host {
		case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be":
			return true
		}
	case "latex":
		return host == "latex.gg"
	}
	return false
}

// State is a snapshot of the player for the now-playing bar.
type State struct {
	Active   bool // a track is current (loading, playing or paused)
	Loading  bool
	Paused   bool
	Pos      float64 // seconds; 0 while unknown
	Duration float64 // seconds; 0 while unknown
	Volume   int
	Track    Track
	Index    int // position of Track in the queue
	Count    int // queue length
	// Err is the last track error, ready to show; ErrSeq increases with
	// each one, so the UI can tell a new error from one it has shown.
	Err    string
	ErrSeq int
}

// Player owns one mpv process, started on the first Play. Safe for
// concurrent use.
type Player struct {
	start func() (net.Conn, error)

	mu      sync.Mutex
	conn    net.Conn
	reqID   int
	kinds   map[int]string // request_id -> command, for replies we act on
	pending int            // loadfile commands not yet answered
	wantID  int            // playlist_entry_id of the latest loadfile
	ytdlErr string         // last ytdl_hook "ERROR:" line for the current track
	retried bool           // the current track failed once and was loaded again
	noYtdl  bool           // ytdl_hook could not run yt-dlp for the current track
	fails   int            // tracks failed in a row
	queue   []Track
	state   State

	changes chan struct{}
}

// New returns a Player that runs mpv from PATH, starting at volume.
func New(volume int) *Player {
	p := newPlayer(func() (net.Conn, error) {
		bin, err := exec.LookPath("mpv")
		if err != nil {
			return nil, ErrNotFound
		}
		return startMPV(bin)
	})
	p.state.Volume = min(100, max(0, volume))
	return p
}

func newPlayer(start func() (net.Conn, error)) *Player {
	return &Player{
		start:   start,
		kinds:   map[int]string{},
		changes: make(chan struct{}, 1),
		state:   State{Volume: 100},
	}
}

// Changes signals that State changed. It holds at most one signal; read
// State after receiving.
func (p *Player) Changes() <-chan struct{} { return p.changes }

// State returns the current state.
func (p *Player) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Play replaces the queue with the allowed tracks and plays the one at
// start. It returns ErrNotAllowed when that track is not playable.
func (p *Player) Play(tracks []Track, start int) error {
	if start < 0 || start >= len(tracks) || !Allowed(tracks[start]) {
		return ErrNotAllowed
	}
	var queue []Track
	idx := 0
	for i, t := range tracks {
		if !Allowed(t) {
			continue
		}
		if i == start {
			idx = len(queue)
		}
		queue = append(queue, t)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == nil {
		if err := p.connect(); err != nil {
			return err
		}
	}
	p.queue = queue
	p.fails = 0
	p.load(idx)
	return nil
}

// Append adds the allowed tracks to the end of the queue while a track is
// current. It signals a change even when nothing was added, so the caller
// can fetch further when a whole page was filtered out.
func (p *Player) Append(tracks []Track) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.state.Active {
		return
	}
	for _, t := range tracks {
		if Allowed(t) {
			p.queue = append(p.queue, t)
		}
	}
	p.state.Count = len(p.queue)
	p.notify()
}

// TogglePause pauses or resumes the current track.
func (p *Player) TogglePause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state.Active {
		p.send("", "cycle", "pause")
	}
}

// Next plays the next queued track; at the end it does nothing.
func (p *Player) Next() { p.step(1) }

// Prev plays the previous queued track; at the start it does nothing.
func (p *Player) Prev() { p.step(-1) }

func (p *Player) step(d int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.state.Index + d
	if p.state.Active && i >= 0 && i < len(p.queue) {
		p.load(i)
	}
}

// Volume changes the volume by delta, clamped to 0..100.
func (p *Player) Volume(delta int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.Volume = min(100, max(0, p.state.Volume+delta))
	if p.conn != nil {
		p.send("", "set_property", "volume", p.state.Volume)
	}
	p.notify()
}

// Stop stops playback and clears the queue. mpv keeps running idle.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil {
		p.send("", "stop")
	}
	p.clear()
}

// Close ends mpv: it quits when the connection closes.
func (p *Player) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil {
		p.conn.Close()
		p.conn = nil
	}
}

// connect starts mpv and the reader. Caller holds mu.
func (p *Player) connect() error {
	c, err := p.start()
	if err != nil {
		return err
	}
	p.conn = c
	p.reqID, p.pending, p.wantID = 0, 0, 0
	p.kinds = map[int]string{}
	for i, name := range []string{"time-pos", "duration", "pause"} {
		p.send("", "observe_property", i+1, name)
	}
	p.send("", "request_log_messages", "warn")
	p.send("", "set_property", "volume", p.state.Volume)
	go p.read(c)
	return nil
}

// load plays queue[i]. Caller holds mu.
func (p *Player) load(i int) {
	p.state.Active, p.state.Loading = true, true
	p.state.Paused = false
	p.state.Pos, p.state.Duration = 0, 0
	p.state.Track, p.state.Index, p.state.Count = p.queue[i], i, len(p.queue)
	p.ytdlErr = ""
	p.retried = false
	p.noYtdl = false
	// mpv keeps pause across files: a new track must play.
	p.send("", "set_property", "pause", false)
	p.pending++
	p.send("loadfile", "loadfile", p.queue[i].URL, "replace")
	p.notify()
}

// clear drops the queue and current track. Caller holds mu.
func (p *Player) clear() {
	p.queue = nil
	p.state = State{Volume: p.state.Volume, Err: p.state.Err, ErrSeq: p.state.ErrSeq}
	p.notify()
}

// send writes one command. kind names commands whose reply is handled.
// Caller holds mu; the write deadline keeps a hung mpv from blocking the UI.
func (p *Player) send(kind string, args ...any) {
	if p.conn == nil {
		return
	}
	p.reqID++
	if kind != "" {
		p.kinds[p.reqID] = kind
	}
	b, _ := json.Marshal(map[string]any{"command": args, "request_id": p.reqID})
	p.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := p.conn.Write(append(b, '\n')); err != nil {
		p.conn.Close()
		p.conn = nil
		p.clear()
	}
}

func (p *Player) notify() {
	select {
	case p.changes <- struct{}{}:
	default:
	}
}

type wireMsg struct {
	Event     string          `json:"event"`
	Name      string          `json:"name"`
	Data      json.RawMessage `json:"data"`
	RequestID int             `json:"request_id"`
	Error     string          `json:"error"`
	Reason    string          `json:"reason"`
	EntryID   int             `json:"playlist_entry_id"`
	FileError string          `json:"file_error"`
	Prefix    string          `json:"prefix"`
	Text      string          `json:"text"`
}

func (p *Player) read(c net.Conn) {
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var m wireMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		p.mu.Lock()
		if p.conn == c {
			p.handle(m)
		}
		p.mu.Unlock()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == c {
		c.Close()
		p.conn = nil
		p.clear()
	}
}

// handle applies one message. Caller holds mu.
func (p *Player) handle(m wireMsg) {
	if m.Event == "" {
		p.reply(m)
		return
	}
	switch m.Event {
	case "property-change":
		p.property(m)
	case "file-loaded":
		p.state.Loading = false
		p.notify()
	case "log-message":
		log.Printf("mpv: [%s] %s", m.Prefix, strings.TrimSpace(m.Text))
		if m.Prefix == "ytdl_hook" && strings.HasPrefix(m.Text, "ERROR:") {
			p.ytdlErr = strings.TrimSpace(m.Text)
		}
		if m.Prefix == "ytdl_hook" && strings.Contains(m.Text, "youtube-dl failed: not found") {
			p.noYtdl = true
		}
	case "end-file":
		p.endFile(m)
	}
}

func (p *Player) reply(m wireMsg) {
	kind := p.kinds[m.RequestID]
	delete(p.kinds, m.RequestID)
	if kind != "loadfile" {
		return
	}
	p.pending--
	if m.Error != "success" {
		p.fail(m.Error)
		return
	}
	var d struct {
		EntryID int `json:"playlist_entry_id"`
	}
	json.Unmarshal(m.Data, &d)
	p.wantID = d.EntryID
}

func (p *Player) property(m wireMsg) {
	if !p.state.Active {
		return
	}
	switch m.Name {
	case "time-pos":
		var f float64
		json.Unmarshal(m.Data, &f) // no data while nothing is loaded: stays 0
		if f > 0 {
			p.fails = 0 // the track plays
		}
		old := int(p.state.Pos)
		p.state.Pos = f
		if int(f) == old {
			return // mpv sends many per second; the bar shows whole seconds
		}
	case "duration":
		var f float64
		json.Unmarshal(m.Data, &f)
		p.state.Duration = f
	case "pause":
		json.Unmarshal(m.Data, &p.state.Paused)
	default:
		return
	}
	p.notify()
}

// endFile advances on eof and error, but only for the track we last asked
// for: an end-file for the previous track can arrive after a new loadfile,
// and acting on it would skip a track.
func (p *Player) endFile(m wireMsg) {
	if p.pending > 0 || m.EntryID != p.wantID || !p.state.Active {
		return
	}
	switch m.Reason {
	case "eof":
		p.advance()
	case "error":
		log.Printf("mpv: track failed: %s (ytdl: %q)", m.FileError, p.ytdlErr)
		// Without yt-dlp every YouTube track fails at once; skipping would
		// run through the whole queue and keep fetching pages.
		if p.noYtdl {
			p.state.Err = YtdlMissing
			p.state.ErrSeq++
			p.clear()
			return
		}
		// A stream that opened but played nothing often plays on a second
		// try (yt-dlp resolves a fresh stream URL). yt-dlp's own errors
		// (removed, private) do not change, so those skip at once.
		if p.ytdlErr == "" && !p.retried {
			p.load(p.state.Index)
			p.retried = true
			return
		}
		msg := p.ytdlErr
		if msg == "" {
			msg = m.FileError
		}
		p.fail(msg)
	}
}

// maxFails is how many tracks in a row may fail before playback stops: an
// outdated yt-dlp or no network fails every track, and skipping would run
// through the whole queue and keep fetching pages.
const maxFails = 3

func (p *Player) fail(msg string) {
	msg = strings.TrimPrefix(msg, "ERROR: ")
	p.fails++
	p.state.ErrSeq++
	if p.fails >= maxFails {
		p.state.Err = fmt.Sprintf("stopped after %d failed tracks: %s", maxFails, msg)
		p.clear()
		return
	}
	p.state.Err = "track failed: " + msg
	p.advance()
}

func (p *Player) advance() {
	if i := p.state.Index + 1; i < len(p.queue) {
		p.load(i)
		return
	}
	p.clear()
}
