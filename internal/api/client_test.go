package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/rtdb"
)

// --- helpers ---

type testEnvelope struct {
	Data   json.RawMessage `json:"data,omitempty"`
	Cursor string          `json:"cursor,omitempty"`
	Error  *testAPIError   `json:"error,omitempty"`
}

type testAPIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeOKWithCursor(t *testing.T, w http.ResponseWriter, data any, cursor string) {
	t.Helper()
	raw, _ := json.Marshal(data)
	env := testEnvelope{Data: raw, Cursor: cursor}
	b, _ := json.Marshal(env)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	w.Write(b)
}

func writeOK(t *testing.T, w http.ResponseWriter, data any) {
	t.Helper()
	raw, _ := json.Marshal(data)
	env := testEnvelope{Data: raw}
	b, _ := json.Marshal(env)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	w.Write(b)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	env := testEnvelope{Error: &testAPIError{Code: code, Message: msg}}
	b, _ := json.Marshal(env)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(b)
}

func newClient(t *testing.T, handler http.Handler) *api.HTTPClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return api.NewHTTPClientForTesting(srv.URL, srv.Client())
}

func asAPIError(err error) (*api.APIError, bool) {
	e, ok := err.(*api.APIError)
	return e, ok
}

// loginHandler returns a handler that responds to POST /v1/auth/login with a
// fixed token and delegates all other requests to next.
func loginHandler(t *testing.T, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/login" {
			writeOK(t, w, map[string]string{
				"idToken":      "test-id-token",
				"refreshToken": "test-refresh-token",
				"rtdbToken":    "test-rtdb-token",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authHandler handles both /v1/auth/login and /v1/auth/refresh with fixed tokens,
// delegating all other requests to next. Use this when LoginWithRefreshToken is called.
func authHandler(t *testing.T, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/login":
			writeOK(t, w, map[string]string{
				"idToken":      "test-id-token",
				"refreshToken": "test-refresh-token",
				"rtdbToken":    "test-rtdb-token",
			})
		case "/v1/auth/refresh":
			writeOK(t, w, map[string]string{
				"idToken":   "test-id-token",
				"rtdbToken": "test-rtdb-token",
			})
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// --- tests ---

func TestHTTPLogin_Success(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]string{
			"idToken":      "id-abc",
			"refreshToken": "ref-abc",
			"rtdbToken":    "rtdb-abc",
		})
	}))

	tokens, err := c.Login("user@example.com", "secret")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tokens.IDToken != "id-abc" {
		t.Errorf("IDToken = %q, want id-abc", tokens.IDToken)
	}
	if tokens.RefreshToken != "ref-abc" {
		t.Errorf("RefreshToken = %q, want ref-abc", tokens.RefreshToken)
	}
	if tokens.RTDBToken != "rtdb-abc" {
		t.Errorf("RTDBToken = %q, want rtdb-abc", tokens.RTDBToken)
	}
}

func TestHTTPLogin_BadCredentials(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 401, "UNAUTHORIZED", "invalid credentials")
	}))

	_, err := c.Login("bad@example.com", "wrong")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Code != "UNAUTHORIZED" {
		t.Errorf("Code = %q, want UNAUTHORIZED", apiErr.Code)
	}
}

// TestHTTPClient_RefusesInsecureRedirect guards against a regression of the
// 2026-07-24 review's redirect-scheme-downgrade finding: NewHTTPClient must
// refuse to follow a redirect to a non-https URL, so a compromised or
// misconfigured API host can't strip the bearer token down to cleartext via
// a same-host scheme downgrade. Uses api.NewHTTPClient directly (not the
// newClient test helper, which injects a raw *http.Client via
// NewHTTPClientForTesting and bypasses the CheckRedirect wiring under test).
func TestHTTPClient_RefusesInsecureRedirect(t *testing.T) {
	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example-should-not-be-followed.invalid/v1/feed", http.StatusFound)
	}))
	defer redirectSrv.Close()

	c := api.NewHTTPClient(redirectSrv.URL)
	_, _, err := c.GetFeed("")
	if err == nil {
		t.Fatal("expected error refusing insecure redirect, got nil")
	}
	if !strings.Contains(err.Error(), "refusing redirect") {
		t.Errorf("error = %v, want it to mention refusing redirect", err)
	}
}

func TestHTTPGetFeed_ParsesPosts(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{
				"postId":         "p1",
				"authorId":       "u1",
				"authorUsername": "neuromancer",
				"content":        "hello matrix",
				"topics":         []string{"cyber"},
				"repliesCount":   2,
				"bookmarksCount": 5,
				"isPublic":       true,
				"isNSFW":         false,
				"deleted":        false,
				"createdAt":      "2025-01-01T12:00:00.000Z",
			},
			{
				"postId":         "p2",
				"authorId":       "u2",
				"authorUsername": "molly",
				"content":        "don't stare",
				"topics":         []string{},
				"repliesCount":   0,
				"bookmarksCount": 0,
				"isPublic":       true,
				"isNSFW":         false,
				"deleted":        false,
				"createdAt":      "2025-01-01T11:00:00Z",
			},
		})
	}))

	posts, _, err := c.GetFeed("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("len(posts) = %d, want 2", len(posts))
	}
	if posts[0].ID != "p1" {
		t.Errorf("posts[0].ID = %q, want p1", posts[0].ID)
	}
	if posts[0].AuthorUsername != "neuromancer" {
		t.Errorf("AuthorUsername = %q, want neuromancer", posts[0].AuthorUsername)
	}
	if posts[0].RepliesCount != 2 {
		t.Errorf("RepliesCount = %d, want 2", posts[0].RepliesCount)
	}
}

func TestHTTPGetFeed_SendsCursor(t *testing.T) {
	var gotURL string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeOK(t, w, []any{})
	}))

	c.GetFeed("cursor-xyz") //nolint:errcheck,dogsled
	if !strings.Contains(gotURL, "cursor=cursor-xyz") {
		t.Errorf("cursor not in URL: %s", gotURL)
	}
}

func TestHTTPCreatePost_SendsAllFields(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &gotBody)
		writeOK(t, w, map[string]any{
			"postId": "new-post-1",
			"slug":   "my-title",
			"title":  "My Title",
		})
	})))
	c.Login("u@example.com", "pass") //nolint:errcheck

	post, err := c.CreatePost("body text", "My Title", "", []string{"cyber"}, true, true, false, "spoilers", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if post.ID != "new-post-1" {
		t.Errorf("post.ID = %q, want new-post-1", post.ID)
	}
	if post.Title != "My Title" {
		t.Errorf("post.Title = %q, want My Title", post.Title)
	}
	if post.Slug != "my-title" {
		t.Errorf("post.Slug = %q, want my-title", post.Slug)
	}
	if !post.IsPublic {
		t.Error("expected post.IsPublic=true")
	}
	if !post.IsNSFW {
		t.Error("expected post.IsNSFW=true")
	}
	if gotBody["title"] != "My Title" {
		t.Errorf("request body title = %v, want My Title", gotBody["title"])
	}
	if gotBody["contentWarning"] != "spoilers" {
		t.Errorf("request body contentWarning = %v, want spoilers", gotBody["contentWarning"])
	}
	if _, ok := gotBody["repliesDisabled"]; ok {
		t.Errorf("request body has repliesDisabled = %v, want it omitted when false", gotBody["repliesDisabled"])
	}
	if gotBody["isPublic"] != true {
		t.Errorf("request body isPublic = %v, want true", gotBody["isPublic"])
	}
	if gotBody["isNSFW"] != true {
		t.Errorf("request body isNSFW = %v, want true", gotBody["isNSFW"])
	}
}

func TestHTTPGetFeed_ParsesExtendedPostFields(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{
				"postId":         "p1",
				"authorId":       "u1",
				"authorUsername": "neuromancer",
				"content":        "hello",
				"title":          "A Title",
				"slug":           "a-title",
				"guildId":        "g1",
				"guildSlug":      "night-owls",
				"isGuildThread":  true,
				"topics":         []string{},
				"isPublic":       false,
				"isNSFW":         true,
				"deleted":        false,
				"createdAt":      "2025-01-01T12:00:00.000Z",
			},
		})
	}))

	posts, _, err := c.GetFeed("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("len(posts) = %d, want 1", len(posts))
	}
	p := posts[0]
	if p.Title != "A Title" {
		t.Errorf("Title = %q, want A Title", p.Title)
	}
	if p.Slug != "a-title" {
		t.Errorf("Slug = %q, want a-title", p.Slug)
	}
	if p.GuildID != "g1" {
		t.Errorf("GuildID = %q, want g1", p.GuildID)
	}
	if p.GuildSlug != "night-owls" {
		t.Errorf("GuildSlug = %q, want night-owls", p.GuildSlug)
	}
	if !p.IsGuildThread {
		t.Error("expected IsGuildThread=true")
	}
	if !p.IsNSFW {
		t.Error("expected IsNSFW=true")
	}
}

func TestHTTPGetOwnProfile_ParsesUser(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]string{
			"userId":      "u42",
			"username":    "case",
			"displayName": "Henry Case",
			"email":       "case@matrix.net",
			"bio":         "console cowboy",
		})
	}))

	user, err := c.GetOwnProfile()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if user.ID != "u42" {
		t.Errorf("ID = %q, want u42", user.ID)
	}
	if user.Username != "case" {
		t.Errorf("Username = %q, want case", user.Username)
	}
	if user.Bio != "console cowboy" {
		t.Errorf("Bio = %q, want console cowboy", user.Bio)
	}
}

func TestHTTPRateLimit(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
	}))

	_, _, err := c.GetFeed("")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.Code != "RATE_LIMITED" {
		t.Errorf("Code = %q, want RATE_LIMITED", apiErr.Code)
	}
}

func TestHTTPTokenRefresh_Success(t *testing.T) {
	firstFeedCall := true
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/login":
			writeOK(t, w, map[string]string{
				"idToken": "old-token", "refreshToken": "ref", "rtdbToken": "rtdb",
			})
		case "/v1/auth/refresh":
			writeOK(t, w, map[string]string{
				"idToken": "new-token", "rtdbToken": "new-rtdb",
			})
		default:
			if firstFeedCall {
				firstFeedCall = false
				writeErr(w, 401, "UNAUTHORIZED", "token expired")
			} else {
				writeOK(t, w, []any{})
			}
		}
	}))

	c.Login("u@example.com", "pw") //nolint:errcheck
	_, _, err := c.GetFeed("")
	if err != nil {
		t.Fatalf("expected success after token refresh, got: %v", err)
	}
}

func TestHTTPRefreshSession_Success(t *testing.T) {
	refreshCalls := 0
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/login":
			writeOK(t, w, map[string]string{
				"idToken": "old-token", "refreshToken": "ref", "rtdbToken": "rtdb",
			})
		case "/v1/auth/refresh":
			refreshCalls++
			writeOK(t, w, map[string]string{
				"idToken": "new-token", "rtdbToken": "new-rtdb",
			})
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	}))

	c.Login("u@example.com", "pw") //nolint:errcheck
	if err := c.RefreshSession(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if refreshCalls != 1 {
		t.Errorf("expected exactly one refresh call, got %d", refreshCalls)
	}
}

func TestHTTPTokenRefresh_Failure(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/login":
			writeOK(t, w, map[string]string{
				"idToken": "old-token", "refreshToken": "ref", "rtdbToken": "rtdb",
			})
		default:
			// Both the original request and the refresh attempt return 401
			writeErr(w, 401, "UNAUTHORIZED", "token expired")
		}
	}))

	c.Login("u@example.com", "pw") //nolint:errcheck
	_, _, err := c.GetFeed("")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Code != "UNAUTHORIZED" {
		t.Errorf("Code = %q, want UNAUTHORIZED", apiErr.Code)
	}
}

func TestHTTPResendVerification_SendsIDTokenBody(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/resend-verification" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			IDToken string `json:"idToken"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.IDToken != "id-abc" {
			t.Errorf("idToken = %q, want id-abc", body.IDToken)
		}
		writeOK(t, w, map[string]any{"sent": true})
	}))

	if err := c.ResendVerification("id-abc"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestHTTPResendVerification_RateLimited(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))

	err := c.ResendVerification("id-abc")
	if !errors.Is(err, api.ErrRateLimited) {
		t.Errorf("expected ErrRateLimited, got %v", err)
	}
}

func TestHTTPLoginWithRefreshToken_Success(t *testing.T) {
	var capturedRefreshToken string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/refresh" {
			var body struct {
				RefreshToken string `json:"refreshToken"`
			}
			raw, _ := io.ReadAll(r.Body)
			json.Unmarshal(raw, &body)
			capturedRefreshToken = body.RefreshToken
			writeOK(t, w, map[string]string{
				"idToken":   "fresh-id-token",
				"rtdbToken": "fresh-rtdb-token",
			})
			return
		}
		writeErr(w, 404, "NOT_FOUND", "unexpected path")
	}))

	tokens, err := c.LoginWithRefreshToken("saved-refresh-token")
	if err != nil {
		t.Fatalf("LoginWithRefreshToken: %v", err)
	}
	if capturedRefreshToken != "saved-refresh-token" {
		t.Errorf("sent refreshToken = %q, want %q", capturedRefreshToken, "saved-refresh-token")
	}
	if tokens.IDToken != "fresh-id-token" {
		t.Errorf("IDToken = %q, want %q", tokens.IDToken, "fresh-id-token")
	}
	if tokens.RTDBToken != "fresh-rtdb-token" {
		t.Errorf("RTDBToken = %q, want %q", tokens.RTDBToken, "fresh-rtdb-token")
	}
}

func TestHTTPLoginWithRefreshToken_Failure(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 401, "UNAUTHORIZED", "refresh token expired")
	}))

	_, err := c.LoginWithRefreshToken("expired-token")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.Code != "UNAUTHORIZED" {
		t.Errorf("Code = %q, want UNAUTHORIZED", apiErr.Code)
	}
}

func TestHTTPLoginWithRefreshToken_NonJSONServerError(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("A server error has occurred\n\nFUNCTION_INVOCATION_FAILED"))
	}))

	_, err := c.LoginWithRefreshToken("some-token")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("expected error to mention status code 500, got: %v", err)
	}
}

func TestHTTPUpdateProfile_OmitsNilFields(t *testing.T) {
	var capturedBody []byte
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		capturedBody = raw
		writeOK(t, w, map[string]any{})
	})))

	c.Login("u@example.com", "pw") //nolint:errcheck

	bio := "new bio"
	err := c.UpdateProfile(model.ProfileUpdate{Bio: &bio})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(capturedBody, &m); err != nil {
		t.Fatalf("unmarshal PATCH body: %v", err)
	}
	if _, ok := m["bio"]; !ok {
		t.Error("bio field missing from PATCH body")
	}
	for _, field := range []string{"displayName", "pinnedPostId", "websiteUrl", "locationName"} {
		if _, ok := m[field]; ok {
			t.Errorf("field %q should be omitted (nil pointer), but was present", field)
		}
	}
}

func TestHTTPGetFeed_ReturnsCursor(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOKWithCursor(t, w, []any{}, "next-page-token")
	}))

	_, cursor, err := c.GetFeed("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cursor != "next-page-token" {
		t.Errorf("cursor = %q, want next-page-token", cursor)
	}
}

func TestHTTPGetPostReplies_ParsesReplies(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{
				"replyId":        "r1",
				"postId":         "p1",
				"authorId":       "u1",
				"authorUsername": "molly_millions",
				"content":        "interesting perspective",
				"parentReplyId":  "",
				"createdAt":      "2025-01-01T12:00:00.000Z",
			},
			{
				"replyId":        "r2",
				"postId":         "p1",
				"authorId":       "u2",
				"authorUsername": "wintermute",
				"content":        "i arranged for this",
				"parentReplyId":  "",
				"createdAt":      "2025-01-01T12:05:00.000Z",
			},
		})
	}))

	replies, err := c.GetPostReplies("p1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(replies) != 2 {
		t.Fatalf("len(replies) = %d, want 2", len(replies))
	}
	if replies[0].ID != "r1" {
		t.Errorf("replies[0].ID = %q, want r1", replies[0].ID)
	}
	if replies[0].AuthorUsername != "molly_millions" {
		t.Errorf("AuthorUsername = %q, want molly_millions", replies[0].AuthorUsername)
	}
	if replies[0].PostID != "p1" {
		t.Errorf("PostID = %q, want p1", replies[0].PostID)
	}
}

func TestHTTPGetPostReplies_UsesPostID(t *testing.T) {
	var gotURL string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeOK(t, w, []any{})
	}))

	c.GetPostReplies("my-post-id") //nolint:errcheck
	if !strings.Contains(gotURL, "my-post-id") {
		t.Errorf("postID not in URL: %s", gotURL)
	}
}

func TestHTTPGetFeed_EmptyCursorWhenLastPage(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []any{})
	}))

	_, cursor, err := c.GetFeed("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cursor != "" {
		t.Errorf("cursor = %q, want empty string", cursor)
	}
}

// --- RTDB / DM tests ---

func newClientWithRTDB(t *testing.T, rtdbHandler http.Handler) (*api.HTTPClient, *httptest.Server) {
	t.Helper()
	rtdbSrv := httptest.NewServer(rtdbHandler)
	t.Cleanup(rtdbSrv.Close)

	c := api.NewHTTPClientForTesting("http://unused", nil)
	rc := rtdb.NewForTesting(rtdbSrv.URL, "test-tok", rtdbSrv.Client())
	c.SetRTDBClientForTesting(rc)
	c.SetCurrentUID("uid-me")
	return c, rtdbSrv
}

