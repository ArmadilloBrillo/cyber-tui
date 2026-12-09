package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/model"
)

func TestHTTPGetPost_ParsesEvent(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{
			"postId": "p1",
			"event": map[string]any{
				"title":            "Listening party",
				"location":         "cIRC #music",
				"link":             "https://example.com/party",
				"startAt":          "2026-12-24T19:00:00.000Z",
				"endAt":            "2026-12-24T22:00:00+00:00",
				"utcOffsetMinutes": 60,
			},
		})
	})))
	c.Login("u@example.com", "pass")

	p, err := c.GetPost("p1")
	if err != nil {
		t.Fatalf("GetPost: %v", err)
	}
	if p.Event == nil {
		t.Fatal("Event = nil, want parsed event")
	}
	want := model.Event{
		Title:            "Listening party",
		Location:         "cIRC #music",
		Link:             "https://example.com/party",
		StartAt:          time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC),
		EndAt:            time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC),
		UTCOffsetMinutes: 60,
	}
	if p.Event.Title != want.Title || p.Event.Location != want.Location || p.Event.Link != want.Link ||
		!p.Event.StartAt.Equal(want.StartAt) || !p.Event.EndAt.Equal(want.EndAt) || p.Event.UTCOffsetMinutes != want.UTCOffsetMinutes {
		t.Errorf("Event = %+v, want %+v", *p.Event, want)
	}
}

func TestHTTPGetPost_NoEvent(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	p, err := c.GetPost("p1")
	if err != nil {
		t.Fatalf("GetPost: %v", err)
	}
	if p.Event != nil {
		t.Errorf("Event = %+v, want nil", *p.Event)
	}
}

func TestHTTPCreatePost_SendsEvent(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	ev := &model.Event{
		Title:            "Party",
		StartAt:          time.Date(2026, 12, 24, 19, 0, 0, 0, time.FixedZone("x", 3600)),
		UTCOffsetMinutes: 60,
	}
	if _, err := c.CreatePost("content", "", "", nil, false, false, false, "", nil, ev); err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	got, ok := gotBody["event"].(map[string]any)
	if !ok {
		t.Fatalf("event = %v, want object", gotBody["event"])
	}
	if got["startAt"] != "2026-12-24T18:00:00Z" {
		t.Errorf("startAt = %v, want UTC RFC 3339", got["startAt"])
	}
	if _, present := got["endAt"]; present {
		t.Error("endAt sent for an event with no end")
	}
	if _, present := got["location"]; present {
		t.Error("empty location sent")
	}
	if got["utcOffsetMinutes"] != float64(60) {
		t.Errorf("utcOffsetMinutes = %v, want 60", got["utcOffsetMinutes"])
	}
}

func TestHTTPCreatePost_OmitsEventWhenNil(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	if _, err := c.CreatePost("content", "", "", nil, false, false, false, "", nil, nil); err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if _, present := gotBody["event"]; present {
		t.Errorf("event = %v, want omitted", gotBody["event"])
	}
}

func TestHTTPEditPost_EventStates(t *testing.T) {
	ev := &model.Event{Title: "Party", StartAt: time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)}
	cases := []struct {
		name        string
		event       *model.Event
		touched     bool
		wantPresent bool
		wantNull    bool
	}{
		{"untouched omits event", ev, false, false, false},
		{"set sends object", ev, true, true, false},
		{"removed sends null", nil, true, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody map[string]json.RawMessage
			c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				json.Unmarshal(raw, &gotBody)
				writeOK(t, w, map[string]any{"postId": "p1"})
			})))
			c.Login("u@example.com", "pass")

			if err := c.EditPost("p1", "content", "title", nil, false, false, "", nil, false, tc.event, tc.touched); err != nil {
				t.Fatalf("EditPost: %v", err)
			}
			raw, present := gotBody["event"]
			if present != tc.wantPresent {
				t.Fatalf("event present = %v, want %v", present, tc.wantPresent)
			}
			if present && (string(raw) == "null") != tc.wantNull {
				t.Errorf("event = %s, wantNull = %v", raw, tc.wantNull)
			}
		})
	}
}

func TestHTTPCreateGuildPost_SendsEvent(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	ev := &model.Event{Title: "Raid night", StartAt: time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)}
	p, err := c.CreateGuildPost("g", "content", "", "", nil, ev)
	if err != nil {
		t.Fatalf("CreateGuildPost: %v", err)
	}
	if _, ok := gotBody["event"].(map[string]any); !ok {
		t.Errorf("event = %v, want object", gotBody["event"])
	}
	if p.Event != ev {
		t.Error("returned post should carry the event")
	}
}

func TestHTTPAttendance_MethodsAndParsing(t *testing.T) {
	cases := []struct {
		name   string
		method string
		call   func(c *api.HTTPClient) (model.Attendance, error)
	}{
		{"status", "GET", func(c *api.HTTPClient) (model.Attendance, error) { return c.GetAttendance("p1") }},
		{"attend", "POST", func(c *api.HTTPClient) (model.Attendance, error) { return c.Attend("p1") }},
		{"unattend", "DELETE", func(c *api.HTTPClient) (model.Attendance, error) { return c.Unattend("p1") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotPath string
			c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				writeOK(t, w, map[string]any{"postId": "p1", "attending": true, "attendeesCount": 12, "open": true})
			})))
			c.Login("u@example.com", "pass")

			a, err := tc.call(c)
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			if gotMethod != tc.method || gotPath != "/v1/posts/p1/attend" {
				t.Errorf("request = %s %s, want %s /v1/posts/p1/attend", gotMethod, gotPath, tc.method)
			}
			want := model.Attendance{PostID: "p1", Attending: true, AttendeesCount: 12, Open: true}
			if a != want {
				t.Errorf("attendance = %+v, want %+v", a, want)
			}
		})
	}
}

func TestHTTPGetAttendees_ParsesPage(t *testing.T) {
	var gotQuery string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"userId":"u1","username":"someone","createdAt":"2026-12-05T12:00:00.000Z"}],"cursor":"u1"}`))
	})))
	c.Login("u@example.com", "pass")

	list, cursor, err := c.GetAttendees("p1", "u0")
	if err != nil {
		t.Fatalf("GetAttendees: %v", err)
	}
	if gotQuery != "limit=50&cursor=u0" {
		t.Errorf("query = %q, want limit=50&cursor=u0", gotQuery)
	}
	if len(list) != 1 || list[0].Username != "someone" || list[0].UserID != "u1" || list[0].CreatedAt.IsZero() {
		t.Errorf("attendees = %+v", list)
	}
	if cursor != "u1" {
		t.Errorf("cursor = %q, want u1", cursor)
	}
}

func TestHTTPGetNotifications_ParsesEventMetadata(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"n1","type":"event_rescheduled","metadata":{"eventTitle":"Party","eventStartAt":1798138800000,"postSlug":"party","authorUsername":"molly"}}],"cursor":null}`))
	})))
	c.Login("u@example.com", "pass")

	list, _, err := c.GetNotifications("", false, nil)
	if err != nil {
		t.Fatalf("GetNotifications: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("len = %d, want 1", len(list))
	}
	n := list[0]
	if n.EventTitle != "Party" || !n.EventStartAt.Equal(time.UnixMilli(1798138800000)) || n.PostSlug != "party" {
		t.Errorf("notification = %+v", n)
	}
}
