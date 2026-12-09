package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/ragnar/cyber-tui/internal/model"
)

// EventOffsets is the website's fixed list of event UTC offsets in minutes,
// east positive. The event modal cycles through it.
var EventOffsets = []int{-720, -660, -600, -570, -540, -480, -420, -360, -300, -240, -210, -180, -120, -60, 0, 60, 120, 180, 210, 240, 270, 300, 330, 345, 360, 390, 420, 480, 525, 540, 570, 600, 630, 660, 720, 765, 780, 840}

// Event status values, matching the website's PostEventBox.
const (
	EventUpcoming = "upcoming"
	EventLive     = "live"
	EventStarted  = "started" // no end time and the start has passed
	EventEnded    = "ended"
)

// EventStatus classifies e at now.
func EventStatus(e model.Event, now time.Time) string {
	switch {
	case now.Before(e.StartAt):
		return EventUpcoming
	case e.EndAt.IsZero():
		return EventStarted
	case now.Before(e.EndAt):
		return EventLive
	default:
		return EventEnded
	}
}

// EventOpen reports whether attendance is still open: until EndAt, or until
// StartAt when the event has no end. The server's Attendance.Open is
// authoritative; this is for rendering before it has been fetched.
func EventOpen(e model.Event, now time.Time) bool {
	if e.EndAt.IsZero() {
		return now.Before(e.StartAt)
	}
	return now.Before(e.EndAt)
}

// EventStatusText is the short status shown on cards and in the detail box
// header: "in 15d 4h", "live · 1h left", "started", "ended".
func EventStatusText(e model.Event, now time.Time) string {
	switch EventStatus(e, now) {
	case EventUpcoming:
		return "in " + coarseDuration(e.StartAt.Sub(now))
	case EventLive:
		return "live · " + coarseDuration(e.EndAt.Sub(now)) + " left"
	case EventStarted:
		return "started"
	default:
		return "ended"
	}
}

// coarseDuration renders d with its two largest units: "15d 4h", "3h 20m",
// "12m". Anything under a minute rounds up to "1m" so an upcoming event never
// reads "in 0m".
func coarseDuration(d time.Duration) string {
	mins := int((d + time.Minute - 1) / time.Minute)
	if mins < 1 {
		mins = 1
	}
	days, hours, m := mins/1440, mins%1440/60, mins%60
	switch {
	case days > 0 && hours > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case days > 0:
		return fmt.Sprintf("%dd", days)
	case hours > 0 && m > 0:
		return fmt.Sprintf("%dh %dm", hours, m)
	case hours > 0:
		return fmt.Sprintf("%dh", hours)
	default:
		return fmt.Sprintf("%dm", m)
	}
}

// EventDuration renders the length of an event with an end time, as the
// website does: "3h", "1d 2h 30m". Empty when there is no end.
func EventDuration(e model.Event) string {
	if e.EndAt.IsZero() {
		return ""
	}
	mins := int(e.EndAt.Sub(e.StartAt).Round(time.Minute) / time.Minute)
	days, hours, m := mins/1440, mins%1440/60, mins%60
	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if m > 0 {
		parts = append(parts, fmt.Sprintf("%dm", m))
	}
	if len(parts) == 0 {
		return "0m"
	}
	return strings.Join(parts, " ")
}

// OffsetLabel renders a UTC offset in minutes as the website does: "UTC",
// "UTC+1", "UTC-3:30", "UTC+5:45".
func OffsetLabel(mins int) string {
	if mins == 0 {
		return "UTC"
	}
	sign := "+"
	if mins < 0 {
		sign, mins = "-", -mins
	}
	if mins%60 == 0 {
		return fmt.Sprintf("UTC%s%d", sign, mins/60)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, mins/60, mins%60)
}

// OffsetMinutesAt returns loc's UTC offset in minutes at instant t.
func OffsetMinutesAt(t time.Time, loc *time.Location) int {
	_, secs := t.In(loc).Zone()
	return secs / 60
}

// FormatEventTime renders t at a fixed offset in the long form used in the
// detail box: "Thu, 24 Dec 2026, 19:00 UTC+1".
func FormatEventTime(t time.Time, offsetMins int) string {
	at := t.In(time.FixedZone("", offsetMins*60))
	return at.Format("Mon, 2 Jan 2006, 15:04") + " " + OffsetLabel(offsetMins)
}

// FormatEventTimeShort renders t at a fixed offset in the short form used on
// cards: "Thu 24 Dec 19:00 UTC+1".
func FormatEventTimeShort(t time.Time, offsetMins int) string {
	at := t.In(time.FixedZone("", offsetMins*60))
	return at.Format("Mon 2 Jan 15:04") + " " + OffsetLabel(offsetMins)
}