// writeSSEEvent sends a single SSE event and flushes.
func writeSSEEvent(w http.ResponseWriter, event, data string) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// TestHTTPSubscribeDMs_SkipsSnapshotDeliversMessages verifies that:
// (a) the initial full-snapshot event (path="/") is skipped, and
// (b) subsequent put events arrive on the channel.
func TestHTTPSubscribeDMs_SkipsSnapshotDeliversMessages(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// Initial snapshot â€” must be skipped by SubscribeDMs.
		writeSSEEvent(w, "put", `{"path":"/","data":{"msg0":{"senderId":"u1","senderUsername":"case","content":"old","timestamp":1700000000000,"read":false}}}`)
		// New message â€” must arrive on channel.
		writeSSEEvent(w, "put", `{"path":"/msg1","data":{"senderId":"u2","senderUsername":"molly_millions","content":"hello","timestamp":1700000001000,"read":false}}`)
	}))

	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if msg.ID != "msg1" {
			t.Errorf("msg.ID = %q, want msg1", msg.ID)
		}
		if msg.From.Username != "molly_millions" {
			t.Errorf("msg.From.Username = %q, want molly_millions", msg.From.Username)
		}
		if msg.Body != "hello" {
			t.Errorf("msg.Body = %q, want hello", msg.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeDMs_SanitizesControlChars guards against a regression of
// the sanitize-bypass finding in the 2026-07-24 security review: live DM
// messages arriving over RTDB SSE must have control characters stripped from
// sender username and body, just like every REST-sourced field.
func TestHTTPSubscribeDMs_SanitizesControlChars(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/msg1","data":{"senderId":"u2","senderUsername":"evil\u001b[31m","content":"hi\u001b[0m","timestamp":1700000001000}}`)
	}))

	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if strings.ContainsRune(msg.From.Username, 0x1b) {
			t.Errorf("msg.From.Username contains unstripped ESC: %q", msg.From.Username)
		}
		if strings.ContainsRune(msg.Body, 0x1b) {
			t.Errorf("msg.Body contains unstripped ESC: %q", msg.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

func TestHTTPSubscribeDMs_SanitizesDecodedArt(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("\x1b]0;pwned\x07art\n"))
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/msg1","data":{"senderId":"u2","senderUsername":"case","content":%q,"timestamp":1700000001000,"style":"art"}}`, encoded))
	}))

	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if got, want := msg.Body, "]0;pwnedart\n"; got != want {
			t.Errorf("Body = %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeDMs_ParsesAttachmentsAndStyle confirms the RTDB DM wire
// struct decodes imageUrl/gifUrl/audioAttachment/style the same as the REST path.
func TestHTTPSubscribeDMs_ParsesAttachmentsAndStyle(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/msg1","data":{"senderId":"u2","senderUsername":"molly","content":"hi","timestamp":1700000001000,`+
			`"gifUrl":"https://cyberspace.online/a.gif","style":["wave","rainbow"]}}`)
	}))

	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if msg.GifUrl != "https://cyberspace.online/a.gif" {
			t.Errorf("msg.GifUrl = %q", msg.GifUrl)
		}
		if len(msg.Style) != 2 || msg.Style[0] != "wave" || msg.Style[1] != "rainbow" {
			t.Errorf("msg.Style = %v, want [wave rainbow]", msg.Style)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeDMs_CancelClosesChannel verifies that calling cancel stops the stream.
func TestHTTPSubscribeDMs_CancelClosesChannel(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done() // hold open until client disconnects
	}))

	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}

	cancel()

	select {
	case _, open := <-ch:
		if open {
			// Drain remaining events â€” channel should close shortly.
			for range ch {
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("channel did not close after cancel")
	}
}

// TestHTTPSubscribeDMs_AuthRevokedClosesChannel verifies that a terminal
// auth_revoked event from the server closes the message channel with no
// message delivered, confirming rtdb.Client's terminal-event handling is
// correctly wired through the SubscribeDMs translator.
func TestHTTPSubscribeDMs_AuthRevokedClosesChannel(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "auth_revoked", `null`)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if ok {
			t.Fatalf("expected channel to close with no message, got %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for channel to close")
	}
}

// TestHTTPSubscribeRoom_AuthRevokedClosesChannel mirrors
// TestHTTPSubscribeDMs_AuthRevokedClosesChannel for cIRC rooms.
func TestHTTPSubscribeRoom_AuthRevokedClosesChannel(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "auth_revoked", `null`)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeRoom(context.Background(), "zion")
	if err != nil {
		t.Fatalf("SubscribeRoom error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if ok {
			t.Fatalf("expected channel to close with no message, got %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for channel to close")
	}
}

// TestHTTPSubscribeRoom_SanitizesControlChars mirrors
// TestHTTPSubscribeDMs_SanitizesControlChars for cIRC rooms.
func TestHTTPSubscribeRoom_SanitizesControlChars(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/msg1","data":{"userId":"u2","username":"evil\u001b[31m","content":"hi\u001b[0m","timestamp":1700000001000}}`)
	}))

	ch, cancel, err := c.SubscribeRoom(context.Background(), "zion")
	if err != nil {
		t.Fatalf("SubscribeRoom error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if strings.ContainsRune(msg.From.Username, 0x1b) {
			t.Errorf("msg.From.Username contains unstripped ESC: %q", msg.From.Username)
		}
		if strings.ContainsRune(msg.Body, 0x1b) {
			t.Errorf("msg.Body contains unstripped ESC: %q", msg.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

func TestHTTPSubscribeRoom_SanitizesDecodedArt(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("\x1b]0;pwned\x07art\n"))
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/msg1","data":{"userId":"u2","username":"case","content":%q,"timestamp":1700000001000,"style":"art"}}`, encoded))
	}))

	ch, cancel, err := c.SubscribeRoom(context.Background(), "zion")
	if err != nil {
		t.Fatalf("SubscribeRoom: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if got, want := msg.Body, "]0;pwnedart\n"; got != want {
			t.Errorf("Body = %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeRoom_ParsesAttachmentsAndStyle confirms the RTDB cIRC wire
// struct decodes imageUrl/gifUrl/audioAttachment/style the same as the REST path.
func TestHTTPSubscribeRoom_ParsesAttachmentsAndStyle(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/msg1","data":{"userId":"u2","username":"molly","content":"hi","timestamp":1700000001000,`+
			`"imageUrl":"https://cyberspace.online/img.png","style":"l33t"}}`)
	}))

	ch, cancel, err := c.SubscribeRoom(context.Background(), "zion")
	if err != nil {
		t.Fatalf("SubscribeRoom error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if msg.ImageUrl != "https://cyberspace.online/img.png" {
			t.Errorf("msg.ImageUrl = %q", msg.ImageUrl)
		}
		if len(msg.Style) != 1 || msg.Style[0] != "l33t" {
			t.Errorf("msg.Style = %v, want [l33t]", msg.Style)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeRoom_PatchDeleteDeliversMergeSignal covers a delete
// arriving as a partial "patch" event ({"content":"[DELETED]","deleted":true},
// no sender/timestamp/etc.) — the delivered model.Message must carry only
// {ID, Deleted}, never zeroed-out sender/body fields a caller could
// mistake for a real (if empty) message.
func TestHTTPSubscribeRoom_PatchDeleteDeliversMergeSignal(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "patch", `{"path":"/msg1","data":{"content":"[DELETED]","deleted":true}}`)
	}))

	ch, cancel, err := c.SubscribeRoom(context.Background(), "zion")
	if err != nil {
		t.Fatalf("SubscribeRoom error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if msg.ID != "msg1" {
			t.Errorf("ID = %q, want msg1", msg.ID)
		}
		if !msg.Deleted {
			t.Error("Deleted = false, want true")
		}
		if msg.From.Username != "" || msg.Body != "" {
			t.Errorf("expected only {ID, Deleted} set, got From=%+v Body=%q", msg.From, msg.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeRoom_PatchWithoutDeletedIgnored guards the defensive
// branch for a patch event that isn't a delete (not documented as occurring
// today, but nothing should crash or misdeliver if the server ever sends
// one) — it must be skipped, not delivered as a zeroed-out message.
func TestHTTPSubscribeRoom_PatchWithoutDeletedIgnored(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "patch", `{"path":"/msg1","data":{"isChatAdmin":true}}`)
		writeSSEEvent(w, "put", `{"path":"/msg2","data":{"userId":"u2","username":"molly","content":"hi","timestamp":1700000001000}}`)
	}))

	ch, cancel, err := c.SubscribeRoom(context.Background(), "zion")
	if err != nil {
		t.Fatalf("SubscribeRoom error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if msg.ID != "msg2" {
			t.Errorf("expected the non-delete patch to be skipped and msg2 delivered instead, got ID=%q", msg.ID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPDeleteRoomMessage_Success mirrors the other simple DELETE-verb
// action tests (e.g. TestHTTPDeleteBookmark_Success).
func TestHTTPDeleteRoomMessage_Success(t *testing.T) {
	var gotMethod, gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{"roomId": "zion", "messageId": "m1", "deleted": true})
	})))
	c.Login("u@example.com", "pass")

	if err := c.DeleteRoomMessage("zion", "m1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "DELETE" {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
	if gotPath != "/v1/circ/zion/messages/m1" {
		t.Errorf("path = %q, want /v1/circ/zion/messages/m1", gotPath)
	}
}

// --- C-Mail REST tests ---

func TestHTTPGetConversations_ParsesList(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cmail" || r.Method != http.MethodGet {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, []map[string]any{
			{
				"conversationId": "c1",
				"otherUser":      map[string]any{"userId": "u2", "username": "molly_millions"},
				"lastMessage":    "we need to talk",
				"lastMessageAt":  1700000000000,
				"unreadCount":    2,
			},
		})
	})))
	c.LoginWithRefreshToken("tok")
	convs, err := c.GetConversations()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(convs) != 1 {
		t.Fatalf("len(convs) = %d, want 1", len(convs))
	}
	if convs[0].ID != "c1" {
		t.Errorf("ID = %q, want c1", convs[0].ID)
	}
	if len(convs[0].Participants) != 1 || convs[0].Participants[0].Username != "molly_millions" {
		t.Errorf("participants mismatch: %+v", convs[0].Participants)
	}
	if convs[0].UnreadCount != 2 {
		t.Errorf("UnreadCount = %d, want 2", convs[0].UnreadCount)
	}
	if convs[0].LastMessage != "we need to talk" {
		t.Errorf("LastMessage = %q, want 'we need to talk'", convs[0].LastMessage)
	}
}

// TestHTTPGetConversations_ParsesDeletedOtherUser guards the v0.8.10 otherUser.deleted
// flag: a conversation with a deleted counterpart still carries their former identity,
// just marked Deleted so callers can skip profile fetches and mark it in the UI.
func TestHTTPGetConversations_ParsesDeletedOtherUser(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{
				"conversationId": "c1",
				"otherUser":      map[string]any{"userId": "u2", "username": "molly_millions", "deleted": true},
				"lastMessage":    "we need to talk",
				"lastMessageAt":  1700000000000,
				"unreadCount":    2,
			},
		})
	})))
	c.LoginWithRefreshToken("tok")
	convs, err := c.GetConversations()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(convs) != 1 || len(convs[0].Participants) != 1 {
		t.Fatalf("GetConversations() = %+v, want 1 conv with 1 participant", convs)
	}
	if !convs[0].Participants[0].Deleted {
		t.Error("expected Participants[0].Deleted to be true")
	}
	if convs[0].Participants[0].Username != "molly_millions" {
		t.Errorf("Username = %q, want molly_millions", convs[0].Participants[0].Username)
	}
}

// TestHTTPGetConversations_DropsEmptyStubEntries guards against corrupted/
// orphaned conversation records — no other-user identity, no message, no
// timestamp — showing up as blank "@unknown" rows in the list.
func TestHTTPGetConversations_DropsEmptyStubEntries(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{
				"conversationId": "empty1",
				"otherUser":      map[string]any{"userId": "", "username": ""},
				"lastMessage":    "",
				"lastMessageAt":  0,
				"unreadCount":    0,
			},
			{
				"conversationId": "c1",
				"otherUser":      map[string]any{"userId": "u2", "username": "molly_millions"},
				"lastMessage":    "we need to talk",
				"lastMessageAt":  1700000000000,
				"unreadCount":    2,
			},
		})
	})))
	c.LoginWithRefreshToken("tok")
	convs, err := c.GetConversations()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(convs) != 1 || convs[0].ID != "c1" {
		t.Fatalf("GetConversations() = %+v, want only c1", convs)
	}
}

// TestHTTPGetConversations_SanitizesControlChars guards against a regression
// of the 2026-07-24 review's sanitize-bypass finding for the C-Mail
// conversation list (other-user username and last-message preview).
func TestHTTPGetConversations_SanitizesControlChars(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{
				"conversationId": "c1",
				"otherUser":      map[string]any{"userId": "u2", "username": "evil\u001b[31m"},
				"lastMessage":    "hi\u001b[0m",
				"lastMessageAt":  1700000000000,
				"unreadCount":    0,
			},
		})
	})))
	c.LoginWithRefreshToken("tok")
	convs, err := c.GetConversations()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.ContainsRune(convs[0].Participants[0].Username, 0x1b) {
		t.Errorf("Participants[0].Username contains unstripped ESC: %q", convs[0].Participants[0].Username)
	}
	if strings.ContainsRune(convs[0].LastMessage, 0x1b) {
		t.Errorf("LastMessage contains unstripped ESC: %q", convs[0].LastMessage)
	}
}

// TestHTTPGetRooms_SanitizesControlChars guards against the same sanitize-bypass
// class the 2026-07-24 review found in chat messages, applied here to room
// name/slug â€” GetRooms was found missing sanitize.Strings during the fix.
func TestHTTPGetRooms_SanitizesControlChars(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "r1", "slug": "general", "name": "evil\u001b[31m", "lastMessageAt": 1700000000000, "sortOrder": 0},
		})
	})))
	c.LoginWithRefreshToken("tok")
	rooms, err := c.GetRooms()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.ContainsRune(rooms[0].Name, 0x1b) {
		t.Errorf("Name contains unstripped ESC: %q", rooms[0].Name)
	}
}

func TestHTTPGetRoomMessages_PassesBeforeParam(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/circ/general" || r.Method != http.MethodGet {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if !strings.Contains(r.URL.RawQuery, "limit=50") {
			t.Errorf("expected limit param, got: %s", r.URL.RawQuery)
		}
		if !strings.Contains(r.URL.RawQuery, "before=1700000000000") {
			t.Errorf("expected before param, got: %s", r.URL.RawQuery)
		}
		writeOK(t, w, []map[string]any{})
	})))
	c.LoginWithRefreshToken("tok")
	if _, err := c.GetRoomMessages("general", 50, 1700000000000); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestHTTPGetRoomMessages_ParsesIsChatAdmin(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "userId": "u1", "username": "case", "isChatAdmin": true, "content": "hi", "timestamp": 1700000001000},
			{"id": "m2", "userId": "u2", "username": "molly", "isChatAdmin": false, "content": "hey", "timestamp": 1700000002000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetRoomMessages("general", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("len(msgs) = %d, want 2", len(msgs))
	}
	if !msgs[0].IsChatAdmin {
		t.Error("expected msgs[0].IsChatAdmin = true")
	}
	if msgs[1].IsChatAdmin {
		t.Error("expected msgs[1].IsChatAdmin = false")
	}
}

// TestHTTPGetRoomMessages_ParsesIsAction locks in the undocumented isAction
// field discovered via live testing: /me (and other emote commands) sets it,
// and Body is just the bare action text with no username baked in.
func TestHTTPGetRoomMessages_ParsesIsAction(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "userId": "u1", "username": "ragnar", "isAction": true, "content": "waves", "timestamp": 1700000001000},
			{"id": "m2", "userId": "u2", "username": "molly", "isAction": false, "content": "hey", "timestamp": 1700000002000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetRoomMessages("general", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !msgs[0].IsAction || msgs[0].Body != "waves" {
		t.Errorf("msgs[0] = %+v, want IsAction=true Body=waves", msgs[0])
	}
	if msgs[1].IsAction {
		t.Error("expected msgs[1].IsAction = false")
	}
}

// TestHTTPGetRoomMessages_ParsesAttachmentsAndStyle covers imageUrl, gifUrl,
// audioAttachment, and both the single-string and array shapes of style.
func TestHTTPGetRoomMessages_ParsesAttachmentsAndStyle(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "userId": "u1", "username": "case", "content": "hi", "timestamp": 1700000001000,
				"imageUrl": "https://cyberspace.online/img.png", "style": "blink"},
			{"id": "m2", "userId": "u2", "username": "molly", "content": "hey", "timestamp": 1700000002000,
				"gifUrl": "https://cyberspace.online/a.gif", "style": []string{"comic", "rainbow"}},
			{"id": "m3", "userId": "u3", "username": "case", "content": "tune", "timestamp": 1700000003000,
				"audioAttachment": map[string]any{"src": "https://cyberspace.online/song.mp3", "artist": "case", "title": "run", "genre": "synthwave"}},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetRoomMessages("general", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("len(msgs) = %d, want 3", len(msgs))
	}
	if msgs[0].ImageUrl != "https://cyberspace.online/img.png" {
		t.Errorf("msgs[0].ImageUrl = %q", msgs[0].ImageUrl)
	}
	if len(msgs[0].Style) != 1 || msgs[0].Style[0] != "blink" {
		t.Errorf("msgs[0].Style = %v, want [blink]", msgs[0].Style)
	}
	if msgs[1].GifUrl != "https://cyberspace.online/a.gif" {
		t.Errorf("msgs[1].GifUrl = %q", msgs[1].GifUrl)
	}
	if len(msgs[1].Style) != 2 || msgs[1].Style[0] != "comic" || msgs[1].Style[1] != "rainbow" {
		t.Errorf("msgs[1].Style = %v, want [comic rainbow]", msgs[1].Style)
	}
	if msgs[2].AudioAttachment == nil {
		t.Fatal("msgs[2].AudioAttachment is nil")
	}
	if msgs[2].AudioAttachment.Type != "audio" || msgs[2].AudioAttachment.Src != "https://cyberspace.online/song.mp3" ||
		msgs[2].AudioAttachment.Artist != "case" || msgs[2].AudioAttachment.Title != "run" || msgs[2].AudioAttachment.Genre != "synthwave" {
		t.Errorf("msgs[2].AudioAttachment = %+v", msgs[2].AudioAttachment)
	}
}

