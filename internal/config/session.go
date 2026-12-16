package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ragnar/cyber-tui/internal/ui/theme"
)

// Config holds all persistent state for the app: session tokens, user preferences,
// and app settings. It is stored as JSON at DefaultPath() (mode 0600).
//
// App settings (APIBaseURL, UseMock, etc.) are edited manually in the file.
// Session fields (RefreshToken, Username, Email, SavedAt) are written on login.
// Density is written when the user toggles display density.
type Config struct {
	// Session state — written on successful login.
	RefreshToken string    `json:"refreshToken"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	SavedAt      time.Time `json:"savedAt"`

	// User preferences — written on change.
	Density string `json:"density,omitempty"` // "" = dense (default) | "relaxed"
	// Timezone is a fixed UTC offset label, e.g. "UTC+5:30" or "UTC-8".
	// Empty string defaults to UTC.
	Timezone string `json:"timezone,omitempty"`

	// App settings — edit manually in the config file (DefaultPath).
	// Theme selects the color palette: "cyber" (default), "c64", "vt320", "bland", "custom".
	Theme string `json:"theme,omitempty"`
	// CustomPalette holds the user-built palette for the "custom" theme,
	// saved from the in-TUI theme editor. Nil until the user saves one.
	CustomPalette *theme.Palette `json:"customPalette,omitempty"`
	// APIBaseURL overrides the default API endpoint (https://api.cyberspace.online).
	APIBaseURL string `json:"apiBaseURL,omitempty"`
	// AllowInsecureAPI permits a plain http:// APIBaseURL to a non-loopback host.
	// Off by default so bearer tokens are never sent in cleartext by accident.
	AllowInsecureAPI bool `json:"allowInsecureApi,omitempty"`
	// UseMock runs the app against mock data (no credentials needed).
	UseMock bool `json:"useMock,omitempty"`
	// Debug writes a metadata-only debug log to the user cache dir; read at
	// startup, so a change applies on the next launch.
	Debug bool `json:"debug,omitempty"`
	// AutoEmail and AutoPassword pre-fill credentials for automatic login on startup.
	// Stored in plain text — the file is created with mode 0600.
	AutoEmail    string `json:"autoEmail,omitempty"`
	AutoPassword string `json:"autoPassword,omitempty"`
	// SSHListenAddr enables SSH server mode when non-empty (e.g. ":2222").
	SSHListenAddr string `json:"sshListenAddr,omitempty"`
	// SSHHostKeyPath is the path to the SSH host key file (default: ./ssh_host_key).
	SSHHostKeyPath string `json:"sshHostKeyPath,omitempty"`
	// AllowRemoteSSH permits sshListenAddr to bind a non-loopback address.
	// SSH server mode performs no authentication, so binding beyond loopback
	// exposes a full unauthenticated session to anyone who can reach it.
	// Off by default so a non-loopback sshListenAddr requires two deliberate
	// config choices instead of one.
	AllowRemoteSSH bool `json:"allowRemoteSsh,omitempty"`

	// WanderLust controls the wander mode easter egg, which silently updates
	// the profile location to a random position twice per day.
	// Defaults to false (off) when absent from the JSON file.
	WanderLust bool `json:"wanderLust"`
	// LastWandered records when wander mode last fired.
	// Zero value means it has never run, which triggers an immediate update.
	LastWandered time.Time `json:"lastWandered,omitempty"`

	// MaxThreadDepth controls how many levels of reply nesting are visually
	// indented in the post detail view. 0 is treated as the default (3).
	MaxThreadDepth int `json:"maxThreadDepth,omitempty"`

	// ImageViewer controls how image URLs are opened when a terminal graphics
	// protocol is detected. "terminal" (default) displays the image in a
	// fullscreen modal; "browser" always opens in the OS default browser.
	ImageViewer string `json:"imageViewer,omitempty"`

	// InlineImages enables rendering each post's first image attachment
	// directly in the feed and post detail views, instead of just a link.
	// Experimental — off by default. Still subject to the same graphics
	// protocol detection and ImageViewer/ephemeral-session gating as the
	// fullscreen image viewer.
	InlineImages bool `json:"inlineImages,omitempty"`

	// GraphicsProtocol overrides automatic terminal graphics-protocol
	// detection. "" (default) autodetects via env vars and a DA1 probe; set
	// to "kitty", "iterm2", "sixel", or "none" to force a choice when
	// autodetection is unreliable — e.g. mintty/Git Bash on Windows, which
	// supports Sixel but doesn't reliably answer the DA1 probe query.
	GraphicsProtocol string `json:"graphicsProtocol,omitempty"`

	// Dithering enables Bayer-ordered dithering and duotone recoloring for
	// terminal-rendered images — a port of cyberspace.online webui's
	// RasterImage shader effect. Only applies when ImageViewer != "browser".
	Dithering bool `json:"dithering,omitempty"`

	// FeedManualRefreshOnly disables Feed's background poll (see
	// docs/39-feed-background-poll.md) — the 60s tea.Tick chain that fetches
	// a peek page to stage the "(N) new posts" badge. Off (auto-poll) by
	// default when absent from the JSON file, preserving existing behavior.
	// The manual Up-arrow-at-top refresh gesture is unaffected either way.
	FeedManualRefreshOnly bool `json:"feedManualRefreshOnly,omitempty"`

	// DesktopNotifications enables OS desktop notifications (an OSC 9 escape
	// written to stdout) for new C-Mail and new activity notifications while
	// the app is backgrounded — see docs/53-desktop-notifications.md. Off by
	// default when absent from the JSON file; opt-in because it only works on
	// terminals that support OSC 9 and would be noise otherwise. Never fires
	// from an SSH-hosted (ephemeral) session — the toast would pop on the host.
	DesktopNotifications bool `json:"desktopNotifications,omitempty"`

	// Volume is the music player volume (0..100), saved on quit. Nil means
	// absent, which defaults to 50; a pointer so a saved 0 survives.
	Volume *int `json:"volume,omitempty"`

	// KeywordAlerts is a user-edited list of words/phrases that raise a
	// Notifications-tab entry (and, subject to DesktopNotifications, an OSC 9
	// toast) whenever they appear as a whole word anywhere content is scanned
	// — cIRC, C-Mail, posts, replies, and post topics/tags. Edited via the
	// Settings screen. Empty by default.
	KeywordAlerts []string `json:"keywordAlerts,omitempty"`

	// TypingIndicatorsDisabled turns off C-Mail's whole typing-indicator
	// subsystem (see docs/00-battery-audit.md item #6): the inbound
	// typing-presence RTDB subscription, the outbound announce/clear calls
	// and their heartbeat re-announce chain, and the merged animation/
	// idle-check tea.Tick. Off (indicators enabled) by default when absent
	// from the JSON file, preserving existing behavior — inverted at load
	// time so the rest of the app reads the positive
	// "typingIndicatorsEnabled" instead of double-negating this field.
	TypingIndicatorsDisabled bool `json:"typingIndicatorsDisabled,omitempty"`

	// HideGlobeTab removes the Globe tab from the tab bar/nav sidebar and
	// arrow-key cycling (same as Search's hidden entry) when true. Off by
	// default (tab shown) when absent from the JSON file.
	HideGlobeTab bool `json:"hideGlobeTab,omitempty"`

	// HideJukeboxTab hides the Jukebox tab the same way. Off by default.
	HideJukeboxTab bool `json:"hideJukeboxTab,omitempty"`

	// NoAudioPlayback turns in-app playback through mpv off: P on the
	// Jukebox opens the track in the browser. Off by default (playback on).
	NoAudioPlayback bool `json:"noAudioPlayback,omitempty"`

	// RevealContentWarnings shows content-warned posts in full everywhere,
	// keeping only the "CW: <text>" label. Off by default: the API requires
	// such posts to reveal title, body and attachments only on request, and
	// turning this on is the reader's standing request.
	RevealContentWarnings bool `json:"revealContentWarnings,omitempty"`

	// ConfirmExit makes q / ctrl+q ask y/n before quitting. Off by default.
	ConfirmExit bool `json:"confirmExit,omitempty"`

	// ImageScale multiplies the fullscreen image modal's display size,
	// relative to the image's own native (1:1 pixel) size — 1.0 shows it at
	// native size (clamped to fit the terminal), not a fraction of the
	// terminal window. 0 (absent from the file) means the default, 1.0.
	// Terminal graphics protocols disagree on how a requested cell box maps
	// to on-screen pixels (font metrics, DPI, terminal zoom all vary), so
	// this is a manual per-machine correction rather than something the app
	// can detect — see docs/46-image-modal-scale.md. Also adjustable live
	// with +/- while the modal is open, for the current session only.
	ImageScale float64 `json:"imageScale,omitempty"`

	// HardBreakKey is the compose key that inserts a markdown hard line break,
	// as a Bubble Tea key string with a ctrl, alt or shift modifier
	// ("alt+enter", "ctrl+l"). Empty means the default. The value is validated
	// where it is used, since the key rules live with the compose screens.
	HardBreakKey string `json:"hardBreakKey,omitempty"`
}

// MinImageScale and MaxImageScale bound both the config value and live +/-
// adjustment: 0.2x to 2x the image's native size. Upscaling past native
// resolution is allowed (unlike inline thumbnails) since this is a deliberate
// user zoom, capped at 2x so it doesn't get too blurry.
const (
	MinImageScale = 0.2
	MaxImageScale = 2.0
)

// GetImageScale returns ImageScale, substituting the default (1.0) when the
// field is zero (absent from the config file) and clamping to
// [MinImageScale, MaxImageScale].
func (c Config) GetImageScale() float64 {
	s := c.ImageScale
	if s <= 0 {
		s = 1.0
	}
	if s < MinImageScale {
		s = MinImageScale
	}
	if s > MaxImageScale {
		s = MaxImageScale
	}
	return s
}

// GetMaxThreadDepth returns MaxThreadDepth, substituting the default (3) when
// the field is zero (i.e. absent from the config file).
func (c Config) GetMaxThreadDepth() int {
	if c.MaxThreadDepth <= 0 {
		return 3
	}
	return c.MaxThreadDepth
}

// GetHardBreakKey returns HardBreakKey, substituting the default
// ("alt+enter") when the field is empty (absent from the config file).
func (c Config) GetHardBreakKey() string {
	if c.HardBreakKey == "" {
		return "alt+enter"
	}
	return c.HardBreakKey
}

// Dir returns the config directory: %AppData%\cyber-tui on Windows, and
// $XDG_CONFIG_HOME/cyber-tui or ~/.config/cyber-tui elsewhere. macOS
// deliberately skips os.UserConfigDir (~/Library/Application Support) in
// favour of ~/.config, like most terminal tools. It does not create the dir.
func Dir() (string, error) {
	if runtime.GOOS == "windows" {
		d, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(d, "cyber-tui"), nil
	}
	// The XDG spec says a relative value must be ignored.
	if x := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "cyber-tui"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "cyber-tui"), nil
}

// DefaultPath returns the canonical path for the config file: Dir()/config.json.
func DefaultPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads the config file at the default path.
// Returns an empty Config (not an error) when the file does not exist.
func Load() (Config, error) {
	path, err := DefaultPath()
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil
		}
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Save writes the config to the default path with mode 0600 (owner read/write only),
// creating the config directory (0700) if needed.
func Save(c Config) error {
	path, err := DefaultPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

// AvailableTimezones is the ordered list of UTC offsets shown in the timezone picker.
// These are fixed offsets — no DST adjustments.
var AvailableTimezones = []string{
	"UTC-12", "UTC-11", "UTC-10", "UTC-9", "UTC-8", "UTC-7", "UTC-6",
	"UTC-5", "UTC-4", "UTC-3", "UTC-2", "UTC-1", "UTC",
	"UTC+1", "UTC+2", "UTC+3", "UTC+4", "UTC+5", "UTC+5:30", "UTC+5:45",
	"UTC+6", "UTC+7", "UTC+8", "UTC+9", "UTC+9:30", "UTC+10", "UTC+11",
	"UTC+12", "UTC+12:45", "UTC+13", "UTC+14",
}

// GetLocation returns the *time.Location for the configured timezone.
// Returns time.UTC when Timezone is empty.
func (c Config) GetLocation() *time.Location {
	return ParseTimezoneLabel(c.Timezone)
}

// ParseTimezoneLabel converts a label like "UTC+5:30" or "UTC-8" to a fixed
// *time.Location. Returns time.UTC for "" or "UTC", and for any label that
// does not parse — the config file is hand-editable, so malformed input must
// degrade to UTC rather than panic or yield a partial offset.
func ParseTimezoneLabel(label string) *time.Location {
	if label == "" || label == "UTC" {
		return time.UTC
	}
	if !strings.HasPrefix(label, "UTC") {
		return time.UTC
	}
	rest := label[3:]
	sign := 1
	if len(rest) > 0 && rest[0] == '-' {
		sign = -1
		rest = rest[1:]
	} else if len(rest) > 0 && rest[0] == '+' {
		rest = rest[1:]
	}
	hours, mins := 0, 0
	if idx := strings.Index(rest, ":"); idx >= 0 {
		if _, err := fmt.Sscanf(rest[:idx], "%d", &hours); err != nil {
			return time.UTC
		}
		if _, err := fmt.Sscanf(rest[idx+1:], "%d", &mins); err != nil {
			return time.UTC
		}
	} else {
		if _, err := fmt.Sscanf(rest, "%d", &hours); err != nil {
			return time.UTC
		}
	}
	offset := sign * (hours*3600 + mins*60)
	return time.FixedZone(label, offset)
}

// IsWanderEnabled reports whether wander mode is active.
func (c Config) IsWanderEnabled() bool {
	return c.WanderLust
}

// WanderInterval is the minimum time between wander mode location updates.
const WanderInterval = 12 * time.Hour

// ShouldWanderNow reports whether a wander mode update should fire right now.
// It returns true when wander is enabled and the last update was either never
// performed (zero timestamp) or occurred more than WanderInterval ago.
func ShouldWanderNow(cfg Config) bool {
	if !cfg.IsWanderEnabled() {
		return false
	}
	return cfg.LastWandered.IsZero() ||
		time.Since(cfg.LastWandered) >= WanderInterval
}
