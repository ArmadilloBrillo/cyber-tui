package screens

import (
	"testing"
	"time"

	"github.com/ragnar/cyber-tui/internal/model"
)

func TestEventStatus_AllStates(t *testing.T) {
	start := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
	withEnd := model.Event{StartAt: start, EndAt: start.Add(3 * time.Hour)}
	noEnd := model.Event{StartAt: start}
	cases := []struct {
		name     string
		e        model.Event
		now      time.Time
		want     string
		wantText string
		wantOpen bool
	}{
		{"upcoming", withEnd, start.Add(-(15*24 + 4) * time.Hour), EventUpcoming, "in 15d 4h", true},
		{"upcoming seconds rounds up", withEnd, start.Add(-10 * time.Second), EventUpcoming, "in 1m", true},
		{"live", withEnd, start.Add(2 * time.Hour), EventLive, "live · 1h left", true},
		{"ended", withEnd, start.Add(3 * time.Hour), EventEnded, "ended", false},
		{"no end, upcoming", noEnd, start.Add(-90 * time.Minute), EventUpcoming, "in 1h 30m", true},
		{"no end, started", noEnd, start, EventStarted, "started", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := EventStatus(tc.e, tc.now); got != tc.want {
				t.Errorf("EventStatus = %q, want %q", got, tc.want)
			}
			if got := EventStatusText(tc.e, tc.now); got != tc.wantText {
				t.Errorf("EventStatusText = %q, want %q", got, tc.wantText)
			}
			if got := EventOpen(tc.e, tc.now); got != tc.wantOpen {
				t.Errorf("EventOpen = %v, want %v", got, tc.wantOpen)
			}
		})
	}
}

func TestEventDuration(t *testing.T) {
	start := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
	cases := []struct {
		end  time.Time
		want string
	}{
		{time.Time{}, ""},
		{start.Add(3 * time.Hour), "3h"},
		{start.Add(26*time.Hour + 30*time.Minute), "1d 2h 30m"},
		{start.Add(45 * time.Minute), "45m"},
	}
	for _, tc := range cases {
		if got := EventDuration(model.Event{StartAt: start, EndAt: tc.end}); got != tc.want {
			t.Errorf("EventDuration(end=%v) = %q, want %q", tc.end, got, tc.want)
		}
	}
}

func TestOffsetLabel(t *testing.T) {
	cases := map[int]string{0: "UTC", 60: "UTC+1", -300: "UTC-5", 330: "UTC+5:30", 345: "UTC+5:45", -210: "UTC-3:30", 840: "UTC+14"}
	for mins, want := range cases {
		if got := OffsetLabel(mins); got != want {
			t.Errorf("OffsetLabel(%d) = %q, want %q", mins, got, want)
		}
	}
}

func TestFormatEventTime(t *testing.T) {
	start := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	if got := FormatEventTime(start, 60); got != "Thu, 24 Dec 2026, 19:00 UTC+1" {
		t.Errorf("FormatEventTime = %q", got)
	}
	if got := FormatEventTimeShort(start, -300); got != "Thu 24 Dec 13:00 UTC-5" {
		t.Errorf("FormatEventTimeShort = %q", got)
	}
}

func TestOffsetMinutesAt(t *testing.T) {
	loc := time.FixedZone("", 330*60)
	if got := OffsetMinutesAt(time.Now(), loc); got != 330 {
		t.Errorf("OffsetMinutesAt = %d, want 330", got)
	}
}