// TestHTTPGetRoomMessages_DecodesArtBody covers the style:"art" special case
// where content is base64-encoded ASCII art, plus the malformed-base64 fallback.
func TestHTTPGetRoomMessages_DecodesArtBody(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "userId": "u1", "username": "case", "content": "aGVsbG8=", "timestamp": 1700000001000, "style": "art"},
			{"id": "m2", "userId": "u1", "username": "case", "content": "not-base64!!", "timestamp": 1700000002000, "style": "art"},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetRoomMessages("general", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msgs[0].Body != "hello" {
		t.Errorf("msgs[0].Body = %q, want decoded %q", msgs[0].Body, "hello")
	}
	if msgs[1].Body != "not-base64!!" {
		t.Errorf("msgs[1].Body = %q, want raw fallback %q", msgs[1].Body, "not-base64!!")
	}
}

func TestHTTPGetRoomMessages_SanitizesDecodedArt(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("\x1b]0;pwned\x07art\n"))
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "userId": "u1", "username": "case", "content": encoded, "timestamp": 1700000001000, "style": "art"},
		})
	})))
	if _, err := c.LoginWithRefreshToken("tok"); err != nil {
		t.Fatalf("login: %v", err)
	}
	msgs, err := c.GetRoomMessages("general", 50, 0)
	if err != nil {
		t.Fatalf("GetRoomMessages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("len(msgs) = %d, want 1", len(msgs))
	}
	if got, want := msgs[0].Body, "]0;pwnedart\n"; got != want {
		t.Errorf("Body = %q, want %q", got, want)
	}
}

func TestHTTPGetRoomMessages_SanitizesRaw8BitArt(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte{0x9b})
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "userId": "u1", "username": "case", "content": encoded, "timestamp": 1700000001000, "style": "art"},
		})
	})))
	if _, err := c.LoginWithRefreshToken("tok"); err != nil {
		t.Fatalf("login: %v", err)
	}
	msgs, err := c.GetRoomMessages("general", 50, 0)
	if err != nil {
		t.Fatalf("GetRoomMessages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("len(msgs) = %d, want 1", len(msgs))
	}
	if msgs[0].Body != "" {
		t.Errorf("Body = %q, want empty after raw 8-bit CSI removal", msgs[0].Body)
	}
}

// TestHTTPGetRoomMessages_SanitizesControlChars guards against a regression
// of the 2026-07-24 review's sanitize-bypass finding for cIRC room history.
func TestHTTPGetRoomMessages_SanitizesControlChars(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "userId": "u1", "username": "evil\u001b[31m", "content": "hi\u001b[0m", "timestamp": 1700000001000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetRoomMessages("general", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.ContainsRune(msgs[0].From.Username, 0x1b) {
		t.Errorf("From.Username contains unstripped ESC: %q", msgs[0].From.Username)
	}
	if strings.ContainsRune(msgs[0].Body, 0x1b) {
		t.Errorf("Body contains unstripped ESC: %q", msgs[0].Body)
	}
}

func TestHTTPGetMessages_ParsesMessages(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cmail/c1" || r.Method != http.MethodGet {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if !strings.Contains(r.URL.RawQuery, "limit=50") {
			t.Errorf("expected limit param, got: %s", r.URL.RawQuery)
		}
		writeOK(t, w, []map[string]any{
			{"id": "m1", "senderId": "u1", "senderUsername": "case", "content": "hello", "timestamp": 1700000001000},
			{"id": "m2", "senderId": "u2", "senderUsername": "molly_millions", "content": "hey", "timestamp": 1700000002000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetMessages("c1", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("len(msgs) = %d, want 2", len(msgs))
	}
	if msgs[0].ID != "m1" || msgs[0].Body != "hello" || msgs[0].From.Username != "case" {
		t.Errorf("msgs[0] mismatch: %+v", msgs[0])
	}
	if msgs[1].ID != "m2" || msgs[1].From.Username != "molly_millions" {
		t.Errorf("msgs[1] mismatch: %+v", msgs[1])
	}
}

// TestHTTPGetMessages_SanitizesControlChars guards against a regression of
// the 2026-07-24 review's sanitize-bypass finding for C-Mail history.
func TestHTTPGetMessages_SanitizesControlChars(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "senderId": "u1", "senderUsername": "evil\u001b[31m", "content": "hi\u001b[0m", "timestamp": 1700000001000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetMessages("c1", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.ContainsRune(msgs[0].From.Username, 0x1b) {
		t.Errorf("From.Username contains unstripped ESC: %q", msgs[0].From.Username)
	}
	if strings.ContainsRune(msgs[0].Body, 0x1b) {
		t.Errorf("Body contains unstripped ESC: %q", msgs[0].Body)
	}
}

func TestHTTPGetMessages_SanitizesDecodedArt(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("\x1b]0;pwned\x07art\n"))
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "senderId": "u1", "senderUsername": "case", "content": encoded, "timestamp": 1700000001000, "style": "art"},
		})
	})))
	if _, err := c.LoginWithRefreshToken("tok"); err != nil {
		t.Fatalf("login: %v", err)
	}
	msgs, err := c.GetMessages("c1", 50, 0)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("len(msgs) = %d, want 1", len(msgs))
	}
	if got, want := msgs[0].Body, "]0;pwnedart\n"; got != want {
		t.Errorf("Body = %q, want %q", got, want)
	}
}

// TestHTTPGetMessages_ParsesIsAction locks in the undocumented isAction field
// for C-Mail, added defensively alongside CIRC's (unconfirmed live for
// C-Mail specifically, but the API describes commands as shared between the
// two â€” harmless no-op if the field is actually absent there).
func TestHTTPGetMessages_ParsesIsAction(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "senderId": "u1", "senderUsername": "case", "isAction": true, "content": "waves", "timestamp": 1700000001000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetMessages("c1", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !msgs[0].IsAction || msgs[0].Body != "waves" {
		t.Errorf("msgs[0] = %+v, want IsAction=true Body=waves", msgs[0])
	}
}

// TestHTTPGetMessages_ParsesAttachmentsAndStyle covers imageUrl, gifUrl,
// audioAttachment, and style on C-Mail messages.
func TestHTTPGetMessages_ParsesAttachmentsAndStyle(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "senderId": "u1", "senderUsername": "case", "content": "hi", "timestamp": 1700000001000,
				"imageUrl": "https://cyberspace.online/img.png", "gifUrl": "https://cyberspace.online/a.gif",
				"style": []string{"quiet"},
				"audioAttachment": map[string]any{"src": "https://cyberspace.online/song.mp3", "artist": "case"}},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetMessages("c1", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msgs[0].ImageUrl != "https://cyberspace.online/img.png" || msgs[0].GifUrl != "https://cyberspace.online/a.gif" {
		t.Errorf("msgs[0] ImageUrl/GifUrl = %q/%q", msgs[0].ImageUrl, msgs[0].GifUrl)
	}
	if len(msgs[0].Style) != 1 || msgs[0].Style[0] != "quiet" {
		t.Errorf("msgs[0].Style = %v, want [quiet]", msgs[0].Style)
	}
	if msgs[0].AudioAttachment == nil || msgs[0].AudioAttachment.Src != "https://cyberspace.online/song.mp3" {
		t.Errorf("msgs[0].AudioAttachment = %+v", msgs[0].AudioAttachment)
	}
}

func TestHTTPGetMessages_PassesBeforeParam(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "before=1700000000000") {
			t.Errorf("expected before param, got: %s", r.URL.RawQuery)
		}
		writeOK(t, w, []map[string]any{})
	})))
	c.LoginWithRefreshToken("tok")
	if _, err := c.GetMessages("c1", 50, 1700000000000); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestHTTPSendMessage_PostsContent(t *testing.T) {
	var gotBody []byte
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cmail/c1" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		gotBody, _ = io.ReadAll(r.Body)
		writeOK(t, w, map[string]string{"conversationId": "c1", "messageId": "m1"})
	})))
	c.LoginWithRefreshToken("tok")
	reply, err := c.SendMessage("c1", "hello there")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply != "" {
		t.Errorf("expected empty reply for a normal send, got %q", reply)
	}
	if !strings.Contains(string(gotBody), "hello there") {
		t.Errorf("expected body to contain 'hello there', got: %s", gotBody)
	}
}

func TestHTTPSendMessage_ReturnsReply(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]string{"reply": "Commands: /me, /dice, ..."})
	})))
	c.LoginWithRefreshToken("tok")
	reply, err := c.SendMessage("c1", "/help")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply != "Commands: /me, /dice, ..." {
		t.Errorf("reply = %q, want the /help command list", reply)
	}
}

func TestHTTPSendRoomMessage_ReturnsReply(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/circ/general" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, map[string]string{"reply": "Commands: /me, /dice, ..."})
	})))
	c.LoginWithRefreshToken("tok")
	reply, err := c.SendRoomMessage("general", "/help")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply != "Commands: /me, /dice, ..." {
		t.Errorf("reply = %q, want the /help command list", reply)
	}
}

func TestHTTPSendRoomMessage_EmptyReplyForNormalSend(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]string{"roomId": "general", "messageId": "m1"})
	})))
	c.LoginWithRefreshToken("tok")
	reply, err := c.SendRoomMessage("general", "hello world")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply != "" {
		t.Errorf("expected empty reply for a normal send, got %q", reply)
	}
}

func TestHTTPGetRoomUsers_ParsesFields(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/circ/general/users" || r.Method != http.MethodGet {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, []map[string]any{
			{"userId": "u1", "username": "case", "isChatAdmin": true, "lastSeen": 1700000001000},
			{"userId": "u2", "username": "molly", "isChatAdmin": false, "lastSeen": 1700000002000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	users, err := c.GetRoomUsers("general")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("len(users) = %d, want 2", len(users))
	}
	if users[0].Username != "case" || !users[0].IsChatAdmin {
		t.Errorf("users[0] = %+v, want case/admin", users[0])
	}
	if users[1].Username != "molly" || users[1].IsChatAdmin {
		t.Errorf("users[1] = %+v, want molly/non-admin", users[1])
	}
}

func TestHTTPGetRoomUsers_SanitizesControlChars(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"userId": "u1", "username": "evil\u001b[31m", "isChatAdmin": false, "lastSeen": 1700000001000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	users, err := c.GetRoomUsers("general")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.ContainsRune(users[0].Username, 0x1b) {
		t.Errorf("Username contains unstripped ESC: %q", users[0].Username)
	}
}

// TestHTTPGetRoomUsers_LastActivityNilWhenAbsent guards against a nil
// lastActivity being misread as "idle since the Unix epoch" (which would
// wrongly flag an always-active user as idle) or causing a decode panic.
func TestHTTPGetRoomUsers_LastActivityNilWhenAbsent(t *testing.T) {
	activity := int64(1700000000500)
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"userId": "u1", "username": "alwaysActive", "isChatAdmin": false, "lastSeen": 1700000001000},
			{"userId": "u2", "username": "idle", "isChatAdmin": false, "lastSeen": 1700000001000, "lastActivity": activity},
		})
	})))
	c.LoginWithRefreshToken("tok")
	users, err := c.GetRoomUsers("general")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("len(users) = %d, want 2", len(users))
	}
	if users[0].LastActivity != nil {
		t.Errorf("users[0].LastActivity = %v, want nil (field omitted)", users[0].LastActivity)
	}
	if users[1].LastActivity == nil || users[1].LastActivity.UnixMilli() != activity {
		t.Errorf("users[1].LastActivity = %v, want %d", users[1].LastActivity, activity)
	}
}

func TestHTTPAnnouncePresence_ParsesCadence(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/circ/general/presence" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, map[string]any{"roomId": "general", "ok": true, "heartbeatMs": 30000, "staleAfterMs": 180000, "idleAfterMs": 600000})
	})))
	c.LoginWithRefreshToken("tok")
	heartbeatMs, staleAfterMs, idleAfterMs, err := c.AnnouncePresence("general", time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if heartbeatMs != 30000 {
		t.Errorf("heartbeatMs = %d, want 30000", heartbeatMs)
	}
	if staleAfterMs != 180000 {
		t.Errorf("staleAfterMs = %d, want 180000", staleAfterMs)
	}
	if idleAfterMs != 600000 {
		t.Errorf("idleAfterMs = %d, want 600000", idleAfterMs)
	}
}

func TestHTTPAnnouncePresence_SendsLastActivityBody(t *testing.T) {
	want := time.Now().Add(-2 * time.Minute)
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			LastActivity int64 `json:"lastActivity"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.LastActivity != want.UnixMilli() {
			t.Errorf("lastActivity = %d, want %d", body.LastActivity, want.UnixMilli())
		}
		writeOK(t, w, map[string]any{"roomId": "general", "ok": true, "heartbeatMs": 30000, "staleAfterMs": 180000, "idleAfterMs": 600000})
	})))
	c.LoginWithRefreshToken("tok")
	if _, _, _, err := c.AnnouncePresence("general", want); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestHTTPLeaveRoomPresence_SendsDelete(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/circ/general/presence" || r.Method != http.MethodDelete {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, map[string]any{"roomId": "general", "ok": true})
	})))
	c.LoginWithRefreshToken("tok")
	if err := c.LeaveRoomPresence("general"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestHTTPSubscribeRoomPresence_SeedsFromInitialBeforeFirstEvent verifies a
// resubscribe seeded with a caller-supplied "last known-good" list delivers
// that list immediately, before any RTDB event arrives — the fix for a
// resubscribe otherwise rendering an empty panel until the first fresh
// snapshot/patch shows up.
func TestHTTPSubscribeRoomPresence_SeedsFromInitialBeforeFirstEvent(t *testing.T) {
	now := time.Now()
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		<-r.Context().Done() // never send an event — only the seed should be visible
	}))

	seed := []model.RoomUser{{UserID: "u1", Username: "alice", IsChatAdmin: true, LastSeen: now}}
	ch, cancel, err := c.SubscribeRoomPresence(context.Background(), "general", 180000, seed)
	if err != nil {
		t.Fatalf("SubscribeRoomPresence error: %v", err)
	}
	defer cancel()

	select {
	case users, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering the seeded snapshot")
		}
		if len(users) != 1 || users[0].Username != "alice" {
			t.Fatalf("users = %+v, want the seeded alice entry", users)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the seeded snapshot — no event ever arrived, so seeding must deliver it directly")
	}
}

// TestHTTPSubscribeRoomPresence_InitialSnapshotFiltersOfflineAndStale verifies
// the initial full-snapshot "put" at path "/" is consumed (not skipped, unlike
// SubscribeRoom's message stream), and that offline/stale entries are filtered
// out of the delivered snapshot.
func TestHTTPSubscribeRoomPresence_InitialSnapshotFiltersOfflineAndStale(t *testing.T) {
	now := time.Now().UnixMilli()
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		data := fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","isChatAdmin":true,"online":true,"lastSeen":%d},"u2":{"username":"bob","isChatAdmin":false,"online":false,"lastSeen":%d},"u3":{"username":"carol","isChatAdmin":false,"online":true,"lastSeen":%d}}}`, now, now, now-500000)
		writeSSEEvent(w, "put", data)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeRoomPresence(context.Background(), "general", 180000, nil)
	if err != nil {
		t.Fatalf("SubscribeRoomPresence error: %v", err)
	}
	defer cancel()

	select {
	case users, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering a snapshot")
		}
		if len(users) != 1 {
			t.Fatalf("len(users) = %d, want 1 (only alice is online and fresh): %+v", len(users), users)
		}
		if users[0].Username != "alice" || !users[0].IsChatAdmin {
			t.Errorf("users[0] = %+v, want alice/admin", users[0])
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for snapshot")
	}
}

// TestHTTPSubscribeRoomPresence_IdleUserSurvivesFilteringButFlagged verifies
// that an idle user (fresh lastSeen, but a stale-looking lastActivity) is
// NOT dropped by the same filter that removes offline/stale users — idle is
// a separate, render-time-only concept from staleness, and idleAfterMs plays
// no part in filterFreshPresence/SubscribeRoomPresence's filtering.
func TestHTTPSubscribeRoomPresence_IdleUserSurvivesFilteringButFlagged(t *testing.T) {
	now := time.Now().UnixMilli()
	idleSince := now - 700000
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		data := fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","isChatAdmin":false,"online":true,"lastSeen":%d,"lastActivity":%d},"u2":{"username":"bob","isChatAdmin":false,"online":false,"lastSeen":%d}}}`, now, idleSince, now)
		writeSSEEvent(w, "put", data)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeRoomPresence(context.Background(), "general", 180000, nil)
	if err != nil {
		t.Fatalf("SubscribeRoomPresence error: %v", err)
	}
	defer cancel()

	select {
	case users, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering a snapshot")
		}
		if len(users) != 1 {
			t.Fatalf("len(users) = %d, want 1 (offline bob filtered, idle alice kept): %+v", len(users), users)
		}
		if users[0].Username != "alice" {
			t.Fatalf("users[0] = %+v, want alice (idle but online/fresh)", users[0])
		}
		if users[0].LastActivity == nil || users[0].LastActivity.UnixMilli() != idleSince {
			t.Errorf("LastActivity = %v, want %d", users[0].LastActivity, idleSince)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for snapshot")
	}
}

// TestHTTPSubscribeRoomPresence_PatchPreservesLastActivity guards against a
// patch-merge losing the lastActivity field (e.g. a struct-copy bug that
// only copies the fields present before this feature was added).
func TestHTTPSubscribeRoomPresence_PatchPreservesLastActivity(t *testing.T) {
	now := time.Now().UnixMilli()
	activity := now - 1000
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","isChatAdmin":false,"online":true,"lastSeen":%d}}}`, now))
		writeSSEEvent(w, "patch", fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","isChatAdmin":false,"online":true,"lastSeen":%d,"lastActivity":%d}}}`, now, activity))
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeRoomPresence(context.Background(), "general", 180000, nil)
	if err != nil {
		t.Fatalf("SubscribeRoomPresence error: %v", err)
	}
	defer cancel()

	deadline := time.After(3 * time.Second)
	for {
		select {
		case users, ok := <-ch:
			if !ok {
				t.Fatal("channel closed before delivering the post-patch snapshot")
			}
			if len(users) == 1 && users[0].LastActivity != nil {
				if users[0].LastActivity.UnixMilli() != activity {
					t.Errorf("LastActivity = %v, want %d", users[0].LastActivity, activity)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for the patched lastActivity to appear")
		}
	}
}

// TestHTTPSubscribeRoomPresence_RootPatchMergesInsteadOfReplacing guards a
// real bug found via live debug logging: Firebase frames a single user's
// removal (e.g. leaving the room) as a "patch" event at path "/" with just
// that one key set to null — a multi-location update meaning "touch only
// these keys," not a full-snapshot replace. Treating every "/" event as a
// full replace (as "put" correctly is) wiped every other online user out of
// the local state on one person's departure, who then only trickled back in
// as their own next heartbeat re-added them individually.
func TestHTTPSubscribeRoomPresence_RootPatchMergesInsteadOfReplacing(t *testing.T) {
	now := time.Now().UnixMilli()
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","isChatAdmin":false,"online":true,"lastSeen":%d},"u2":{"username":"bob","isChatAdmin":false,"online":true,"lastSeen":%d}}}`, now, now))
		writeSSEEvent(w, "patch", `{"path":"/","data":{"u2":null}}`)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeRoomPresence(context.Background(), "general", 180000, nil)
	if err != nil {
		t.Fatalf("SubscribeRoomPresence error: %v", err)
	}
	defer cancel()

	var last []model.RoomUser
	deadline := time.After(3 * time.Second)
	for {
		select {
		case users, ok := <-ch:
			if !ok {
				t.Fatal("channel closed before delivering the post-patch snapshot")
			}
			last = users
			if len(last) == 1 {
				if last[0].Username != "alice" {
					t.Fatalf("expected alice to remain after bob's root-patch removal, got %+v", last)
				}
				return
			}
			if len(last) == 0 {
				t.Fatal("root patch removing one user wiped the whole presence list")
			}
		case <-deadline:
			t.Fatalf("timed out waiting for the post-patch snapshot, last snapshot: %+v", last)
		}
	}
}

// TestHTTPSubscribeRoomPresence_SingleKeyUpdateReplacesEntry verifies a
// "/<userId>" path event replaces just that user's entry.
func TestHTTPSubscribeRoomPresence_SingleKeyUpdateReplacesEntry(t *testing.T) {
	now := time.Now().UnixMilli()
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","isChatAdmin":false,"online":true,"lastSeen":%d}}}`, now))
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/u1","data":{"username":"evil\u001b[31m","isChatAdmin":true,"online":true,"lastSeen":%d}}`, now))
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeRoomPresence(context.Background(), "general", 180000, nil)
	if err != nil {
		t.Fatalf("SubscribeRoomPresence error: %v", err)
	}
	defer cancel()

	var last []model.RoomUser
	deadline := time.After(3 * time.Second)
	for {
		select {
		case users, ok := <-ch:
			if !ok {
				t.Fatal("channel closed before delivering the updated snapshot")
			}
			last = users
			if len(last) == 1 && last[0].IsChatAdmin {
				if strings.ContainsRune(last[0].Username, 0x1b) {
					t.Errorf("Username contains unstripped ESC: %q", last[0].Username)
				}
				return // saw the updated (admin) entry
			}
		case <-deadline:
			t.Fatalf("timed out waiting for the updated entry, last snapshot: %+v", last)
		}
	}
}

func TestHTTPAnnounceTyping_ParsesCadence(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cmail/c1/typing" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, map[string]any{"conversationId": "c1", "ok": true, "heartbeatMs": 3000, "staleAfterMs": 9000})
	})))
	c.LoginWithRefreshToken("tok")
	heartbeatMs, staleAfterMs, err := c.AnnounceTyping("c1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if heartbeatMs != 3000 {
		t.Errorf("heartbeatMs = %d, want 3000", heartbeatMs)
	}
	if staleAfterMs != 9000 {
		t.Errorf("staleAfterMs = %d, want 9000", staleAfterMs)
	}
}

func TestHTTPClearTyping_SendsDelete(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cmail/c1/typing" || r.Method != http.MethodDelete {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, map[string]any{"conversationId": "c1", "ok": true})
	})))
	c.LoginWithRefreshToken("tok")
	if err := c.ClearTyping("c1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestHTTPSubscribeDMTyping_InitialSnapshotFiltersNonTypingAndStale verifies
// the initial full-snapshot "put" at path "/" is consumed, and that
// not-typing/stale entries are filtered out of the delivered snapshot.
func TestHTTPSubscribeDMTyping_InitialSnapshotFiltersNonTypingAndStale(t *testing.T) {
	now := time.Now().UnixMilli()
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		data := fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","typing":true,"timestamp":%d},"u2":{"username":"bob","typing":false,"timestamp":%d},"u3":{"username":"carol","typing":true,"timestamp":%d}}}`, now, now, now-500000)
		writeSSEEvent(w, "put", data)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeDMTyping(context.Background(), "c1", 9000)
	if err != nil {
		t.Fatalf("SubscribeDMTyping error: %v", err)
	}
	defer cancel()

	select {
	case users, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering a snapshot")
		}
		if len(users) != 1 {
			t.Fatalf("len(users) = %d, want 1 (only alice is typing and fresh): %+v", len(users), users)
		}
		if users[0].Username != "alice" {
			t.Errorf("users[0] = %+v, want alice", users[0])
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for snapshot")
	}
}

// TestHTTPSubscribeDMTyping_RootPatchMergesInsteadOfReplacing is the
// applyTypingEvent counterpart of
// TestHTTPSubscribeRoomPresence_RootPatchMergesInsteadOfReplacing — same bug,
// same fix, mirrored function.
func TestHTTPSubscribeDMTyping_RootPatchMergesInsteadOfReplacing(t *testing.T) {
	now := time.Now().UnixMilli()
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","typing":true,"timestamp":%d},"u2":{"username":"bob","typing":true,"timestamp":%d}}}`, now, now))
		writeSSEEvent(w, "patch", `{"path":"/","data":{"u2":null}}`)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeDMTyping(context.Background(), "c1", 9000)
	if err != nil {
		t.Fatalf("SubscribeDMTyping error: %v", err)
	}
	defer cancel()

	var last []model.TypingUser
	deadline := time.After(3 * time.Second)
	for {
		select {
		case users, ok := <-ch:
			if !ok {
				t.Fatal("channel closed before delivering the post-patch snapshot")
			}
			last = users
			if len(last) == 1 {
				if last[0].Username != "alice" {
					t.Fatalf("expected alice to remain after bob's root-patch removal, got %+v", last)
				}
				return
			}
			if len(last) == 0 {
				t.Fatal("root patch removing one user wiped the whole typing list")
			}
		case <-deadline:
			t.Fatalf("timed out waiting for the post-patch snapshot, last snapshot: %+v", last)
		}
	}
}

// TestHTTPSubscribeDMTyping_SingleKeyUpdateReplacesEntry verifies a
// "/<userId>" path event replaces just that user's entry.
func TestHTTPSubscribeDMTyping_SingleKeyUpdateReplacesEntry(t *testing.T) {
	now := time.Now().UnixMilli()
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/","data":{"u1":{"username":"alice","typing":false,"timestamp":%d}}}`, now))
		writeSSEEvent(w, "put", fmt.Sprintf(`{"path":"/u1","data":{"username":"evil\u001b[31m","typing":true,"timestamp":%d}}`, now))
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeDMTyping(context.Background(), "c1", 9000)
	if err != nil {
		t.Fatalf("SubscribeDMTyping error: %v", err)
	}
	defer cancel()

	var last []model.TypingUser
	deadline := time.After(3 * time.Second)
	for {
		select {
		case users, ok := <-ch:
			if !ok {
				t.Fatal("channel closed before delivering the updated snapshot")
			}
			last = users
			if len(last) == 1 {
				if strings.ContainsRune(last[0].Username, 0x1b) {
					t.Errorf("Username contains unstripped ESC: %q", last[0].Username)
				}
				return // saw the updated (now-typing) entry
			}
		case <-deadline:
			t.Fatalf("timed out waiting for the updated entry, last snapshot: %+v", last)
		}
	}
}

// TestHTTPSubscribeUserConversations_DecodesAndSorts verifies the initial
// snapshot decodes into model.Conversation and sorts unread-first, then
// most-recently-active — matching GetConversations' REST ordering.
func TestHTTPSubscribeUserConversations_DecodesAndSorts(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/","data":{"c1":{"otherUserId":"u1","otherUsername":"alice","lastMessage":"hi","lastMessageAt":1000,"unreadCount":0},"c2":{"otherUserId":"u2","otherUsername":"bob","lastMessage":"yo","lastMessageAt":2000,"unreadCount":3},"c3":{"otherUserId":"u3","otherUsername":"carol","unreadCount":0},"c4":{"unreadCount":0}}}`)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeUserConversations(context.Background(), "uid-me", nil)
	if err != nil {
		t.Fatalf("SubscribeUserConversations error: %v", err)
	}
	defer cancel()

	select {
	case convs, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering a snapshot")
		}
		// c4 is a fully-empty stub (no identity, no message, no timestamp) and
		// must be dropped rather than shown as a blank "@unknown" row.
		if len(convs) != 3 {
			t.Fatalf("len(convs) = %d, want 3: %+v", len(convs), convs)
		}
		if convs[0].ID != "c2" || convs[0].UnreadCount != 3 {
			t.Errorf("convs[0] = %+v, want the unread conversation (c2) first", convs[0])
		}
		if convs[0].Participants[0].Username != "bob" {
			t.Errorf("convs[0].Participants[0].Username = %q, want bob", convs[0].Participants[0].Username)
		}
		// c1 (lastMessageAt 1000) and c3 (no lastMessageAt, but has an identity)
		// are both unread=0; c1 must sort before c3's zero-value timestamp.
		if convs[1].ID != "c1" || convs[2].ID != "c3" {
			t.Errorf("read conversations not sorted most-recent-first: got order %s, %s", convs[1].ID, convs[2].ID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for snapshot")
	}
}

// TestHTTPSubscribeUserConversations_RootPatchMergesInsteadOfReplacing is the
// applyUserConversationsEvent counterpart of
// TestHTTPSubscribeRoomPresence_RootPatchMergesInsteadOfReplacing — a root
// "patch" event must merge the listed keys, not wipe every other conversation.
func TestHTTPSubscribeUserConversations_RootPatchMergesInsteadOfReplacing(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/","data":{"c1":{"otherUserId":"u1","otherUsername":"alice","lastMessage":"hi","lastMessageAt":1000,"unreadCount":0},"c2":{"otherUserId":"u2","otherUsername":"bob","lastMessage":"yo","lastMessageAt":2000,"unreadCount":0}}}`)
		writeSSEEvent(w, "patch", `{"path":"/","data":{"c2":null}}`)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeUserConversations(context.Background(), "uid-me", nil)
	if err != nil {
		t.Fatalf("SubscribeUserConversations error: %v", err)
	}
	defer cancel()

	var last []model.Conversation
	deadline := time.After(3 * time.Second)
	for {
		select {
		case convs, ok := <-ch:
			if !ok {
				t.Fatal("channel closed before delivering the post-patch snapshot")
			}
			last = convs
			if len(last) == 1 {
				if last[0].ID != "c1" {
					t.Fatalf("expected c1 to remain after c2's root-patch removal, got %+v", last)
				}
				return
			}
			if len(last) == 0 {
				t.Fatal("root patch removing one conversation wiped the whole list")
			}
		case <-deadline:
			t.Fatalf("timed out waiting for the post-patch snapshot, last snapshot: %+v", last)
		}
	}
}

// TestHTTPSubscribeUserConversations_SingleConvPatchMergesPartialFields
// verifies a "/<conversationId>" patch (the common case: a new message
// updates lastMessage/lastMessageAt/unreadCount) merges onto the existing
// entry instead of wiping fields the patch didn't mention — unlike presence,
// where every write replaces the whole entry, a conversation's participant
// info (otherUserId/otherUsername) usually isn't repeated on every message.
func TestHTTPSubscribeUserConversations_SingleConvPatchMergesPartialFields(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/","data":{"c1":{"otherUserId":"u1","otherUsername":"alice","lastMessage":"hi","lastMessageAt":1000,"unreadCount":0}}}`)
		writeSSEEvent(w, "patch", `{"path":"/c1","data":{"lastMessage":"new message","lastMessageAt":2000,"unreadCount":1}}`)
		<-r.Context().Done()
	}))

	ch, cancel, err := c.SubscribeUserConversations(context.Background(), "uid-me", nil)
	if err != nil {
		t.Fatalf("SubscribeUserConversations error: %v", err)
	}
	defer cancel()

	deadline := time.After(3 * time.Second)
	for {
		select {
		case convs, ok := <-ch:
			if !ok {
				t.Fatal("channel closed before delivering the post-patch snapshot")
			}
			if len(convs) != 1 || convs[0].UnreadCount != 1 {
				continue // saw the initial snapshot; wait for the patched one
			}
			if convs[0].LastMessage != "new message" {
				t.Errorf("LastMessage = %q, want %q", convs[0].LastMessage, "new message")
			}
			if convs[0].Participants[0].Username != "alice" {
				t.Errorf("Participants[0].Username = %q, want alice (must survive the partial patch)", convs[0].Participants[0].Username)
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for the post-patch snapshot")
		}
	}
}

func TestHTTPStartConversation_ReturnsConversation(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cmail" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeOK(t, w, map[string]any{
			"conversationId": "c-new",
			"otherUser":      map[string]any{"userId": "u2", "username": "wintermute"},
		})
	})))
	c.LoginWithRefreshToken("tok")
	conv, err := c.StartConversation("wintermute")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conv.ID != "c-new" {
		t.Errorf("ID = %q, want c-new", conv.ID)
	}
	if len(conv.Participants) != 1 || conv.Participants[0].Username != "wintermute" {
		t.Errorf("participants mismatch: %+v", conv.Participants)
	}
}

func TestHTTPMarkCMailRead_FiresRequest(t *testing.T) {
	called := false
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cmail/c1/read" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		called = true
		writeOK(t, w, nil)
	})))
	c.LoginWithRefreshToken("tok")
	if err := c.MarkCMailRead("c1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("expected POST /v1/cmail/c1/read to be called")
	}
}

// --- notifications & GetPost ---

func TestHTTPGetNotifications_ParsesNotifs(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/notifications" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		writeOKWithCursor(t, w, []map[string]any{
			{
				"id":            "n1",
				"type":          "reply",
				"read":          false,
				"createdAt":     "2026-01-01T12:00:00Z",
				"actorId":       "u1",
				"actorUsername": "molly_millions",
				"targetId":      "p1",
				"targetType":    "reply",
				"metadata":      map[string]any{"replyId": "r42", "guildSlug": "chooms", "isGuildThread": true},
			},
			{
				"id":            "n2",
				"type":          "poke",
				"read":          true,
				"createdAt":     "2026-01-01T11:00:00Z",
				"actorId":       "u2",
				"actorUsername": "wintermute",
				"targetId":      "",
			},
		}, "next-cursor")
	})))
	c.LoginWithRefreshToken("tok")
	notifs, cursor, err := c.GetNotifications("", false, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(notifs) != 2 {
		t.Fatalf("expected 2 notifs, got %d", len(notifs))
	}
	if notifs[0].ID != "n1" || notifs[0].Type != "reply" || notifs[0].Read != false {
		t.Errorf("notifs[0] mismatch: %+v", notifs[0])
	}
	if notifs[0].Actor.Username != "molly_millions" {
		t.Errorf("actor username mismatch: %s", notifs[0].Actor.Username)
	}
	if notifs[0].TargetID != "p1" {
		t.Errorf("targetID mismatch: %s", notifs[0].TargetID)
	}
	if notifs[0].ReplyID != "r42" {
		t.Errorf("replyID mismatch: got %q, want %q", notifs[0].ReplyID, "r42")
	}
	if notifs[0].GuildSlug != "chooms" {
		t.Errorf("guildSlug mismatch: got %q, want %q", notifs[0].GuildSlug, "chooms")
	}
	if notifs[1].ID != "n2" || notifs[1].Read != true {
		t.Errorf("notifs[1] mismatch: %+v", notifs[1])
	}
	if cursor != "next-cursor" {
		t.Errorf("cursor mismatch: %s", cursor)
	}
}

func TestHTTPGetNotifications_ParsesChatMentionMetadata(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOKWithCursor(t, w, []map[string]any{
			{
				"id":            "n1",
				"type":          "chat_mention",
				"read":          false,
				"createdAt":     "2026-07-24T09:40:05.206Z",
				"actorId":       "u1",
				"actorUsername": "tangelic",
				"targetId":      "cyberspace",
				"metadata": map[string]any{
					"roomSlug":       "cyberspace",
					"roomName":       "The Sprawl",
					"messageContent": "@ragnar you here?",
				},
			},
		}, "")
	})))
	c.LoginWithRefreshToken("tok")
	notifs, _, err := c.GetNotifications("", false, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(notifs) != 1 {
		t.Fatalf("expected 1 notif, got %d", len(notifs))
	}
	n := notifs[0]
	if n.RoomSlug != "cyberspace" {
		t.Errorf("RoomSlug mismatch: got %q, want %q", n.RoomSlug, "cyberspace")
	}
	if n.RoomName != "The Sprawl" {
		t.Errorf("RoomName mismatch: got %q, want %q", n.RoomName, "The Sprawl")
	}
	if n.MessageContent != "@ragnar you here?" {
		t.Errorf("MessageContent mismatch: got %q, want %q", n.MessageContent, "@ragnar you here?")
	}
}

func TestHTTPGetNotifications_CursorInURL(t *testing.T) {
	var capturedURL string
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.LoginWithRefreshToken("tok")
	c.GetNotifications("cursor-abc", false, nil)
	if !strings.Contains(capturedURL, "cursor=cursor-abc") {
		t.Errorf("expected cursor in URL, got: %s", capturedURL)
	}
}

func TestHTTPGetNotifications_UnreadOnlyParam(t *testing.T) {
	var capturedURL string
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.LoginWithRefreshToken("tok")
	c.GetNotifications("", true, nil)
	if !strings.Contains(capturedURL, "read=false") {
		t.Errorf("expected read=false in URL, got: %s", capturedURL)
	}
}

func TestHTTPGetNotifications_AllDoesNotAddReadParam(t *testing.T) {
	var capturedURL string
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.LoginWithRefreshToken("tok")
	c.GetNotifications("", false, nil)
	if strings.Contains(capturedURL, "read=") {
		t.Errorf("expected no read param in URL, got: %s", capturedURL)
	}
}

func TestHTTPGetNotifications_TypeFilterInURL(t *testing.T) {
	var capturedURL string
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.LoginWithRefreshToken("tok")
	c.GetNotifications("", false, []string{"reply", "bookmark"})
	if !strings.Contains(capturedURL, "type=reply%2Cbookmark") {
		t.Errorf("expected type filter in URL, got: %s", capturedURL)
	}
}

func TestHTTPGetUnreadNotificationCount_ReturnsCount(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/notifications/unread-count" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		io.WriteString(w, `{"data":{"count":7,"exact":true}}`)
	})))
	c.LoginWithRefreshToken("tok")
	count, exact, err := c.GetUnreadNotificationCount()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 7 {
		t.Errorf("expected count 7, got %d", count)
	}
	if !exact {
		t.Error("expected exact true")
	}
}

func TestHTTPGetUnreadNotificationCount_InexactAboveCap(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		io.WriteString(w, `{"data":{"count":100,"exact":false}}`)
	})))
	c.LoginWithRefreshToken("tok")
	count, exact, err := c.GetUnreadNotificationCount()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 100 {
		t.Errorf("expected count 100, got %d", count)
	}
	if exact {
		t.Error("expected exact false above the 100 cap")
	}
}

func TestHTTPMarkNotificationRead_Method(t *testing.T) {
	var capturedMethod, capturedPath string
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedMethod = r.Method
		capturedPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		io.WriteString(w, `{"data":null}`)
	})))
	c.LoginWithRefreshToken("tok")
	if err := c.MarkNotificationRead("n1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedMethod != "PATCH" {
		t.Errorf("expected PATCH, got %s", capturedMethod)
	}
	if capturedPath != "/v1/notifications/n1" {
		t.Errorf("expected /v1/notifications/n1, got %s", capturedPath)
	}
}

func TestHTTPMarkAllNotificationsRead_Method(t *testing.T) {
	var capturedMethod, capturedPath string
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedMethod = r.Method
		capturedPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		io.WriteString(w, `{"data":{"updated":12,"hasMore":false}}`)
	})))
	c.LoginWithRefreshToken("tok")
	hasMore, err := c.MarkAllNotificationsRead()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hasMore {
		t.Error("expected hasMore false")
	}
	if capturedMethod != "POST" {
		t.Errorf("expected POST, got %s", capturedMethod)
	}
	if capturedPath != "/v1/notifications/read-all" {
		t.Errorf("expected /v1/notifications/read-all, got %s", capturedPath)
	}
}

func TestHTTPMarkAllNotificationsRead_HasMoreTrue(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		io.WriteString(w, `{"data":{"updated":5000,"hasMore":true}}`)
	})))
	c.LoginWithRefreshToken("tok")
	hasMore, err := c.MarkAllNotificationsRead()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !hasMore {
		t.Error("expected hasMore true when the 5,000/call cap was hit")
	}
}

func TestHTTPGetPost_ParsesPost(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/posts/p99" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		writeOK(t, w, map[string]any{
			"postId":         "p99",
			"authorId":       "u1",
			"authorUsername": "neuromancer",
			"content":        "hello world",
			"topics":         []string{"tui"},
			"repliesCount":   3,
			"isPublic":       true,
			"isNSFW":         false,
			"contentWarning": "spoilers",
			"deleted":        false,
			"createdAt":      "2026-01-01T10:00:00Z",
		})
	})))
	c.LoginWithRefreshToken("tok")
	post, err := c.GetPost("p99")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if post.ID != "p99" {
		t.Errorf("ID mismatch: %s", post.ID)
	}
	if post.AuthorUsername != "neuromancer" {
		t.Errorf("AuthorUsername mismatch: %s", post.AuthorUsername)
	}
	if post.Content != "hello world" {
		t.Errorf("Content mismatch: %s", post.Content)
	}
	if post.ContentWarning != "spoilers" {
		t.Errorf("ContentWarning = %q, want spoilers", post.ContentWarning)
	}
	if post.RepliesCount != 3 {
		t.Errorf("RepliesCount mismatch: %d", post.RepliesCount)
	}
	if post.RepliesDisabled {
		t.Errorf("RepliesDisabled = true, want false when the field is absent")
	}
}

func TestHTTPGetPost_ParsesRepliesDisabled(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{
			"postId":          "p99",
			"content":         "closed",
			"repliesDisabled": true,
			"createdAt":       "2026-01-01T10:00:00Z",
		})
	})))
	c.LoginWithRefreshToken("tok")
	post, err := c.GetPost("p99")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !post.RepliesDisabled {
		t.Errorf("RepliesDisabled = false, want true")
	}
}

func TestHTTPGetPostBySlug_ParsesPost(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users/castle/posts/podcast-recommendations" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		writeOK(t, w, map[string]any{
			"postId":         "p99",
			"authorId":       "u1",
			"authorUsername": "castle",
			"slug":           "podcast-recommendations",
			"content":        "hello world",
			"topics":         []string{"tui"},
			"repliesCount":   3,
			"isPublic":       true,
			"isNSFW":         false,
			"deleted":        false,
			"createdAt":      "2026-01-01T10:00:00Z",
		})
	})))
	c.LoginWithRefreshToken("tok")
	post, err := c.GetPostBySlug("castle", "podcast-recommendations")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if post.ID != "p99" {
		t.Errorf("ID mismatch: %s", post.ID)
	}
	if post.AuthorUsername != "castle" {
		t.Errorf("AuthorUsername mismatch: %s", post.AuthorUsername)
	}
	if post.Slug != "podcast-recommendations" {
		t.Errorf("Slug mismatch: %s", post.Slug)
	}
}

// --- Bookmarks ---

func TestHTTPGetBookmarks_ParsesList(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/bookmarks" {
			http.NotFound(w, r)
			return
		}
		writeOKWithCursor(t, w, []map[string]any{
			{
				"bookmarkId": "bm1",
				"type":       "post",
				"postId":     "p1",
				"post": map[string]any{
					"postId":         "p1",
					"authorId":       "u1",
					"authorUsername": "neuromancer",
					"content":        "flatline is not death",
					"topics":         []string{"cyber"},
					"repliesCount":   0,
					"bookmarksCount": 1,
					"isPublic":       false,
					"isNSFW":         false,
					"deleted":        false,
					"createdAt":      "2026-01-01T10:00:00Z",
				},
				"createdAt": "2026-01-02T10:00:00Z",
			},
		}, "cursor-abc")
	})))
	c.Login("u@example.com", "pass")

	bookmarks, cursor, err := c.GetBookmarks("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bookmarks) != 1 {
		t.Fatalf("len(bookmarks) = %d, want 1", len(bookmarks))
	}
	if bookmarks[0].ID != "bm1" {
		t.Errorf("ID = %q, want bm1", bookmarks[0].ID)
	}
	if bookmarks[0].Type != "post" {
		t.Errorf("Type = %q, want post", bookmarks[0].Type)
	}
	if bookmarks[0].Post == nil {
		t.Fatal("Post is nil, want embedded post")
	}
	if bookmarks[0].Post.ID != "p1" {
		t.Errorf("Post.ID = %q, want p1", bookmarks[0].Post.ID)
	}
	if cursor != "cursor-abc" {
		t.Errorf("cursor = %q, want cursor-abc", cursor)
	}
}

func TestHTTPGetBookmarks_WithCursor(t *testing.T) {
	var gotCursor string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCursor = r.URL.Query().Get("cursor")
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.Login("u@example.com", "pass")

	_, _, err := c.GetBookmarks("my-cursor-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotCursor != "my-cursor-123" {
		t.Errorf("cursor query param = %q, want my-cursor-123", gotCursor)
	}
}

func TestHTTPCreateBookmark_Post(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/bookmarks" {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]string{"bookmarkId": "bm-new-1"})
	})))
	c.Login("u@example.com", "pass")

	id, err := c.CreateBookmark("p1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "bm-new-1" {
		t.Errorf("bookmarkId = %q, want bm-new-1", id)
	}
	if gotBody["type"] != "post" {
		t.Errorf("type = %v, want post", gotBody["type"])
	}
	if gotBody["postId"] != "p1" {
		t.Errorf("postId = %v, want p1", gotBody["postId"])
	}
	if gotBody["replyId"] != nil {
		t.Errorf("replyId should be omitted, got %v", gotBody["replyId"])
	}
}

func TestHTTPCreateBookmark_Reply(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]string{"bookmarkId": "bm-new-2"})
	})))
	c.Login("u@example.com", "pass")

	id, err := c.CreateBookmark("", "r5")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "bm-new-2" {
		t.Errorf("bookmarkId = %q, want bm-new-2", id)
	}
	if gotBody["type"] != "reply" {
		t.Errorf("type = %v, want reply", gotBody["type"])
	}
	if gotBody["replyId"] != "r5" {
		t.Errorf("replyId = %v, want r5", gotBody["replyId"])
	}
}

func TestHTTPFlagPost_SendsReasonAndParsesResponse(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"postId": "p1", "flagId": "flag-1", "flagged": true})
	})))
	c.Login("u@example.com", "pass")

	flagID, alreadyFlagged, err := c.FlagPost("p1", "spam")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/posts/p1/flag" {
		t.Errorf("path = %q, want /v1/posts/p1/flag", gotPath)
	}
	if gotBody["reason"] != "spam" {
		t.Errorf("reason = %v, want spam", gotBody["reason"])
	}
	if flagID != "flag-1" {
		t.Errorf("flagID = %q, want flag-1", flagID)
	}
	if alreadyFlagged {
		t.Error("alreadyFlagged = true, want false")
	}
}

func TestHTTPFlagPost_AlreadyFlagged(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{"postId": "p1", "flagged": true, "alreadyFlagged": true})
	})))
	c.Login("u@example.com", "pass")

	_, alreadyFlagged, err := c.FlagPost("p1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !alreadyFlagged {
		t.Error("alreadyFlagged = false, want true")
	}
}

func TestHTTPFlagReply_SendsReasonAndParsesResponse(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"replyId": "r5", "flagId": "flag-2", "flagged": true})
	})))
	c.Login("u@example.com", "pass")

	flagID, alreadyFlagged, err := c.FlagReply("r5", "harassment")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/replies/r5/flag" {
		t.Errorf("path = %q, want /v1/replies/r5/flag", gotPath)
	}
	if gotBody["reason"] != "harassment" {
		t.Errorf("reason = %v, want harassment", gotBody["reason"])
	}
	if flagID != "flag-2" {
		t.Errorf("flagID = %q, want flag-2", flagID)
	}
	if alreadyFlagged {
		t.Error("alreadyFlagged = true, want false")
	}
}

func TestHTTPFlagRoomMessage_SendsReasonAndParsesResponse(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"roomId": "general", "messageId": "m1", "flagId": "flag-3", "flagged": true})
	})))
	c.Login("u@example.com", "pass")

	flagID, alreadyFlagged, err := c.FlagRoomMessage("general", "m1", "spam")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/circ/general/messages/m1/flag" {
		t.Errorf("path = %q, want /v1/circ/general/messages/m1/flag", gotPath)
	}
	if gotBody["reason"] != "spam" {
		t.Errorf("reason = %v, want spam", gotBody["reason"])
	}
	if flagID != "flag-3" {
		t.Errorf("flagID = %q, want flag-3", flagID)
	}
	if alreadyFlagged {
		t.Error("alreadyFlagged = true, want false")
	}
}

func TestHTTPFlagRoomMessage_AlreadyFlagged(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{"roomId": "general", "messageId": "m1", "flagged": true, "alreadyFlagged": true})
	})))
	c.Login("u@example.com", "pass")

	_, alreadyFlagged, err := c.FlagRoomMessage("general", "m1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !alreadyFlagged {
		t.Error("alreadyFlagged = false, want true")
	}
}

func TestHTTPDeleteBookmark_Success(t *testing.T) {
	var gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{})
	})))
	c.Login("u@example.com", "pass")

	if err := c.DeleteBookmark("bm-123"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/bookmarks/bm-123" {
		t.Errorf("path = %q, want /v1/bookmarks/bm-123", gotPath)
	}
}

func TestHTTPDeleteBookmark_NotFound(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 404, "NOT_FOUND", "bookmark not found")
	})))
	c.Login("u@example.com", "pass")

	err := c.DeleteBookmark("no-such-id")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.Code != "NOT_FOUND" {
		t.Errorf("Code = %q, want NOT_FOUND", apiErr.Code)
	}
}

// --- Follows ---

func TestHTTPGetFollowing_Success(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/follows" {
			t.Errorf("path = %q, want /v1/follows", r.URL.Path)
		}
		if r.URL.Query().Get("type") != "following" {
			t.Errorf("type = %q, want following", r.URL.Query().Get("type"))
		}
		writeOKWithCursor(t, w, []map[string]string{
			{"followId": "f1", "followerId": "uid-me", "followedId": "uid-them", "createdAt": "2026-01-01T00:00:00Z"},
		}, "f1")
	})))
	c.Login("u@example.com", "pass")

	follows, cursor, err := c.GetFollowing("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(follows) != 1 {
		t.Fatalf("len(follows) = %d, want 1", len(follows))
	}
	if follows[0].ID != "f1" {
		t.Errorf("ID = %q, want f1", follows[0].ID)
	}
	if follows[0].FollowerID != "uid-me" {
		t.Errorf("FollowerID = %q, want uid-me", follows[0].FollowerID)
	}
	if follows[0].FollowedID != "uid-them" {
		t.Errorf("FollowedID = %q, want uid-them", follows[0].FollowedID)
	}
	if cursor != "f1" {
		t.Errorf("cursor = %q, want f1", cursor)
	}
}

func TestHTTPGetFollowing_Cursor(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.URL.Query().Get("cursor")
		if got != "prev-cursor" {
			t.Errorf("cursor = %q, want prev-cursor", got)
		}
		writeOKWithCursor(t, w, []map[string]string{}, "")
	})))
	c.Login("u@example.com", "pass")

	_, _, err := c.GetFollowing("prev-cursor")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestHTTPFollow_Success(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/follows" {
			t.Errorf("method/path = %s %s, want POST /v1/follows", r.Method, r.URL.Path)
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["followedId"] != "uid-target" {
			t.Errorf("followedId = %q, want uid-target", body["followedId"])
		}
		writeOK(t, w, map[string]string{"followId": "new-follow-id"})
	})))
	c.Login("u@example.com", "pass")

	followID, err := c.Follow("uid-target")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if followID != "new-follow-id" {
		t.Errorf("followID = %q, want new-follow-id", followID)
	}
}

func TestHTTPFollow_Conflict(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 409, "CONFLICT", "already following")
	})))
	c.Login("u@example.com", "pass")

	_, err := c.Follow("uid-target")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.Code != "CONFLICT" {
		t.Errorf("Code = %q, want CONFLICT", apiErr.Code)
	}
}

func TestHTTPUnfollow_Success(t *testing.T) {
	var gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" {
			t.Errorf("method = %s, want DELETE", r.Method)
		}
		gotPath = r.URL.Path
		w.WriteHeader(200)
		w.Write([]byte(`{"data":{}}`))
	})))
	c.Login("u@example.com", "pass")

	err := c.Unfollow("follow-abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/follows/follow-abc" {
		t.Errorf("path = %q, want /v1/follows/follow-abc", gotPath)
	}
}

func TestHTTPUnfollow_NotFound(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 404, "NOT_FOUND", "follow not found")
	})))
	c.Login("u@example.com", "pass")

	err := c.Unfollow("no-such-follow")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.Code != "NOT_FOUND" {
		t.Errorf("Code = %q, want NOT_FOUND", apiErr.Code)
	}
}

func TestHTTPGetProfile_CountFields(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]interface{}{
			"userId":         "uid-123",
			"username":       "ragnar",
			"followersCount": 35,
			"followingCount": 45,
		})
	})))
	c.Login("u@example.com", "pass")

	user, err := c.GetProfile("ragnar")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if user.FollowersCount != 35 {
		t.Errorf("FollowersCount = %d, want 35", user.FollowersCount)
	}
	if user.FollowingCount != 45 {
		t.Errorf("FollowingCount = %d, want 45", user.FollowingCount)
	}
}

func TestHTTPGetOwnProfile_ParsesNewFields(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]interface{}{
			"userId":            "u42",
			"username":          "case",
			"websiteName":       "My Blog",
			"websiteImageUrl":   "https://example.com/img.png",
			"locationLatitude":  -33.9249,
			"locationLongitude": 18.4241,
		})
	}))

	user, err := c.GetOwnProfile()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if user.WebsiteName != "My Blog" {
		t.Errorf("WebsiteName = %q, want My Blog", user.WebsiteName)
	}
	if user.WebsiteImageUrl != "https://example.com/img.png" {
		t.Errorf("WebsiteImageUrl = %q, want https://example.com/img.png", user.WebsiteImageUrl)
	}
	if user.LocationLatitude != -33.9249 {
		t.Errorf("LocationLatitude = %v, want -33.9249", user.LocationLatitude)
	}
	if user.LocationLongitude != 18.4241 {
		t.Errorf("LocationLongitude = %v, want 18.4241", user.LocationLongitude)
	}
}

func TestHTTPGetSettings_ParsesMutedUsersByRoom(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/settings" {
			http.NotFound(w, r)
			return
		}
		writeOK(t, w, map[string]any{
			"mutedUsersByRoom": map[string][]string{
				"general": {"alice", "bob"},
			},
		})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := settings.MutedUsersByRoom["general"]; len(got) != 2 || got[0] != "alice" || got[1] != "bob" {
		t.Errorf("MutedUsersByRoom[general] = %v, want [alice bob]", got)
	}
}

func TestHTTPSettings_ShowGuildPostsInFeed_RoundTrips(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/settings" {
			http.NotFound(w, r)
			return
		}
		if r.Method == "PATCH" {
			json.NewDecoder(r.Body).Decode(&gotBody)
			writeOK(t, w, map[string]any{})
			return
		}
		writeOK(t, w, map[string]any{"showGuildPostsInFeed": false})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings.ShowGuildPostsInFeed {
		t.Error("ShowGuildPostsInFeed should parse as false from the response")
	}

	settings.ShowGuildPostsInFeed = true
	if err := c.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if gotBody["showGuildPostsInFeed"] != true {
		t.Errorf("PATCH body showGuildPostsInFeed = %v, want true", gotBody["showGuildPostsInFeed"])
	}
}

func TestHTTPSettings_ColorNicknames_RoundTrips(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/settings" {
			http.NotFound(w, r)
			return
		}
		if r.Method == "PATCH" {
			json.NewDecoder(r.Body).Decode(&gotBody)
			writeOK(t, w, map[string]any{})
			return
		}
		writeOK(t, w, map[string]any{"colorNicknames": true})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if !settings.ColorNicknames {
		t.Error("ColorNicknames should parse as true from the response")
	}

	settings.ColorNicknames = false
	if err := c.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if gotBody["colorNicknames"] != false {
		t.Errorf("PATCH body colorNicknames = %v, want false", gotBody["colorNicknames"])
	}
}

func TestHTTPSettings_Notifications_RoundTripsUnknownKeys(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/settings" {
			http.NotFound(w, r)
			return
		}
		if r.Method == "PATCH" {
			json.NewDecoder(r.Body).Decode(&gotBody)
			writeOK(t, w, map[string]any{})
			return
		}
		writeOK(t, w, map[string]any{"notifications": map[string]any{
			"bookmark":        true,
			"reply":           true,
			"poke":            false,
			"thread_reply":    false,
			"dm_message":      true,
			"event_cancelled": false,
			"future_thing":    "weird",
		}})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings.Notifications.EventCancelled {
		t.Error("EventCancelled should parse as false from the response")
	}

	settings.Notifications.Poke = true
	if err := c.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	got, ok := gotBody["notifications"].(map[string]any)
	if !ok {
		t.Fatalf("PATCH body notifications = %v, want object", gotBody["notifications"])
	}
	want := map[string]any{
		"bookmark":          true,
		"reply":             true,
		"poke":              true,
		"thread_reply":      false,
		"dm_message":        true,
		"event_starting":    true,
		"event_attending":   true,
		"event_rescheduled": true,
		"event_cancelled":   false,
		"future_thing":      "weird",
	}
	if len(got) != len(want) {
		t.Errorf("PATCH notifications has %d keys, want %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("PATCH notifications[%q] = %v, want %v", k, got[k], v)
		}
	}
}

func TestHTTPGetSettings_EventNotificationsDefaultTrue(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{"notifications": map[string]any{"bookmark": true}})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	n := settings.Notifications
	if !n.EventStarting || !n.EventAttending || !n.EventRescheduled || !n.EventCancelled {
		t.Errorf("absent event keys should default to true, got %+v", n)
	}
	if len(settings.OtherNotifications) != 0 {
		t.Errorf("OtherNotifications = %v, want empty", settings.OtherNotifications)
	}
}

func TestHTTPUpdateSettings_SendsMutedTopics(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/settings" {
			http.NotFound(w, r)
			return
		}
		if r.Method == "PATCH" {
			json.NewDecoder(r.Body).Decode(&gotBody)
			writeOK(t, w, map[string]any{})
			return
		}
		writeOK(t, w, map[string]any{"mutedTopics": []string{"crypto"}})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if len(settings.MutedTopics) != 1 || settings.MutedTopics[0] != "crypto" {
		t.Fatalf("MutedTopics parsed as %v, want [crypto]", settings.MutedTopics)
	}

	settings.MutedTopics = []string{"crypto", "sports"}
	if err := c.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	got, _ := gotBody["mutedTopics"].([]any)
	if len(got) != 2 || got[0] != "crypto" || got[1] != "sports" {
		t.Errorf("PATCH body mutedTopics = %v, want [crypto sports]", gotBody["mutedTopics"])
	}

	// Unblocking the last topic must still reach the server as [] (no omitempty).
	settings.MutedTopics = nil
	if err := c.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings (clear): %v", err)
	}
	if _, present := gotBody["mutedTopics"]; !present {
		t.Errorf("PATCH body omitted mutedTopics when clearing; want an empty array")
	}
	if got, _ := gotBody["mutedTopics"].([]any); len(got) != 0 {
		t.Errorf("PATCH body mutedTopics = %v, want []", gotBody["mutedTopics"])
	}
}

func TestHTTPUpdateSettings_SendsImagePixelSize(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/settings" || r.Method != "PATCH" {
			http.NotFound(w, r)
			return
		}
		gotBody = nil
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{})
	})))
	c.Login("u@example.com", "pass")

	if err := c.UpdateSettings(model.Settings{ImagePixelSize: "crisp"}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if gotBody["imagePixelSize"] != "crisp" {
		t.Errorf("PATCH body imagePixelSize = %v, want crisp", gotBody["imagePixelSize"])
	}

	// An account with no stored value must not get "" written back.
	if err := c.UpdateSettings(model.Settings{}); err != nil {
		t.Fatalf("UpdateSettings (empty): %v", err)
	}
	if _, present := gotBody["imagePixelSize"]; present {
		t.Errorf("PATCH body sent imagePixelSize = %v when empty; want omitted", gotBody["imagePixelSize"])
	}
}

func TestHTTPSettings_ImageColor_RoundTrips(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/settings" {
			http.NotFound(w, r)
			return
		}
		if r.Method == "PATCH" {
			gotBody = nil
			json.NewDecoder(r.Body).Decode(&gotBody)
			writeOK(t, w, map[string]any{})
			return
		}
		writeOK(t, w, map[string]any{"imageColor": true})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if !settings.ImageColor {
		t.Error("ImageColor should parse as true from the response")
	}

	if err := c.UpdateSettings(model.Settings{ImageColor: true}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if gotBody["imageColor"] != true {
		t.Errorf("PATCH body imageColor = %v, want true", gotBody["imageColor"])
	}

	// Switching back to monochrome must reach the server as an explicit false.
	if err := c.UpdateSettings(model.Settings{}); err != nil {
		t.Fatalf("UpdateSettings (false): %v", err)
	}
	if got, present := gotBody["imageColor"]; !present || got != false {
		t.Errorf("PATCH body imageColor = %v (present=%v), want explicit false", got, present)
	}
}

// --- Notes ---

func TestHTTPGetNotes_ParsesList(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/notes" {
			http.NotFound(w, r)
			return
		}
		writeOKWithCursor(t, w, []map[string]any{
			{
				"noteId":         "note-1",
				"authorId":       "uid-abc",
				"content":        "flatline is not death",
				"revisionNumber": 1,
				"deleted":        false,
				"createdAt":      "2026-04-16T11:22:55.390Z",
			},
			{
				"noteId":         "note-2",
				"authorId":       "uid-abc",
				"content":        "another note here",
				"revisionNumber": 2,
				"deleted":        false,
				"createdAt":      "2026-04-16T10:00:00.000Z",
			},
		}, "cursor-xyz")
	})))
	c.Login("u@example.com", "pass")

	notes, cursor, err := c.GetNotes("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(notes) != 2 {
		t.Fatalf("len(notes) = %d, want 2", len(notes))
	}
	if notes[0].ID != "note-1" {
		t.Errorf("ID = %q, want note-1", notes[0].ID)
	}
	if notes[0].Content != "flatline is not death" {
		t.Errorf("Content = %q, want 'flatline is not death'", notes[0].Content)
	}
	if notes[0].RevisionNumber != 1 {
		t.Errorf("RevisionNumber = %d, want 1", notes[0].RevisionNumber)
	}
	if notes[1].ID != "note-2" {
		t.Errorf("ID = %q, want note-2", notes[1].ID)
	}
	if cursor != "cursor-xyz" {
		t.Errorf("cursor = %q, want cursor-xyz", cursor)
	}
}

func TestHTTPGetNotes_WithCursor(t *testing.T) {
	var gotCursor string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCursor = r.URL.Query().Get("cursor")
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.Login("u@example.com", "pass")

	_, _, err := c.GetNotes("my-note-cursor")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotCursor != "my-note-cursor" {
		t.Errorf("cursor query param = %q, want my-note-cursor", gotCursor)
	}
}

func TestHTTPCreateNote(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/notes" {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(201)
		writeOK(t, w, map[string]string{"noteId": "note-new-1"})
	})))
	c.Login("u@example.com", "pass")

	note, err := c.CreateNote("my note content", []string{"journal"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if note.ID != "note-new-1" {
		t.Errorf("ID = %q, want note-new-1", note.ID)
	}
	if note.Content != "my note content" {
		t.Errorf("Content = %q, want 'my note content'", note.Content)
	}
	if gotBody["content"] != "my note content" {
		t.Errorf("request body content = %v, want 'my note content'", gotBody["content"])
	}
}

func TestHTTPUpdateNote(t *testing.T) {
	var gotBody map[string]any
	var gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PATCH" {
			http.NotFound(w, r)
			return
		}
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{})
	})))
	c.Login("u@example.com", "pass")

	err := c.UpdateNote("note-abc", "updated content", []string{"idea"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/notes/note-abc" {
		t.Errorf("PATCH path = %q, want /v1/notes/note-abc", gotPath)
	}
	if gotBody["content"] != "updated content" {
		t.Errorf("request body content = %v, want 'updated content'", gotBody["content"])
	}
}

func TestHTTPDeleteNote(t *testing.T) {
	var gotMethod, gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{})
	})))
	c.Login("u@example.com", "pass")

	err := c.DeleteNote("note-xyz")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "DELETE" {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
	if gotPath != "/v1/notes/note-xyz" {
		t.Errorf("path = %q, want /v1/notes/note-xyz", gotPath)
	}
}

// --- GetNote ---

func TestHTTPGetNote_ParsesSingleNote(t *testing.T) {
	var gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{
			"noteId":         "n1",
			"authorId":       "u1",
			"content":        "private thoughts",
			"topics":         []string{"idea"},
			"revisionNumber": 2,
			"deleted":        false,
			"createdAt":      "2025-06-01T10:00:00.000Z",
		})
	})))
	c.Login("u@example.com", "pass")

	note, err := c.GetNote("n1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/notes/n1" {
		t.Errorf("GET path = %q, want /v1/notes/n1", gotPath)
	}
	if note.ID != "n1" {
		t.Errorf("ID = %q, want n1", note.ID)
	}
	if note.RevisionNumber != 2 {
		t.Errorf("RevisionNumber = %d, want 2", note.RevisionNumber)
	}
}

// --- GetNoteRevision ---

func TestHTTPGetNoteRevision_UsesQueryParam(t *testing.T) {
	var gotURL string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.RequestURI()
		writeOK(t, w, map[string]any{
			"noteId":         "n1",
			"authorId":       "u1",
			"content":        "first draft",
			"revisionNumber": 1,
			"createdAt":      "2025-06-01T09:00:00.000Z",
		})
	})))
	c.Login("u@example.com", "pass")

	note, err := c.GetNoteRevision("n1", 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotURL != "/v1/notes/n1?revision=1" {
		t.Errorf("URL = %q, want /v1/notes/n1?revision=1", gotURL)
	}
	if note.RevisionNumber != 1 {
		t.Errorf("RevisionNumber = %d, want 1", note.RevisionNumber)
	}
}

// --- GetNoteRevisions ---

func TestHTTPGetNoteRevisions_ParsesList(t *testing.T) {
	var gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeOKWithCursor(t, w, []map[string]any{
			{"revisionNumber": 2, "content": "v2 content", "topics": []string{"idea"}, "createdAt": "2025-06-02T10:00:00.000Z"},
			{"revisionNumber": 1, "content": "v1 content", "topics": []string{}, "createdAt": "2025-06-01T09:00:00.000Z"},
		}, "")
	})))
	c.Login("u@example.com", "pass")

	revs, cursor, err := c.GetNoteRevisions("n1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/notes/n1/revisions" {
		t.Errorf("GET path = %q, want /v1/notes/n1/revisions", gotPath)
	}
	if len(revs) != 2 {
		t.Fatalf("len(revs) = %d, want 2", len(revs))
	}
	if revs[0].RevisionNumber != 2 {
		t.Errorf("revs[0].RevisionNumber = %d, want 2", revs[0].RevisionNumber)
	}
	if cursor != "" {
		t.Errorf("cursor = %q, want empty", cursor)
	}
}

func TestHTTPGetNoteRevisions_PassesCursor(t *testing.T) {
	var gotQuery string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.Login("u@example.com", "pass")

	_, _, err := c.GetNoteRevisions("n1", "cursor-abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotQuery, "cursor=cursor-abc") {
		t.Errorf("query = %q, want cursor=cursor-abc", gotQuery)
	}
}

// --- GetFollowers ---

func TestHTTPGetFollowers_UsesFollowersType(t *testing.T) {
	var gotQuery string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		writeOKWithCursor(t, w, []map[string]any{
			{"followId": "fw1", "followerId": "u2", "followedId": "u1", "followerUsername": "molly", "followedUsername": "case", "createdAt": "2025-01-01T00:00:00Z"},
		}, "")
	})))
	c.Login("u@example.com", "pass")

	follows, _, err := c.GetFollowers("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotQuery, "type=followers") {
		t.Errorf("query = %q, want type=followers", gotQuery)
	}
	if len(follows) != 1 {
		t.Fatalf("len(follows) = %d, want 1", len(follows))
	}
	if follows[0].FollowerUsername != "molly" {
		t.Errorf("FollowerUsername = %q, want molly", follows[0].FollowerUsername)
	}
}

// --- GetUserFollows ---

func TestHTTPGetUserFollows_PassesUserIDAndType(t *testing.T) {
	var gotQuery string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.Login("u@example.com", "pass")

	_, _, err := c.GetUserFollows("user-99", "following", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotQuery, "userId=user-99") {
		t.Errorf("query = %q, want userId=user-99", gotQuery)
	}
	if !strings.Contains(gotQuery, "type=following") {
		t.Errorf("query = %q, want type=following", gotQuery)
	}
}

// --- GetUserPosts ---

func TestHTTPGetUserPosts_BuildsCorrectPath(t *testing.T) {
	var gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeOKWithCursor(t, w, []map[string]any{
			{
				"postId": "p1", "authorId": "u1", "authorUsername": "neuromancer",
				"content": "hello", "topics": []string{}, "repliesCount": 0,
				"bookmarksCount": 0, "isPublic": true, "isNSFW": false,
				"deleted": false, "createdAt": "2025-01-01T12:00:00.000Z",
			},
		}, "")
	})))
	c.Login("u@example.com", "pass")

	posts, _, err := c.GetUserPosts("neuromancer", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/users/neuromancer/posts" {
		t.Errorf("path = %q, want /v1/users/neuromancer/posts", gotPath)
	}
	if len(posts) != 1 {
		t.Fatalf("len(posts) = %d, want 1", len(posts))
	}
}

// --- GetUserReplies ---

func TestHTTPGetUserReplies_BuildsCorrectPath(t *testing.T) {
	var gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeOKWithCursor(t, w, []map[string]any{
			{
				"replyId": "r1", "postId": "p1", "authorId": "u1",
				"authorUsername": "neuromancer", "content": "a reply",
				"parentReplyId": "", "createdAt": "2025-01-01T12:00:00.000Z",
			},
		}, "")
	})))
	c.Login("u@example.com", "pass")

	replies, _, err := c.GetUserReplies("neuromancer", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/users/neuromancer/replies" {
		t.Errorf("path = %q, want /v1/users/neuromancer/replies", gotPath)
	}
	if len(replies) != 1 {
		t.Fatalf("len(replies) = %d, want 1", len(replies))
	}
	if replies[0].AuthorUsername != "neuromancer" {
		t.Errorf("AuthorUsername = %q, want neuromancer", replies[0].AuthorUsername)
	}
}

// --- Watch ---

func TestHTTPGetWatches_ReturnsList(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/watches" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		writeOKWithCursor(t, w, []map[string]any{
			{"id": "uid_p1", "postId": "p1", "createdAt": "2025-01-01T12:00:00.000Z"},
			{"id": "uid_p2", "postId": "p2", "createdAt": "2025-01-02T08:00:00.000Z"},
		}, "")
	})))
	c.Login("u@example.com", "pass")

	watches, cursor, err := c.GetWatches("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cursor != "" {
		t.Errorf("cursor = %q, want empty", cursor)
	}
	if len(watches) != 2 {
		t.Fatalf("len(watches) = %d, want 2", len(watches))
	}
	if watches[0].PostID != "p1" {
		t.Errorf("watches[0].PostID = %q, want p1", watches[0].PostID)
	}
	if watches[1].PostID != "p2" {
		t.Errorf("watches[1].PostID = %q, want p2", watches[1].PostID)
	}
}

func TestHTTPGetWatches_UsesCursor(t *testing.T) {
	var gotQuery string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		writeOKWithCursor(t, w, []map[string]any{}, "")
	})))
	c.Login("u@example.com", "pass")

	c.GetWatches("abc123")
	if !strings.Contains(gotQuery, "cursor=abc123") {
		t.Errorf("query = %q, want cursor=abc123", gotQuery)
	}
}

func TestHTTPWatchPost_CallsCorrectEndpoint(t *testing.T) {
	var gotMethod, gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{"watching": true})
	})))
	c.Login("u@example.com", "pass")

	if err := c.WatchPost("p42"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "POST" {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/v1/posts/p42/watch" {
		t.Errorf("path = %q, want /v1/posts/p42/watch", gotPath)
	}
}

func TestHTTPPoke_CallsCorrectEndpoint(t *testing.T) {
	var gotMethod, gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{"userId": "u1", "username": "alice", "poked": true})
	})))
	c.Login("u@example.com", "pass")

	if err := c.Poke("alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "POST" {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/v1/users/alice/poke" {
		t.Errorf("path = %q, want /v1/users/alice/poke", gotPath)
	}
}

func TestHTTPPoke_RateLimited(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many pokes")
	})))
	c.Login("u@example.com", "pass")

	err := c.Poke("alice")
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429", apiErr.Status)
	}
}

func TestHTTPEditPost_CallsCorrectEndpoint(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	err := c.EditPost("p1", "corrected content", "New Title", []string{"go", "cli"}, true, false, "", nil, false, nil, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "PATCH" {
		t.Errorf("method = %q, want PATCH", gotMethod)
	}
	if gotPath != "/v1/posts/p1" {
		t.Errorf("path = %q, want /v1/posts/p1", gotPath)
	}
	if gotBody["content"] != "corrected content" {
		t.Errorf("content = %v, want %q", gotBody["content"], "corrected content")
	}
	if gotBody["title"] != "New Title" {
		t.Errorf("title = %v, want %q", gotBody["title"], "New Title")
	}
}

// TestHTTPEditPost_SendsEmptyTitleToClear confirms the wire request has no
// omitempty on Title — the API documents sending "" to clear an existing
// title, and createPostRequest's omitempty (a different struct, reused
// nowhere here) would silently drop that intent if it were reused for edits.
func TestHTTPEditPost_SendsEmptyTitleToClear(t *testing.T) {
	var gotBody map[string]any
	sawTitleKey := false
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sawTitleKey = strings.Contains(string(raw), `"title"`)
		json.Unmarshal(raw, &gotBody)
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	if err := c.EditPost("p1", "content", "", nil, false, false, "", nil, false, nil, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !sawTitleKey {
		t.Fatal(`request body missing "title" key — omitempty would drop an intentionally-cleared title`)
	}
	if gotBody["title"] != "" {
		t.Errorf("title = %v, want empty string", gotBody["title"])
	}
	if cw, ok := gotBody["contentWarning"]; !ok || cw != "" {
		t.Errorf("contentWarning = %v (present=%v), want empty string so the API clears it", cw, ok)
	}
}

func TestHTTPCreatePost_SendsAttachment(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	attachment := &model.Attachment{Type: "gif", Src: "https://example.com/pic.gif", Width: 100, Height: 80}
	if _, err := c.CreatePost("content", "", "", nil, false, false, false, "", attachment, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	attachments, ok := gotBody["attachments"].([]any)
	if !ok || len(attachments) != 1 {
		t.Fatalf("attachments = %v, want a single-element array", gotBody["attachments"])
	}
	att, _ := attachments[0].(map[string]any)
	if att["type"] != "gif" || att["src"] != "https://example.com/pic.gif" || att["width"] != float64(100) || att["height"] != float64(80) {
		t.Errorf("attachment = %v, want type=gif src=https://example.com/pic.gif width=100 height=80", att)
	}
}

func TestHTTPCreatePost_NoAttachmentURL_OmitsAttachments(t *testing.T) {
	var gotBody map[string]any
	sawAttachmentsKey := false
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sawAttachmentsKey = strings.Contains(string(raw), `"attachments"`)
		json.Unmarshal(raw, &gotBody)
		writeOK(t, w, map[string]any{"postId": "p1"})
	})))
	c.Login("u@example.com", "pass")

	if _, err := c.CreatePost("content", "", "", nil, false, false, false, "", nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sawAttachmentsKey {
		t.Fatal(`request body has "attachments" key with no attachment to send`)
	}
}

// TestHTTPEditPost_AttachmentTouched covers the states EditPost's
// attachmentTouched/attachments pair can produce on the wire: untouched
// (field omitted, existing attachments left alone), touched+empty (field
// sent as [], clearing them), touched+one (field sent as a one-element
// array, replacing them), and touched+multiple (the shape a caller sends to
// preserve an unrelated attachment — e.g. audio — alongside a new one,
// since the API replaces the whole array).
func TestHTTPEditPost_AttachmentTouched(t *testing.T) {
	cases := []struct {
		name              string
		attachments       []model.Attachment
		attachmentTouched bool
		wantKeyPresent    bool
		wantLen           int
	}{
		{"untouched omits the field", nil, false, false, 0},
		{"touched+empty clears", nil, true, true, 0},
		{"touched+one sets", []model.Attachment{{Type: "image", Src: "https://example.com/pic.png", Width: 100, Height: 100}}, true, true, 1},
		{"touched+multiple preserves both", []model.Attachment{
			{Type: "audio", Src: "https://youtu.be/x", Origin: "youtube", Artist: "a", Title: "t"},
			{Type: "image", Src: "https://example.com/pic.png", Width: 100, Height: 100},
		}, true, true, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody map[string]any
			sawKey := false
			c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				sawKey = strings.Contains(string(raw), `"attachments"`)
				json.Unmarshal(raw, &gotBody)
				writeOK(t, w, map[string]any{"postId": "p1"})
			})))
			c.Login("u@example.com", "pass")

			if err := c.EditPost("p1", "content", "title", nil, false, false, "", tc.attachments, tc.attachmentTouched, nil, false); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if sawKey != tc.wantKeyPresent {
				t.Fatalf(`"attachments" key present = %v, want %v`, sawKey, tc.wantKeyPresent)
			}
			if !tc.wantKeyPresent {
				return
			}
			attachments, _ := gotBody["attachments"].([]any)
			if len(attachments) != tc.wantLen {
				t.Errorf("attachments = %v, want len %d", gotBody["attachments"], tc.wantLen)
			}
		})
	}
}

func TestHTTPEditPost_Forbidden(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusForbidden, "FORBIDDEN", "outside edit window")
	})))
	c.Login("u@example.com", "pass")

	err := c.EditPost("p1", "content", "title", nil, false, false, "", nil, false, nil, false)
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusForbidden {
		t.Errorf("status = %d, want 403", apiErr.Status)
	}
}

func TestHTTPEditReply_CallsCorrectEndpoint(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		writeOK(t, w, map[string]any{"replyId": "r1"})
	})))
	c.Login("u@example.com", "pass")

	err := c.EditReply("r1", "corrected reply")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "PATCH" {
		t.Errorf("method = %q, want PATCH", gotMethod)
	}
	if gotPath != "/v1/replies/r1" {
		t.Errorf("path = %q, want /v1/replies/r1", gotPath)
	}
	if gotBody["content"] != "corrected reply" {
		t.Errorf("content = %v, want %q", gotBody["content"], "corrected reply")
	}
}

func TestHTTPUnwatchPost_CallsCorrectEndpoint(t *testing.T) {
	var gotMethod, gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{"watching": false})
	})))
	c.Login("u@example.com", "pass")

	if err := c.UnwatchPost("p42"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "DELETE" {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
	if gotPath != "/v1/posts/p42/watch" {
		t.Errorf("path = %q, want /v1/posts/p42/watch", gotPath)
	}
}

// --- Search ---

func TestHTTPSearch_ParsesGroupedPreview(t *testing.T) {
	var gotURL string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeOK(t, w, map[string]any{
			"users": []map[string]any{
				{"userId": "u1", "username": "neuromancer"},
			},
			"posts": []map[string]any{
				{"postId": "p1", "authorId": "u2", "authorUsername": "molly", "content": "street samurai"},
			},
			"replies": []map[string]any{
				{"replyId": "r1", "postId": "p1", "authorId": "u3", "authorUsername": "wintermute", "content": "i arrange things"},
			},
		})
	}))

	preview, err := c.Search("matrix")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotURL, "type=all") || !strings.Contains(gotURL, "q=matrix") {
		t.Errorf("unexpected request URL: %s", gotURL)
	}
	if len(preview.Users) != 1 || preview.Users[0].Username != "neuromancer" {
		t.Errorf("unexpected users: %+v", preview.Users)
	}
	if len(preview.Posts) != 1 || preview.Posts[0].ID != "p1" || preview.Posts[0].AuthorUsername != "molly" {
		t.Errorf("unexpected posts: %+v", preview.Posts)
	}
	if len(preview.Replies) != 1 || preview.Replies[0].ID != "r1" || preview.Replies[0].AuthorUsername != "wintermute" {
		t.Errorf("unexpected replies: %+v", preview.Replies)
	}
}

// TestHTTPSearch_ParsesNumericCreatedAt guards against a real bug: GET
// /v1/search returns createdAt as a numeric epoch-ms value (at least for user
// hits), diverging from every other user/post/reply-returning endpoint, which
// use RFC3339 strings. Discovered via live testing against the real API.
func TestHTTPSearch_ParsesNumericCreatedAt(t *testing.T) {
	const epochMs = 1700000000000
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{
			"users": []map[string]any{
				{"userId": "u1", "username": "neuromancer", "createdAt": epochMs},
			},
			"posts": []map[string]any{
				{"postId": "p1", "authorId": "u2", "authorUsername": "molly", "content": "street samurai", "createdAt": epochMs},
			},
			"replies": []map[string]any{
				{"replyId": "r1", "postId": "p1", "authorId": "u3", "authorUsername": "wintermute", "content": "i arrange things", "createdAt": epochMs},
			},
		})
	}))

	preview, err := c.Search("matrix")
	if err != nil {
		t.Fatalf("unexpected error decoding numeric createdAt: %v", err)
	}
	want := time.UnixMilli(epochMs).UTC()
	if len(preview.Users) != 1 || !preview.Users[0].CreatedAt.Equal(want) {
		t.Errorf("user CreatedAt = %v, want %v", preview.Users[0].CreatedAt, want)
	}
	if len(preview.Posts) != 1 || !preview.Posts[0].CreatedAt.Equal(want) {
		t.Errorf("post CreatedAt = %v, want %v", preview.Posts[0].CreatedAt, want)
	}
	if len(preview.Replies) != 1 || !preview.Replies[0].CreatedAt.Equal(want) {
		t.Errorf("reply CreatedAt = %v, want %v", preview.Replies[0].CreatedAt, want)
	}
}

// TestHTTPSearchPosts_ParsesNumericCreatedAt confirms the fix also covers the
// paginated typed-search path (fetchPage + wirePostToModel), not just the
// grouped type=all preview's bespoke unmarshaling.
func TestHTTPSearchPosts_ParsesNumericCreatedAt(t *testing.T) {
	const epochMs = 1700000000000
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOKWithCursor(t, w, []map[string]any{
			{"postId": "p1", "authorId": "u1", "authorUsername": "case", "content": "flatline", "createdAt": epochMs},
		}, "")
	}))

	posts, _, err := c.SearchPosts("flatline", "")
	if err != nil {
		t.Fatalf("unexpected error decoding numeric createdAt: %v", err)
	}
	want := time.UnixMilli(epochMs).UTC()
	if len(posts) != 1 || !posts[0].CreatedAt.Equal(want) {
		t.Errorf("post CreatedAt = %v, want %v", posts[0].CreatedAt, want)
	}
}

// TestHTTPSearch_ParsesFirestoreTimestampObject guards against a second
// createdAt shape observed live: a raw Firestore Timestamp object instead of
// a string or a plain number.
func TestHTTPSearch_ParsesFirestoreTimestampObject(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{
			"users": []map[string]any{},
			"posts": []map[string]any{
				{"postId": "p1", "authorId": "u1", "authorUsername": "case", "content": "flatline",
					"createdAt": map[string]any{"_seconds": 1700000000, "_nanoseconds": 0}},
			},
			"replies": []map[string]any{},
		})
	}))

	preview, err := c.Search("flatline")
	if err != nil {
		t.Fatalf("unexpected error decoding a Firestore timestamp object: %v", err)
	}
	want := time.Unix(1700000000, 0).UTC()
	if len(preview.Posts) != 1 || !preview.Posts[0].CreatedAt.Equal(want) {
		t.Errorf("post CreatedAt = %v, want %v", preview.Posts[0].CreatedAt, want)
	}
}

// TestHTTPSearch_UnrecognizedCreatedAtShape_DoesNotFail guards against a
// third, still-unknown shape: decoding must degrade gracefully (empty
// timestamp on that one hit) rather than failing the whole search response.
func TestHTTPSearch_UnrecognizedCreatedAtShape_DoesNotFail(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{
			"users": []map[string]any{},
			"posts": []map[string]any{
				{"postId": "p1", "authorId": "u1", "authorUsername": "case", "content": "flatline",
					"createdAt": []int{1, 2, 3}},
			},
			"replies": []map[string]any{},
		})
	}))

	preview, err := c.Search("flatline")
	if err != nil {
		t.Fatalf("expected search to succeed despite an unrecognized createdAt shape, got: %v", err)
	}
	if len(preview.Posts) != 1 || preview.Posts[0].ID != "p1" {
		t.Fatalf("expected the post to still decode: %+v", preview.Posts)
	}
	if !preview.Posts[0].CreatedAt.IsZero() {
		t.Errorf("expected zero-value CreatedAt for an unrecognized shape, got %v", preview.Posts[0].CreatedAt)
	}
}

func TestHTTPSearchPosts_ParsesResultsAndCursor(t *testing.T) {
	var gotURL string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{
			{"postId": "p1", "authorId": "u1", "authorUsername": "case", "content": "flatline"},
		}, "1")
	}))

	posts, cursor, err := c.SearchPosts("flatline", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotURL, "type=posts") || !strings.Contains(gotURL, "q=flatline") {
		t.Errorf("unexpected request URL: %s", gotURL)
	}
	if strings.Contains(gotURL, "page=") {
		t.Errorf("first page should not include a page param: %s", gotURL)
	}
	if len(posts) != 1 || posts[0].ID != "p1" {
		t.Errorf("unexpected posts: %+v", posts)
	}
	if cursor != "1" {
		t.Errorf("cursor = %q, want %q", cursor, "1")
	}
}

func TestHTTPSearchPosts_SendsPageParamForCursor(t *testing.T) {
	var gotURL string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{}, "")
	}))

	c.SearchPosts("flatline", "1") //nolint:errcheck,dogsled
	if !strings.Contains(gotURL, "page=1") {
		t.Errorf("expected page=1 in URL, got: %s", gotURL)
	}
	if strings.Contains(gotURL, "cursor=") {
		t.Errorf("search pagination should use 'page', not 'cursor': %s", gotURL)
	}
}

func TestHTTPSearchReplies_ParsesResults(t *testing.T) {
	var gotURL string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{
			{"replyId": "r1", "postId": "p1", "authorId": "u1", "authorUsername": "molly", "content": "don't stare"},
		}, "")
	}))

	replies, cursor, err := c.SearchReplies("stare", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotURL, "type=replies") {
		t.Errorf("unexpected request URL: %s", gotURL)
	}
	if len(replies) != 1 || replies[0].ID != "r1" || replies[0].PostID != "p1" {
		t.Errorf("unexpected replies: %+v", replies)
	}
	if cursor != "" {
		t.Errorf("expected empty (exhausted) cursor, got %q", cursor)
	}
}

func TestHTTPSearchUsers_ParsesResults(t *testing.T) {
	var gotURL string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeOKWithCursor(t, w, []map[string]any{
			{"userId": "u1", "username": "wintermute", "followersCount": 42},
		}, "")
	}))

	users, _, err := c.SearchUsers("wintermute", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotURL, "type=users") {
		t.Errorf("unexpected request URL: %s", gotURL)
	}
	if len(users) != 1 || users[0].Username != "wintermute" || users[0].FollowersCount != 42 {
		t.Errorf("unexpected users: %+v", users)
	}
}

func TestHTTPGetGuild_ApprenticeCountDefaultsToZeroWhenAbsent(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{
			"id": "g1", "name": "Night Owls", "slug": "night-owls", "memberCount": 10,
		})
	}))

	g, err := c.GetGuild("night-owls")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.ApprenticeCount != 0 {
		t.Errorf("ApprenticeCount = %d, want 0 when absent from response", g.ApprenticeCount)
	}
}

func TestHTTPGetGuild_ParsesApprenticeCountAndRole(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{
			"id": "g1", "name": "Night Owls", "slug": "night-owls", "memberCount": 10,
			"apprenticeCount": 7, "isMember": true, "role": "apprentice",
		})
	}))

	g, err := c.GetGuild("night-owls")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.ApprenticeCount != 7 {
		t.Errorf("ApprenticeCount = %d, want 7", g.ApprenticeCount)
	}
	if g.Role != "apprentice" {
		t.Errorf("Role = %q, want apprentice", g.Role)
	}
}

func TestHTTPGetUserGuilds_ParsesMembershipsIncludingApprentice(t *testing.T) {
	var gotPath string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeOKWithCursor(t, w, []map[string]any{
			{"guildId": "g1", "slug": "night-owls", "name": "Night Owls", "icon": "🦉", "role": "member", "joinedAt": "2026-03-27T10:12:01.516Z"},
			{"guildId": "g2", "slug": "deep-divers", "name": "Deep Divers", "icon": "🐳", "role": "apprentice", "joinedAt": "2026-05-02T18:44:12.004Z"},
		}, "")
	}))

	memberships, err := c.GetUserGuilds("neuromancer")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v1/users/neuromancer/guilds" {
		t.Errorf("unexpected path: %s", gotPath)
	}
	if len(memberships) != 2 {
		t.Fatalf("len(memberships) = %d, want 2", len(memberships))
	}
	if memberships[0].Role != "member" || memberships[1].Role != "apprentice" {
		t.Errorf("unexpected roles: %+v", memberships)
	}
}

func TestHTTPGetUserGuilds_NotFound(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "no such user")
	}))

	_, err := c.GetUserGuilds("nobody")
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", apiErr.Status)
	}
}

func TestHTTPJoinGuild_ReturnsMemberRole(t *testing.T) {
	var gotPath, gotMethod string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		writeOK(t, w, map[string]any{"guildId": "g1", "role": "member"})
	}))

	role, err := c.JoinGuild("night-owls")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/guilds/night-owls/join" {
		t.Errorf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if role != "member" {
		t.Errorf("role = %q, want member", role)
	}
}

func TestHTTPJoinGuild_ReturnsApprenticeRole(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, map[string]any{"guildId": "g1", "role": "apprentice"})
	}))

	role, err := c.JoinGuild("night-owls")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if role != "apprentice" {
		t.Errorf("role = %q, want apprentice", role)
	}
}

func TestHTTPJoinGuild_Conflict(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusConflict, "ALREADY_APPRENTICE", "already holding 5 apprenticeships")
	}))

	_, err := c.JoinGuild("night-owls")
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusConflict {
		t.Errorf("status = %d, want 409", apiErr.Status)
	}
}

func TestHTTPPromoteGuild_ReturnsRole(t *testing.T) {
	var gotPath, gotMethod string
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		writeOK(t, w, map[string]any{"guildId": "g1", "role": "member"})
	}))

	role, err := c.PromoteGuild("deep-divers")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/guilds/deep-divers/promote" {
		t.Errorf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if role != "member" {
		t.Errorf("role = %q, want member", role)
	}
}

func TestHTTPPromoteGuild_ForbiddenWhenFounderOfCurrentBadge(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusForbidden, "FORBIDDEN", "founder must leave or hand over on the web first")
	}))

	_, err := c.PromoteGuild("deep-divers")
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusForbidden {
		t.Errorf("status = %d, want 403", apiErr.Status)
	}
}

func TestHTTPPromoteGuild_NotFoundWhenNotInGuild(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "not in this guild")
	}))

	_, err := c.PromoteGuild("deep-divers")
	apiErr, ok := asAPIError(err)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", apiErr.Status)
	}
}

func TestDoRequest_DebugLogIsMetadataOnly(t *testing.T) {
	var buf strings.Builder
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":{"code":"boom","message":"server broke"}}`))
	})).WithDebug(true)

	c.Login("someone@example.com", "SECRET-PW")
	c.Search("SECRET-TERM")

	down := httptest.NewServer(http.NotFoundHandler())
	down.Close() // request fails at connect time: *url.Error carries the full URL
	api.NewHTTPClientForTesting(down.URL, down.Client()).WithDebug(true).Search("SECRET-NET")

	got := buf.String()
	for _, want := range []string{"api: POST /v1/auth/login -> 500", "api: GET /v1/search -> 500", "server broke", "connection refused"} {
		if !strings.Contains(got, want) {
			t.Errorf("log missing %q:\n%s", want, got)
		}
	}
	for _, secret := range []string{"SECRET-PW", "SECRET-TERM", "SECRET-NET", "someone@example.com"} {
		if strings.Contains(got, secret) {
			t.Errorf("log leaks %q:\n%s", secret, got)
		}
	}
}

func TestHTTPCreatePost_SendsRepliesDisabled(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &gotBody)
		writeOK(t, w, map[string]any{"postId": "new-post-1"})
	})))
	c.Login("u@example.com", "pass") //nolint:errcheck

	post, err := c.CreatePost("body", "", "", nil, false, false, true, "", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotBody["repliesDisabled"] != true {
		t.Errorf("request body repliesDisabled = %v, want true", gotBody["repliesDisabled"])
	}
	if !post.RepliesDisabled {
		t.Error("returned post.RepliesDisabled = false, want true")
	}
}

// --- account state (API v0.9.7) ---

const (
	msgAccountDeleted  = "Account is deleted"
	msgDeletionPending = "Account is scheduled for deletion. Sign in again to keep it."
)

func TestAccountBlocked_Login(t *testing.T) {
	cases := []struct {
		code, msg string
		want      api.AccountState
	}{
		{"BANNED", "Account banned", api.AccountBanned},
		{"FORBIDDEN", msgAccountDeleted, api.AccountDeleted},
		{"FORBIDDEN", msgDeletionPending, api.AccountDeletionPending},
	}
	for _, tc := range cases {
		c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeErr(w, 403, tc.code, tc.msg)
		}))
		_, err := c.Login("u@example.com", "pw")
		state, ok := api.AccountBlocked(err)
		if !ok || state != tc.want {
			t.Errorf("%s %q: AccountBlocked = %q, %v; want %q, true", tc.code, tc.msg, state, ok, tc.want)
		}
		if !errors.Is(err, api.ErrUnauthorized) {
			t.Errorf("%s %q: errors.Is(err, ErrUnauthorized) = false, want true", tc.code, tc.msg)
		}
	}
}

func TestAccountBlocked_OrdinaryForbidden(t *testing.T) {
	refreshCalls := 0
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/refresh" {
			refreshCalls++
		}
		writeErr(w, 403, "FORBIDDEN", "You can only edit your own posts")
	}))
	_, _, err := c.GetFeed("")
	if _, ok := api.AccountBlocked(err); ok {
		t.Error("ordinary FORBIDDEN reported as account-blocked")
	}
	if errors.Is(err, api.ErrUnauthorized) {
		t.Error("ordinary FORBIDDEN matches ErrUnauthorized")
	}
	if refreshCalls != 0 {
		t.Errorf("refresh called %d times for an ordinary FORBIDDEN, want 0", refreshCalls)
	}
}

func TestAccountBlocked_BannedMidSession(t *testing.T) {
	refreshCalls := 0
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/refresh" {
			refreshCalls++
		}
		writeErr(w, 403, "BANNED", "Account banned")
	}))
	_, _, err := c.GetFeed("")
	if state, ok := api.AccountBlocked(err); !ok || state != api.AccountBanned {
		t.Errorf("AccountBlocked = %q, %v; want banned, true", state, ok)
	}
	if refreshCalls != 0 {
		t.Errorf("refresh called %d times for BANNED, want 0", refreshCalls)
	}
}

func TestAccountBlocked_StartupRefresh(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 403, "BANNED", "Account banned")
	}))
	_, err := c.LoginWithRefreshToken("saved")
	if state, ok := api.AccountBlocked(err); !ok || state != api.AccountBanned {
		t.Errorf("AccountBlocked = %q, %v; want banned, true", state, ok)
	}
}

// An expired idToken turns the first request into a 401; the refresh it
// triggers is what reports the account state, and that must not be replaced
// by a plain ErrUnauthorized.
func TestAccountBlocked_ExpiredTokenThenBlockedRefresh(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/refresh" {
			writeErr(w, 403, "FORBIDDEN", msgAccountDeleted)
			return
		}
		writeErr(w, 401, "UNAUTHORIZED", "token expired")
	}))
	_, _, err := c.GetFeed("")
	if state, ok := api.AccountBlocked(err); !ok || state != api.AccountDeleted {
		t.Errorf("AccountBlocked = %q, %v; want deleted, true", state, ok)
	}
}

// "Account is deleted" from a regular endpoint can be about someone else's
// account. Only a refresh that fails the same way makes it the caller's own.
func TestAccountBlocked_DeletedTargetAccount(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/refresh" {
			writeOK(t, w, map[string]string{"idToken": "new", "rtdbToken": "rtdb"})
			return
		}
		writeErr(w, 403, "FORBIDDEN", msgAccountDeleted)
	}))
	_, _, err := c.GetFeed("")
	if _, ok := api.AccountBlocked(err); ok {
		t.Error("another account's deletion reported as the caller's own")
	}
	if errors.Is(err, api.ErrUnauthorized) {
		t.Error("another account's deletion matches ErrUnauthorized")
	}
	apiErr, ok := asAPIError(err)
	if !ok || apiErr.Status != 403 || apiErr.Message != msgAccountDeleted {
		t.Errorf("err = %v, want the original 403 FORBIDDEN", err)
	}
}

func TestAccountBlocked_DeletedConfirmedByRefresh(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 403, "FORBIDDEN", msgAccountDeleted)
	}))
	_, _, err := c.GetFeed("")
	if state, ok := api.AccountBlocked(err); !ok || state != api.AccountDeleted {
		t.Errorf("AccountBlocked = %q, %v; want deleted, true", state, ok)
	}
}

// The TUI reads hideAudioInFeed and sends back what it read, so a save from
// the TUI never resets the value set on the website.
func TestHTTPSettings_HideAudioInFeed_RoundTrips(t *testing.T) {
	var gotBody map[string]any
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PATCH" {
			json.NewDecoder(r.Body).Decode(&gotBody)
			writeOK(t, w, map[string]any{})
			return
		}
		writeOK(t, w, map[string]any{"hideAudioInFeed": true})
	})))
	c.Login("u@example.com", "pass")

	settings, err := c.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if !settings.HideAudioInFeed {
		t.Fatal("HideAudioInFeed should parse as true from the response")
	}
	if err := c.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if gotBody["hideAudioInFeed"] != true {
		t.Errorf("PATCH body hideAudioInFeed = %v, want true sent back untouched", gotBody["hideAudioInFeed"])
	}
}

func TestHTTPGetJukebox_Query(t *testing.T) {
	cases := []struct {
		genre, cursor string
		want          string
	}{
		{"", "", "audio=1&limit=20"},
		{"  ambient ", "", "genre=ambient&limit=20"},
		{"R&B", "c1", "cursor=c1&genre=R%26B&limit=20"},
	}
	for _, tc := range cases {
		var gotQuery string
		c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query().Encode()
			if r.URL.Path != "/v1/posts" {
				t.Errorf("path = %s, want /v1/posts", r.URL.Path)
			}
			writeOKWithCursor(t, w, []any{}, "")
		}))
		if _, _, err := c.GetJukebox(tc.genre, tc.cursor); err != nil {
			t.Fatalf("GetJukebox(%q, %q): %v", tc.genre, tc.cursor, err)
		}
		if gotQuery != tc.want {
			t.Errorf("GetJukebox(%q, %q) query = %q, want %q", tc.genre, tc.cursor, gotQuery, tc.want)
		}
	}
}

func TestHTTPGetJukebox_DecodesCover(t *testing.T) {
	c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOKWithCursor(t, w, []any{map[string]any{
			"id": "p1",
			"attachments": []any{map[string]any{
				"type": "audio", "src": "https://latex.gg/share/x.mp3", "origin": "latex",
				"cover": "https://bunker.cyberspace.online/c.webp",
			}},
		}}, "")
	}))
	posts, _, err := c.GetJukebox("", "")
	if err != nil {
		t.Fatalf("GetJukebox: %v", err)
	}
	if len(posts) != 1 || len(posts[0].Attachments) != 1 {
		t.Fatalf("posts = %#v, want one post with one attachment", posts)
	}
	if got := posts[0].Attachments[0].Cover; got != "https://bunker.cyberspace.online/c.webp" {
		t.Errorf("Cover = %q, want the bunker URL", got)
	}
}

// --- C-Mail message delete (API v0.9.8) ---

func TestHTTPDeleteMessage_Success(t *testing.T) {
	var gotMethod, gotPath string
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		writeOK(t, w, map[string]any{"conversationId": "c1", "messageId": "m1", "deleted": true})
	})))
	c.Login("u@example.com", "pass")

	if err := c.DeleteMessage("c1", "m1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != "DELETE" {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
	if gotPath != "/v1/cmail/c1/messages/m1" {
		t.Errorf("path = %q, want /v1/cmail/c1/messages/m1", gotPath)
	}
}

func TestHTTPDeleteMessage_AlreadyDeletedReturnsError(t *testing.T) {
	c := newClient(t, loginHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":{"code":"CONFLICT","message":"Message already deleted"}}`))
	})))
	c.Login("u@example.com", "pass")

	if err := c.DeleteMessage("c1", "m1"); err == nil {
		t.Fatal("expected an error for 409, got nil")
	}
}

func TestHTTPGetMessages_ParsesDeleted(t *testing.T) {
	c := newClient(t, authHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOK(t, w, []map[string]any{
			{"id": "m1", "senderId": "u1", "senderUsername": "case", "content": "[DELETED]", "timestamp": 1700000001000, "deleted": true},
			{"id": "m2", "senderId": "u2", "senderUsername": "molly", "content": "hey", "timestamp": 1700000002000},
		})
	})))
	c.LoginWithRefreshToken("tok")
	msgs, err := c.GetMessages("c1", 50, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !msgs[0].Deleted || msgs[0].Body != "[DELETED]" {
		t.Errorf("msgs[0] = %+v, want Deleted=true Body=[DELETED]", msgs[0])
	}
	if msgs[1].Deleted {
		t.Error("msgs[1].Deleted = true, want false")
	}
}

func TestHTTPSubscribeDMs_PutParsesDeleted(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "put", `{"path":"/msg1","data":{"senderId":"u1","senderUsername":"case","content":"[DELETED]","timestamp":1700000001000,"deleted":true}}`)
	}))
	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}
	defer cancel()

	select {
	case msg := <-ch:
		if msg.ID != "msg1" || !msg.Deleted || msg.From.Username != "case" {
			t.Errorf("msg = %+v, want ID=msg1 Deleted=true From=case", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeDMs_PatchDeleteDeliversMergeSignal mirrors the cIRC test:
// a delete patch carries no sender/timestamp, so only {ID, Deleted} is sent.
func TestHTTPSubscribeDMs_PatchDeleteDeliversMergeSignal(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "patch", `{"path":"/msg1","data":{"content":"[DELETED]","deleted":true}}`)
	}))
	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if msg.ID != "msg1" || !msg.Deleted {
			t.Errorf("msg = %+v, want ID=msg1 Deleted=true", msg)
		}
		if msg.From.Username != "" || msg.Body != "" {
			t.Errorf("expected only {ID, Deleted} set, got From=%+v Body=%q", msg.From, msg.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// TestHTTPSubscribeDMs_NonDeleteAndRootPatchesIgnored: a patch that isn't a
// delete, and a root-level patch (which would yield an empty message ID),
// are both skipped; the following put still arrives.
func TestHTTPSubscribeDMs_NonDeleteAndRootPatchesIgnored(t *testing.T) {
	c, _ := newClientWithRTDB(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		writeSSEEvent(w, "patch", `{"path":"/msg1","data":{"read":true}}`)
		writeSSEEvent(w, "patch", `{"path":"/","data":{"msg1":{"content":"[DELETED]","deleted":true}}}`)
		writeSSEEvent(w, "put", `{"path":"/msg2","data":{"senderId":"u2","senderUsername":"molly","content":"hi","timestamp":1700000001000}}`)
	}))
	ch, cancel, err := c.SubscribeDMs(context.Background(), "conv1")
	if err != nil {
		t.Fatalf("SubscribeDMs error: %v", err)
	}
	defer cancel()

	select {
	case msg, ok := <-ch:
		if !ok {
			t.Fatal("channel closed before delivering message")
		}
		if msg.ID != "msg2" {
			t.Errorf("expected both patches skipped and msg2 delivered, got ID=%q", msg.ID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}
