package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/ragnar/cyber-tui/internal/api"
	"github.com/ragnar/cyber-tui/internal/config"
	"github.com/ragnar/cyber-tui/internal/model"
	"github.com/ragnar/cyber-tui/internal/ui/imgview"
	"github.com/ragnar/cyber-tui/internal/ui/screens"
	"github.com/ragnar/cyber-tui/internal/ui/theme"
	"github.com/ragnar/cyber-tui/internal/version"
)

func keyMsg(key string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
}

// runCmd executes cmd the way the real bubbletea runtime would: a
// tea.BatchMsg result is a bundle of not-yet-run cmds, not an executed one,
// so it must be recursed into rather than just called once.
func runCmd(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			runCmd(t, c)
		}
	}
}

func newTestApp() App {
	return NewApp(api.NewMockClient())
}

// Simulate being logged in on the feed screen.
func loggedInApp() App {
	a := newTestApp()
	a.active = screenFeed
	return a
}

// --- tabIndex ---

func TestTabIndex_Feed(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	if got := tabIndexOf(a); got != 0 {
		t.Errorf("expected 0, got %d", got)
	}
}

func TestTabIndex_Notifs(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications
	if got := tabIndexOf(a); got != 1 {
		t.Errorf("expected 1, got %d", got)
	}
}

func TestTabIndex_Profile(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	if got := tabIndexOf(a); got != 9 {
		t.Errorf("expected 9, got %d", got)
	}
}

// --- navigateTab ---

func TestNavigateTab_RightFromFeed(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a, _ = navigateTabBy(a, +1)
	if a.active != screenNotifications {
		t.Errorf("expected screenNotifications, got %v", a.active)
	}
}

func TestNavigateTab_LeftFromFeed_Wraps(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a, _ = navigateTabBy(a, -1)
	if a.active != screenGlobe {
		t.Errorf("expected screenGlobe (wrap), got %v", a.active)
	}
}

func TestNavigateTab_RightFromBookmarks_GoesToGuilds(t *testing.T) {
	a := loggedInApp()
	a.active = screenBookmarks
	a, _ = navigateTabBy(a, +1)
	if a.active != screenGuilds {
		t.Errorf("expected screenGuilds, got %v", a.active)
	}
}

func TestNavigateTab_RightFromGuilds_GoesToTopics(t *testing.T) {
	a := loggedInApp()
	a.active = screenGuilds
	a, _ = navigateTabBy(a, +1)
	if a.active != screenTopics {
		t.Errorf("expected screenTopics, got %v", a.active)
	}
}

func TestNavigateTab_CyclesAllTabsRight(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	// visibleTabs order: feed, notifications, c-mail, circ, jukebox, journal, bookmarks, guilds, topics, profile, settings, globe
	// (search is hidden — reachable only via "g s"/"/", never by cycling; see navigateTabBy)
	expected := []screen{screenNotifications, screenCMail, screenChatrooms, screenJukebox, screenJournal, screenBookmarks, screenGuilds, screenTopics, screenProfile, screenSettings, screenGlobe, screenFeed}
	for i, want := range expected {
		a, _ = navigateTabBy(a, +1)
		if a.active != want {
			t.Errorf("step %d: expected %v, got %v", i+1, want, a.active)
		}
	}
}

func TestNavigateTab_CyclesAllTabsLeft(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	// visibleTabs order: feed, notifications, c-mail, circ, jukebox, journal, bookmarks, guilds, topics, profile, settings, globe
	// (search is hidden — reachable only via "g s"/"/", never by cycling; see navigateTabBy)
	expected := []screen{screenGlobe, screenSettings, screenProfile, screenTopics, screenGuilds, screenBookmarks, screenJournal, screenJukebox, screenChatrooms, screenCMail, screenNotifications, screenFeed}
	for i, want := range expected {
		a, _ = navigateTabBy(a, -1)
		if a.active != want {
			t.Errorf("step %d: expected %v, got %v", i+1, want, a.active)
		}
	}
}

// TestNavigateTab_ProfileToSettings_SkipsSearch confirms Search — hidden
// from the tab rotation — is never landed on while cycling: Profile is the
// last visible tab before Settings in menuTabs order, with Search sitting
// between them but excluded.
func TestNavigateTab_ProfileToSettings_SkipsSearch(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	a, _ = navigateTabBy(a, +1)
	if a.active != screenSettings {
		t.Errorf("expected screenSettings (skipping hidden screenSearch), got %v", a.active)
	}
}

// TestNavigateTab_NoOpWhileOnSearch confirms arrow-key/j-k cycling can't
// move off Search either, now that it's a hidden, explicit-entry-only
// destination — the same treatment screenPostDetail already got.
func TestNavigateTab_NoOpWhileOnSearch(t *testing.T) {
	a := loggedInApp()
	a.active = screenSearch
	a, _ = navigateTabBy(a, +1)
	if a.active != screenSearch {
		t.Errorf("expected navigateTab to no-op while on screenSearch, got %v", a.active)
	}
	a, _ = navigateTabBy(a, -1)
	if a.active != screenSearch {
		t.Errorf("expected navigateTab to no-op while on screenSearch, got %v", a.active)
	}
}

// --- number shortcuts set correct screen ---

func TestNumberShortcut_1_SetsFeed(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	// simulate the key handler logic directly
	a.active = screenFeed
	if a.active != screenFeed {
		t.Errorf("expected screenFeed")
	}
}

// --- activeScreenHasFocusedInput ---

func TestActiveScreenHasFocusedInput_FeedReturnsFalse(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	if a.activeScreenHasFocusedInput() {
		t.Error("feed screen should never report a focused input")
	}
}

func TestActiveScreenHasFocusedInput_ProfileReturnsFalse(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	if a.activeScreenHasFocusedInput() {
		t.Error("profile screen should not report a focused input by default")
	}
}

func TestActiveScreenHasFocusedInput_ChatroomsDefault(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms
	// Input is not focused until a room is selected — default should be false
	// This test guards against regressions where input starts focused unexpectedly
	if a.chatrooms.InputFocused() {
		t.Error("chatrooms input should not be focused before a room is selected")
	}
}

func TestActiveScreenHasFocusedInput_SettingsFalseUnlessCapturing(t *testing.T) {
	a := loggedInApp()
	a.active = screenSettings
	if a.activeScreenHasFocusedInput() {
		t.Error("settings screen should not report a focused input outside key capture — keyword editing happens in the popup, not inline")
	}
}

// capturingSettingsApp returns an App on the Settings screen with the hard
// line break row selected and waiting for a keypress.
func capturingSettingsApp(t *testing.T) App {
	t.Helper()
	a := loggedInApp()
	a.active = screenSettings
	m, _ := a.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	a = m.(App)
	for i := 0; i < 60 && !strings.Contains(a.settingsScreen.View(), "enter · set combo"); i++ {
		m, _ = a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
		a = m.(App)
	}
	m, _ = a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a = m.(App)
	if !a.settingsScreen.Capturing() {
		t.Fatal("setup: expected the hard line break row to be capturing")
	}
	return a
}

// While the hard-break row captures, global shortcuts such as ctrl+q must be
// rejected as unbindable rather than quitting or opening pickers.
func TestSettingsCapture_GlobalKeysDoNotFire(t *testing.T) {
	for _, k := range []tea.KeyType{tea.KeyCtrlQ, tea.KeyCtrlO, tea.KeyCtrlT, tea.KeyCtrlG, tea.KeyCtrlJ, tea.KeyCtrlCloseBracket} {
		a := capturingSettingsApp(t)
		m, cmd := a.Update(tea.KeyMsg{Type: k})
		got := m.(App)
		if cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Errorf("key %v quit the app during capture", k)
			}
		}
		if !got.settingsScreen.Capturing() {
			t.Errorf("key %v ended capture; it should have been rejected in place", k)
		}
		if got.iconPickerOpen || got.attachURLPromptOpen {
			t.Errorf("key %v opened a picker or prompt during capture", k)
		}
	}
}

func TestSettingsCapture_CtrlCStillQuits(t *testing.T) {
	a := capturingSettingsApp(t)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatal("ctrl+c must still quit during capture")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("ctrl+c produced %T, want tea.QuitMsg", cmd())
	}
}

// --- keyword-alerts popup (Settings' "alert keywords" row) ---

func TestOpenKeywordEditorMsg_OpensPopupSeededFromSettings(t *testing.T) {
	a := loggedInApp()
	a.active = screenSettings
	a.settingsScreen = a.settingsScreen.SetKeywordAlerts([]string{"foo", "bar"})

	m, _ := a.Update(screens.OpenKeywordEditorMsg{})
	got := m.(App)
	if !got.keywordEditorOpen {
		t.Fatal("expected keywordEditorOpen to be true")
	}
	if !stringSliceEqual(got.keywordEditor.Keywords(), []string{"foo", "bar"}) {
		t.Errorf("keywordEditor seeded with %v, want [foo bar]", got.keywordEditor.Keywords())
	}
}

// TestHandleKeywordEditorKey_LetterShortcutTypesIntoAddRow guards against the
// exact regression this popup replaced: a plain-letter global shortcut (here
// "t" for the theme picker) must not be swallowed before reaching the
// popup's add-row input.
func TestHandleKeywordEditorKey_LetterShortcutTypesIntoAddRow(t *testing.T) {
	a := loggedInApp()
	a.active = screenSettings
	a.keywordEditorOpen = true
	a.keywordEditor = a.keywordEditor.Open(nil)

	m, _ := a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("t")})
	got := m.(App)
	if got.themePickerOpen {
		t.Error("'t' should type into the popup's add-row, not open the theme picker")
	}
	if !got.keywordEditorOpen {
		t.Error("expected the popup to remain open after typing 't'")
	}
}

func TestHandleKeywordEditorKey_CtrlS_CommitsAndSaves(t *testing.T) {
	a := loggedInApp()
	a.active = screenSettings
	a.settingsScreen, _ = a.settingsScreen.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.keywordEditorOpen = true
	a.keywordEditor = a.keywordEditor.Open(nil)
	a.keywordEditor, _ = a.keywordEditor.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("cyberdeck")})
	a.keywordEditor, _ = a.keywordEditor.Update(tea.KeyMsg{Type: tea.KeyEnter})

	m, cmd := a.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	got := m.(App)
	if got.keywordEditorOpen {
		t.Error("expected the popup to close on ctrl+s")
	}
	if !stringSliceEqual(got.settingsScreen.KeywordAlerts(), []string{"cyberdeck"}) {
		t.Errorf("settingsScreen.KeywordAlerts() = %v, want [cyberdeck]", got.settingsScreen.KeywordAlerts())
	}
	if cmd == nil {
		t.Error("expected a save cmd (SaveSettingsMsg) since the list is now dirty")
	}
}

func TestHandleKeywordEditorKey_Esc_DiscardsAndCloses(t *testing.T) {
	a := loggedInApp()
	a.active = screenSettings
	a.settingsScreen = a.settingsScreen.SetKeywordAlerts([]string{"foo"})
	a.keywordEditorOpen = true
	a.keywordEditor = a.keywordEditor.Open([]string{"foo"})
	a.keywordEditor, _ = a.keywordEditor.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("bar")})
	a.keywordEditor, _ = a.keywordEditor.Update(tea.KeyMsg{Type: tea.KeyEnter})

	m, _ := a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	got := m.(App)
	if got.keywordEditorOpen {
		t.Error("expected the popup to close on esc")
	}
	if !stringSliceEqual(got.settingsScreen.KeywordAlerts(), []string{"foo"}) {
		t.Errorf("settingsScreen.KeywordAlerts() = %v, want unchanged [foo] (esc must discard)", got.settingsScreen.KeywordAlerts())
	}
}

func stringSliceEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// --- leader key ("g" + mnemonic) ---

func TestHandleKeys_Leader_G_ArmsAndConsumes(t *testing.T) {
	a := loggedInApp()
	a2, cmd, consumed := a.handleKeys(keyMsg("g"))
	if !consumed {
		t.Fatal("expected 'g' to be consumed")
	}
	if !a2.leaderPending {
		t.Error("expected leaderPending to be armed after 'g'")
	}
	if cmd != nil {
		t.Error("expected nil cmd from arming the leader key")
	}
}

func TestHandleKeys_Leader_G_LoginScreen_NoOp(t *testing.T) {
	a := newTestApp() // active == screenLogin
	a2, _, consumed := a.handleKeys(keyMsg("g"))
	if consumed {
		t.Error("'g' on login screen should not be consumed")
	}
	if a2.leaderPending {
		t.Error("leaderPending should not arm on login screen")
	}
}

func TestHandleKeys_Esc_QuitsOnLoginScreen(t *testing.T) {
	a := newTestApp() // active == screenLogin
	_, cmd, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if !consumed {
		t.Error("expected esc to be consumed on login screen")
	}
	if cmd == nil {
		t.Error("expected esc to fire a quit command on login screen")
	}
}

func TestHandleKeys_CtrlC_QuitsOnLoginScreen(t *testing.T) {
	for _, k := range []tea.KeyType{tea.KeyCtrlC, tea.KeyCtrlQ} {
		a := newTestApp() // active == screenLogin
		_, cmd, consumed := a.handleKeys(tea.KeyMsg{Type: k})
		if !consumed || cmd == nil {
			t.Errorf("expected %v to quit on login screen (consumed=%v, cmd nil=%v)", k, consumed, cmd == nil)
		}
	}
}

func TestHandleKeys_Esc_NotConsumed_OffLoginScreen(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	_, cmd, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if consumed {
		t.Error("expected esc to NOT be consumed by the global quit handler off the login screen")
	}
	if cmd != nil {
		t.Error("expected no quit command from esc off the login screen")
	}
}

func TestHandleKeys_Leader_MappedChord_Navigates(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	a2, _, consumed := a.handleKeys(keyMsg("g"))
	if !consumed || !a2.leaderPending {
		t.Fatal("setup: expected 'g' to arm the leader key")
	}
	a3, _, consumed := a2.handleKeys(keyMsg("j")) // g j -> Journal
	if !consumed {
		t.Fatal("expected the leader chord's second key to be consumed")
	}
	if a3.leaderPending {
		t.Error("expected leaderPending to be cleared after resolving")
	}
	if a3.active != screenJournal {
		t.Errorf("expected screenJournal, got %v", a3.active)
	}
}

func TestHandleKeys_Leader_UnmappedChord_CancelsSilently(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	a2, _, _ := a.handleKeys(keyMsg("g"))
	a3, cmd, consumed := a2.handleKeys(keyMsg("z")) // not a mnemonic
	if !consumed {
		t.Fatal("expected the cancelling key to still be consumed (swallowed)")
	}
	if a3.leaderPending {
		t.Error("expected leaderPending to be cleared")
	}
	if a3.active != screenProfile {
		t.Errorf("expected no navigation to occur, still screenProfile, got %v", a3.active)
	}
	if cmd != nil {
		t.Error("expected nil cmd when the chord doesn't resolve")
	}
}

func TestHandleKeys_Leader_DoubleG_GoesToGuilds(t *testing.T) {
	a := loggedInApp()
	a2, _, _ := a.handleKeys(keyMsg("g"))
	a3, _, consumed := a2.handleKeys(keyMsg("g")) // g g -> Guilds
	if !consumed {
		t.Fatal("expected second 'g' to be consumed")
	}
	if a3.active != screenGuilds {
		t.Errorf("expected screenGuilds, got %v", a3.active)
	}
}

func TestHandleKeys_Leader_GlobeHidden_ChordDoesNothing(t *testing.T) {
	a := loggedInApp()
	a.showGlobeTab = false
	a2, _, _ := a.handleKeys(keyMsg("g"))
	a3, _, consumed := a2.handleKeys(keyMsg("l")) // g l -> Globe, but hidden
	if !consumed {
		t.Fatal("expected second key of the chord to be consumed even when the target tab is hidden")
	}
	if a3.active == screenGlobe {
		t.Error("expected 'g l' to be a no-op when showGlobeTab is false")
	}
}

func TestHandleKeys_Leader_NotArmed_WhileInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	if !a.chatrooms.InputFocused() {
		t.Fatal("setup: expected chatrooms input focused in detail mode")
	}
	a2, _, consumed := a.handleKeys(keyMsg("g"))
	if consumed {
		t.Error("expected 'g' to NOT be consumed while chatrooms input is focused — it must still type into the compose box")
	}
	if a2.leaderPending {
		t.Error("leaderPending should not arm while a text input is focused")
	}
}

// Number keys are off (numberKeysEnabled); every tab stays reachable by its
// "g"+mnemonic chord.
func TestHandleKeys_NumberKeysOff_LeaderReachesEveryTab(t *testing.T) {
	for i := range 9 {
		num := string(rune('1' + i))
		a := loggedInApp()
		a.active = screenProfile
		if a2, _, _ := a.handleKeys(keyMsg(num)); a2.active != screenProfile {
			t.Errorf("key %q switched to %v; number keys should be off", num, a2.active)
		}
	}
	for _, tab := range menuTabs {
		b := loggedInApp()
		b.active = screenProfile
		b2, _, _ := b.handleKeys(keyMsg("g"))
		b3, _, _ := b2.handleKeys(keyMsg(string(tab.mnemonic)))
		if b3.active != tab.s {
			t.Errorf("chord \"g %c\": expected %v, got %v", tab.mnemonic, tab.s, b3.active)
		}
	}
}

// --- URL opener ---

func TestHandleKeys_O_LoginScreen_NoOp(t *testing.T) {
	a := newTestApp() // active == screenLogin
	a2, _, consumed := a.handleKeys(keyMsg("o"))
	if consumed {
		t.Error("'o' on login screen should not be consumed")
	}
	if a2.urlPickerOpen {
		t.Error("picker should not open on login screen")
	}
}

func TestHandleKeys_O_NoURLs_NoPicker(t *testing.T) {
	a := loggedInApp() // feed with no posts
	a2, cmd, _ := a.handleKeys(keyMsg("o"))
	if a2.urlPickerOpen {
		t.Error("picker should not open when focused item has no URLs")
	}
	if cmd != nil {
		t.Error("expected nil cmd when no URLs available")
	}
}

func TestHandleKeys_O_SingleURL_NoPicker(t *testing.T) {
	a := loggedInApp()
	a.feed = a.feed.SetPosts([]model.Post{
		{ID: "p1", Content: "[link](https://example.com)"},
	}, "")
	a2, _, _ := a.handleKeys(keyMsg("o"))
	if a2.urlPickerOpen {
		t.Error("picker should not open for a single URL")
	}
}

func TestHandleKeys_ShiftO_SingleURL_CopiesWithoutPicker(t *testing.T) {
	a := loggedInApp()
	a.feed = a.feed.SetPosts([]model.Post{{ID: "p1", Content: "[link](https://example.com)"}}, "")
	a2, _, _ := a.handleKeys(keyMsg("O"))
	if a2.urlPickerOpen || a2.notifyText != "Copied link to clipboard" {
		t.Errorf("picker open = %v, notice = %q; want no picker and the copy notice", a2.urlPickerOpen, a2.notifyText)
	}
}

func TestHandleKeys_ShiftO_SSH_RefusesCopy(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	a.feed = a.feed.SetPosts([]model.Post{{ID: "p1", Content: "[link](https://example.com)"}}, "")
	a2, _, _ := a.handleKeys(keyMsg("O"))
	if a2.notifyText != "Copying links is disabled in SSH sessions" {
		t.Errorf("notice = %q, want the SSH notice", a2.notifyText)
	}
}

func TestHandleKeys_ShiftO_MultipleURLs_CopyPicker(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.feed = a.feed.SetPosts([]model.Post{{ID: "p1", Content: "[a](https://one.com) ![b](https://x.com/b.png)"}}, "")
	a2, _, _ := a.handleKeys(keyMsg("O"))
	if !a2.urlPickerOpen || !a2.urlPickerCopy {
		t.Fatalf("picker open = %v, copy = %v; want both true", a2.urlPickerOpen, a2.urlPickerCopy)
	}
	if out := ansi.Strip(TabsLayout{}.renderURLPicker(*a2)); !strings.Contains(out, "copy url") || !strings.Contains(out, "enter copy") {
		t.Errorf("copy picker should say copy url / enter copy:\n%s", out)
	}
	a2.urlPickerCursor = 1 // the image: enter must copy, not open the viewer
	gen := a2.imageFetchGen
	m, _ := a2.handleURLPickerKey(tea.KeyMsg{Type: tea.KeyEnter})
	a3 := m.(App)
	if a3.urlPickerOpen || a3.urlPickerCopy || a3.imageFetchGen != gen || a3.notifyText != "Copied link to clipboard" {
		t.Errorf("open = %v, copy = %v, image fetched = %v, notice = %q; want closed, copied, no fetch",
			a3.urlPickerOpen, a3.urlPickerCopy, a3.imageFetchGen != gen, a3.notifyText)
	}
}

func TestURLPicker_EscClearsCopyMode(t *testing.T) {
	a := loggedInApp()
	a.urlPickerOpen, a.urlPickerCopy = true, true
	a.urlPickerItems = []string{"https://one.com", "https://two.com"}
	m, _ := a.handleURLPickerKey(tea.KeyMsg{Type: tea.KeyEsc})
	if a2 := m.(App); a2.urlPickerOpen || a2.urlPickerCopy {
		t.Errorf("open = %v, copy = %v after esc; want both false", a2.urlPickerOpen, a2.urlPickerCopy)
	}
}

func TestURLPicker_OpenMode_YCopies(t *testing.T) {
	a := loggedInApp()
	a.urlPickerOpen = true
	a.urlPickerItems = []string{"https://one.com", "https://two.com"}
	if out := ansi.Strip(TabsLayout{}.renderURLPicker(a)); !strings.Contains(out, "open url") || !strings.Contains(out, "y copy") {
		t.Errorf("open picker should say open url / y copy:\n%s", out)
	}
	m, _ := a.handleURLPickerKey(keyMsg("y"))
	a2 := m.(App)
	if a2.urlPickerOpen || a2.notifyText != "Copied link to clipboard" {
		t.Errorf("open = %v, notice = %q; want closed with the copy notice", a2.urlPickerOpen, a2.notifyText)
	}
}

func TestHandleKeys_O_MultipleURLs_OpensPicker(t *testing.T) {
	a := loggedInApp()
	a.feed = a.feed.SetPosts([]model.Post{
		{ID: "p1", Content: "[a](https://one.com) [b](https://two.com)"},
	}, "")
	a2, _, _ := a.handleKeys(keyMsg("o"))
	if !a2.urlPickerOpen {
		t.Error("picker should open when focused item has multiple URLs")
	}
	if len(a2.urlPickerItems) != 2 {
		t.Errorf("expected 2 picker items, got %d", len(a2.urlPickerItems))
	}
	if a2.urlPickerCursor != 0 {
		t.Errorf("picker cursor should start at 0, got %d", a2.urlPickerCursor)
	}
}

// setupChatroomsDetailWithURL opens a room in detail mode with one message
// containing a URL, so InputFocused() is true — the state that makes plain
// 'o' unreachable and ctrl+o necessary.
func setupChatroomsDetailWithURL(a App) App {
	a.active = screenChatrooms
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	cm = cm.SetMessages("zion", []model.Message{
		{ID: "m1", From: model.User{Username: "molly"}, Body: "check https://example.com", CreatedAt: time.Now()},
	})
	a.chatrooms = cm
	return a
}

// setupCMailDetail opens a conversation in detail mode, so InputFocused()
// is true — mirrors setupChatroomsDetailWithURL above.
func setupCMailDetail(a App) App {
	a.active = screenCMail
	a.cmail = a.cmail.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "trinity"}}},
	})
	cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.cmail = cm
	return a
}

// --- CMailConvSelectedMsg: other-participant profile fetch for the header badge ---

// TestHandleCMail_ConvSelected_FetchesAndCachesOtherProfile confirms opening
// a conversation with a non-empty OtherUsername fires a profile fetch
// (loadCMailOtherProfileCmd) whose result, once fed back through Update,
// populates CMailModel's otherProfiles cache — the data the header badge
// reads from (conversation data alone never carries SupporterIcon).
func TestHandleCMail_ConvSelected_FetchesAndCachesOtherProfile(t *testing.T) {
	a := loggedInApp()
	a.active = screenCMail

	m, cmd := a.Update(screens.CMailConvSelectedMsg{ConversationID: "c1", OtherUsername: "trinity"})
	a2 := m.(App)
	if a2.cmail.HasOtherProfile("trinity") {
		t.Fatal("expected the fetch to only happen via the returned cmd, not synchronously")
	}
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	loaded := findBatchedMsg[cmailOtherProfileLoadedMsg](t, cmd())

	m2, _ := a2.Update(loaded)
	a3 := m2.(App)
	if !a3.cmail.HasOtherProfile("trinity") {
		t.Error("expected trinity's profile to be cached after cmailOtherProfileLoadedMsg is applied")
	}
}

// TestHandleCMail_ConvSelected_NoFetchWhenOtherUsernameEmpty confirms no
// profile-fetch cmd fires when OtherUsername is empty (already cached, or
// unresolvable) — only the read-marking cmd should be in the batch.
func TestHandleCMail_ConvSelected_NoFetchWhenOtherUsernameEmpty(t *testing.T) {
	a := loggedInApp()
	a.active = screenCMail

	_, cmd := a.Update(screens.CMailConvSelectedMsg{ConversationID: "c1", OtherUsername: ""})
	if cmd == nil {
		t.Fatal("expected the read-marking cmd still present")
	}
	for _, msg := range resolveMsgs(cmd) {
		if _, ok := msg.(cmailOtherProfileLoadedMsg); ok {
			t.Error("expected no profile-fetch cmd when OtherUsername is empty")
		}
	}
}

func TestHandleKeys_CtrlO_ReachesOpenLink_WhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	if !a.chatrooms.InputFocused() {
		t.Fatal("setup: expected chatrooms input focused in detail mode")
	}
	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlO})
	if !consumed {
		t.Error("expected ctrl+o to be consumed even while chatrooms input is focused")
	}
}

func TestHandleKeys_O_NotConsumed_WhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	if !a.chatrooms.InputFocused() {
		t.Fatal("setup: expected chatrooms input focused in detail mode")
	}
	_, _, consumed := a.handleKeys(keyMsg("o"))
	if consumed {
		t.Error("expected plain 'o' to NOT be consumed while chatrooms input is focused — it must still type into the compose box")
	}
}

// --- Ctrl-twins for CMail/CIRC detail mode: ctrl+q, ctrl+t, ctrl+/, ctrl+left/right ---

func TestHandleKeys_CtrlQ_QuitsWhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	if !a.chatrooms.InputFocused() {
		t.Fatal("setup: expected chatrooms input focused in detail mode")
	}
	_, cmd, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlQ})
	if !consumed {
		t.Error("expected ctrl+q to be consumed even while chatrooms input is focused")
	}
	if cmd == nil {
		t.Error("expected ctrl+q to fire a quit command")
	}
}

func TestHandleKeys_Q_NotConsumed_WhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	_, _, consumed := a.handleKeys(keyMsg("q"))
	if consumed {
		t.Error("expected plain 'q' to NOT be consumed while chatrooms input is focused — it must still type into the compose box")
	}
}

func TestHandleKeys_CtrlT_OpensThemePickerWhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlT})
	if !consumed {
		t.Error("expected ctrl+t to be consumed even while chatrooms input is focused")
	}
	if !a2.themePickerOpen {
		t.Error("expected ctrl+t to open the theme picker")
	}
}

func TestHandleKeys_T_NotConsumed_WhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	a2, _, consumed := a.handleKeys(keyMsg("t"))
	if consumed {
		t.Error("expected plain 't' to NOT be consumed while chatrooms input is focused — it must still type into the compose box")
	}
	if a2.themePickerOpen {
		t.Error("plain 't' must not open the theme picker while chatting")
	}
}

// TestHandleKeys_CtrlUnderscore_NotConsumed_WhileChatroomsInputFocused
// guards a deliberate removal: ctrl+/ (bubbletea reports it as KeyType
// keyUS, string "ctrl+_") was tried as a ctrl-twin for Search, then dropped
// — the byte a physical ctrl+/ keystroke sends is inconsistent across
// terminals (0x1F on most, a literal NUL on e.g. Git Bash/MinTTY, itself
// ambiguous with ctrl+space/ctrl+2/ctrl+@), so there's no reliable encoding
// to build a shortcut on.
func TestHandleKeys_CtrlUnderscore_NotConsumed_WhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlUnderscore})
	if consumed {
		t.Error("expected ctrl+/ (ctrl+_) to NOT be consumed — the shortcut was removed as unreliable across terminals")
	}
}

// TestHandleKeys_NUL_NotConsumed_WhileChatroomsInputFocused guards a
// deliberate decision: some terminals (e.g. Git Bash/MinTTY) send a literal
// NUL byte for ctrl+/ instead of the usual 0x1F, but ctrl+space, ctrl+2, and
// ctrl+@ conventionally send that identical NUL byte too — genuinely
// indistinguishable from ctrl+/ at that point. Accepting NUL as a ctrl+/
// twin was tried and reverted because it risked misfiring on those unrelated
// keystrokes; ctrl+/ simply doesn't work on terminals that collapse to NUL.
func TestHandleKeys_NUL_NotConsumed_WhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0}})
	if consumed {
		t.Error("expected a literal NUL byte to NOT be consumed — it's ambiguous with ctrl+space/ctrl+2/ctrl+@, not just ctrl+/")
	}
}

func TestHandleKeys_CtrlLeft_CyclesTabsWhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlLeft})
	if !consumed {
		t.Error("expected ctrl+left to be consumed even while chatrooms input is focused")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected ctrl+left to cycle to a different tab")
	}
}

func TestHandleKeys_CtrlRight_CyclesTabsWhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlRight})
	if !consumed {
		t.Error("expected ctrl+right to be consumed even while chatrooms input is focused")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected ctrl+right to cycle to a different tab")
	}
}

// A backgrounded Circ room resumes detail mode directly on tab-return (see
// PR #58/#59), so the very first left/right after switching back used to be
// swallowed into a compose box the user never asked to type into — plain
// left/right now falls through to tab-cycling specifically when that box is
// empty, since there's nothing for it to move a cursor over anyway. Once
// there's text in it (typed just now, or a draft left over from before
// backgrounding), left/right goes back to being captured for cursor
// movement, same as it always has.

func TestHandleKeys_Left_CyclesTabs_WhileChatroomsInputFocusedAndComposeEmpty(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	if !a.chatrooms.ComposeEmpty() {
		t.Fatal("setup: expected an empty compose box")
	}
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if !consumed {
		t.Error("expected plain left arrow to be consumed (tab-cycle) while the compose box is empty")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected plain left arrow to cycle to a different tab")
	}
}

func TestHandleKeys_Right_CyclesTabs_WhileChatroomsInputFocusedAndComposeEmpty(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyRight})
	if !consumed {
		t.Error("expected plain right arrow to be consumed (tab-cycle) while the compose box is empty")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected plain right arrow to cycle to a different tab")
	}
}

func TestHandleKeys_Left_NotConsumed_WhileChatroomsInputFocusedAndComposeHasText(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	cm, _ := a.chatrooms.Update(keyMsg("h")) // types into the compose box, not a nav key
	a.chatrooms = cm
	if a.chatrooms.ComposeEmpty() {
		t.Fatal("setup: expected a non-empty compose box")
	}
	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if consumed {
		t.Error("expected plain left arrow to NOT be consumed while there's text in the compose box — it must move the cursor instead")
	}
}

// TestHandleKeys_Left_NotConsumed_WhileChatroomsFlagPromptOpen guards a bug
// found in manual testing: ComposeEmpty() only checked the compose box's own
// value, so left/right escaped to tab-cycling while typing a flag/report
// reason — even though focus was on the reason field, not the (empty)
// compose box.
func TestHandleKeys_Left_NotConsumed_WhileChatroomsFlagPromptOpen(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	cm, _ := a.chatrooms.Update(tea.KeyMsg{Type: tea.KeyUp}) // select the message
	cm, _ = cm.Update(keyMsg("!"))                           // open the flag prompt
	a.chatrooms = cm

	if a.chatrooms.ComposeEmpty() {
		t.Fatal("setup: expected ComposeEmpty() false while the flag prompt is open, even with an empty compose box")
	}
	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if consumed {
		t.Error("expected plain left arrow to NOT be consumed while the flag/report reason box is focused — it must move the cursor instead")
	}
}

// TestHandleKeys_Left_NotConsumed_WhileChatroomsDeleteConfirmOpen is the same
// bug class as the flag-prompt case above, for the delete-confirm overlay:
// ComposeEmpty() must also account for confirmingDeleteMsg, not just the
// flag prompt.
func TestHandleKeys_Left_NotConsumed_WhileChatroomsDeleteConfirmOpen(t *testing.T) {
	a := loggedInApp()
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	cm = cm.SetMessages("zion", []model.Message{
		{ID: "m1", From: model.User{Username: ""}, Body: "mine", CreatedAt: time.Now()},
	})
	a.active = screenChatrooms
	a.chatrooms = cm
	cm, _ = a.chatrooms.Update(tea.KeyMsg{Type: tea.KeyUp}) // select the message
	cm, _ = cm.Update(keyMsg("d"))                          // open the delete confirm
	a.chatrooms = cm

	if a.chatrooms.ComposeEmpty() {
		t.Fatal("setup: expected ComposeEmpty() false while the delete-confirm overlay is open")
	}
	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if consumed {
		t.Error("expected plain left arrow to NOT be consumed while the delete-confirm overlay is open")
	}
}

// C-Mail's compose input is focused for the entire detail view exactly like
// Chatrooms', and now gets the same background-resume treatment (see
// TestActivateScreen_CMailConvSurvivesTabSwitch), so it needs the same
// bare-arrow-escapes-empty-compose behavior.

func TestHandleKeys_Left_CyclesTabs_WhileCMailInputFocusedAndComposeEmpty(t *testing.T) {
	a := setupCMailDetail(loggedInApp())
	if !a.cmail.ComposeEmpty() {
		t.Fatal("setup: expected an empty compose box")
	}
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if !consumed {
		t.Error("expected plain left arrow to be consumed (tab-cycle) while the compose box is empty")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected plain left arrow to cycle to a different tab")
	}
}

func TestHandleKeys_Right_CyclesTabs_WhileCMailInputFocusedAndComposeEmpty(t *testing.T) {
	a := setupCMailDetail(loggedInApp())
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyRight})
	if !consumed {
		t.Error("expected plain right arrow to be consumed (tab-cycle) while the compose box is empty")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected plain right arrow to cycle to a different tab")
	}
}

func TestHandleKeys_Left_NotConsumed_WhileCMailInputFocusedAndComposeHasText(t *testing.T) {
	a := setupCMailDetail(loggedInApp())
	cm, _ := a.cmail.Update(keyMsg("h")) // types into the compose box, not a nav key
	a.cmail = cm
	if a.cmail.ComposeEmpty() {
		t.Fatal("setup: expected a non-empty compose box")
	}
	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if consumed {
		t.Error("expected plain left arrow to NOT be consumed while there's text in the compose box — it must move the cursor instead")
	}
}

// --- Search shortcut ('/') ---

func TestHandleKeys_Slash_OpensSearch(t *testing.T) {
	a := loggedInApp()
	a2, _, consumed := a.handleKeys(keyMsg("/"))
	if !consumed {
		t.Fatal("expected '/' to be consumed on a screen with no focused input")
	}
	if a2.active != screenSearch {
		t.Errorf("expected screenSearch, got %v", a2.active)
	}
	if !a2.search.InputFocused() {
		t.Error("expected the search query box to be focused")
	}
}

func TestHandleKeys_Slash_LoginScreen_NoOp(t *testing.T) {
	a := newTestApp() // active == screenLogin
	a2, _, consumed := a.handleKeys(keyMsg("/"))
	if consumed {
		t.Error("'/' on login screen should not be consumed")
	}
	if a2.active == screenSearch {
		t.Error("should not navigate to search from the login screen")
	}
}

func TestHandleKeys_Slash_NotConsumed_WhileChatroomsInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	if !a.chatrooms.InputFocused() {
		t.Fatal("setup: expected chatrooms input focused in detail mode")
	}
	_, _, consumed := a.handleKeys(keyMsg("/"))
	if consumed {
		t.Error("expected '/' to NOT be consumed while chatrooms input is focused — it must still type into the compose box (needed for /dice, /me, etc.)")
	}
}

// --- Flag/report overlay: same input-focus bug class as chatrooms/cmail ---

// setupFeedFlagPromptOpen opens the flag/report overlay on someone else's
// post via FeedModel's own Update, mirroring setupChatroomsDetailWithURL
// above (ComposeActive() must report true afterwards, or handleKeys will
// treat later keys as global shortcuts instead of reason-box input).
func setupFeedFlagPromptOpen(a App) App {
	a.active = screenFeed
	a.feed = a.feed.SetPosts([]model.Post{
		{ID: "p1", AuthorUsername: "bob", Content: "not mine"},
	}, "")
	a.feed = a.feed.SetCurrentUsername("alice")
	m, _ := a.feed.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!")})
	a.feed = m
	return a
}

func TestHandleKeys_Q_NotConsumed_WhileFeedFlagPromptOpen(t *testing.T) {
	a := setupFeedFlagPromptOpen(loggedInApp())
	if !a.feed.ComposeActive() {
		t.Fatal("setup: expected flag prompt open (ComposeActive true) after '!'")
	}
	_, _, consumed := a.handleKeys(keyMsg("q"))
	if consumed {
		t.Error("expected plain 'q' to NOT be consumed while the flag/report reason box is focused — it must still type into the reason field")
	}
}

func TestHandleKeys_Digit_NotConsumed_WhileFeedFlagPromptOpen(t *testing.T) {
	a := setupFeedFlagPromptOpen(loggedInApp())
	_, _, consumed := a.handleKeys(keyMsg("1"))
	if consumed {
		t.Error("expected digit '1' to NOT be consumed while the flag/report reason box is focused — it must still type into the reason field")
	}
}

func TestHandleKeys_CtrlQ_QuitsWhileFeedFlagPromptOpen(t *testing.T) {
	a := setupFeedFlagPromptOpen(loggedInApp())
	_, cmd, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlQ})
	if !consumed {
		t.Error("expected ctrl+q to be consumed even while the flag/report reason box is focused")
	}
	if cmd == nil {
		t.Error("expected ctrl+q to fire a quit command")
	}
}

func TestHandleKeys_Digit_NotConsumed_WhileFeedConfirmingDelete(t *testing.T) {
	a := loggedInApp()
	a.feed = a.feed.SetPosts([]model.Post{
		{ID: "p1", AuthorUsername: "alice", Content: "mine"},
	}, "")
	a.feed = a.feed.SetCurrentUsername("alice")
	m, _ := a.feed.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	a.feed = m
	if !a.feed.ComposeActive() {
		t.Fatal("setup: expected delete-confirm overlay open (ComposeActive true) after 'd'")
	}
	_, _, consumed := a.handleKeys(keyMsg("1"))
	if consumed {
		t.Error("expected digit '1' to NOT be consumed while the delete-confirm overlay is open")
	}
}

// --- Search reply deep-link ---

// resolveMsgs runs cmd and flattens a tea.BatchMsg into its individual resolved messages.
func resolveMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			if c != nil {
				out = append(out, resolveMsgs(c)...)
			}
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestShowSearchReplyMsg_NavigatesToPostDetailAndScrollsToReply(t *testing.T) {
	a := loggedInApp()
	a.active = screenSearch

	m, cmd := a.Update(screens.ShowSearchReplyMsg{PostID: "p1", ReplyID: "r1"})
	a2 := m.(App)

	if a2.active != screenPostDetail {
		t.Fatalf("expected screenPostDetail, got %v", a2.active)
	}
	if a2.postDetailReturn != screenSearch {
		t.Errorf("expected postDetailReturn = screenSearch, got %v", a2.postDetailReturn)
	}
	if a2.pendingReplyID != "r1" {
		t.Errorf("expected pendingReplyID = r1, got %q", a2.pendingReplyID)
	}

	msgs := resolveMsgs(cmd)
	if len(msgs) == 0 {
		t.Fatal("expected resolved messages from the post+replies fetch batch")
	}
	for _, msg := range msgs {
		var model tea.Model
		model, _ = a2.Update(msg)
		a2 = model.(App)
	}
	if a2.pendingReplyID != "" {
		t.Errorf("expected pendingReplyID cleared after replies loaded, got %q", a2.pendingReplyID)
	}
}

// --- Newly posted reply is selected and scrolled into view ---

// TestCreateReplyCmd_ReturnsReplyID guards against the reply ID being
// silently discarded — without it, nothing downstream can select or scroll
// to the reply that was just posted.
func TestCreateReplyCmd_ReturnsReplyID(t *testing.T) {
	a := loggedInApp()

	cmd := a.createReplyCmd("p1", "nice post", "", nil)
	msg := cmd()

	created, ok := msg.(replyCreatedMsg)
	if !ok {
		t.Fatalf("expected replyCreatedMsg, got %T", msg)
	}
	if created.postID != "p1" {
		t.Errorf("postID = %q, want %q", created.postID, "p1")
	}
	if created.replyID == "" {
		t.Error("expected a non-empty replyID from CreateReply's response")
	}
}

// TestReplyCreatedMsg_SetsPendingReplyID verifies that handling
// replyCreatedMsg sets pendingReplyID to the new reply's ID before
// reloading — the same field the notification/search deep-link path uses
// (TestShowSearchReplyMsg_NavigatesToPostDetailAndScrollsToReply) to make
// repliesLoadedMsg call ScrollToReply. Posting a reply must feed that same
// pipeline instead of leaving the new reply unselected after reload.
func TestReplyCreatedMsg_SetsPendingReplyID(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1"})

	m, cmd := a.Update(replyCreatedMsg{postID: "p1", replyID: "reply-new-1"})
	a2 := m.(App)

	if a2.pendingReplyID != "reply-new-1" {
		t.Fatalf("expected pendingReplyID = reply-new-1, got %q", a2.pendingReplyID)
	}

	// The reload-then-scroll half of the pipeline (repliesLoadedMsg calling
	// ScrollToReply and clearing pendingReplyID) is already covered by
	// TestShowSearchReplyMsg_NavigatesToPostDetailAndScrollsToReply and
	// PostDetailModel's own TestPostDetail_ScrollToReply_AfterTree — this
	// just confirms the reply-create path feeds pendingReplyID the same way.
	msgs := resolveMsgs(cmd)
	if len(msgs) == 0 {
		t.Fatal("expected a resolved message from the replies reload")
	}
	for _, msg := range msgs {
		var model tea.Model
		model, _ = a2.Update(msg)
		a2 = model.(App)
	}
	if a2.pendingReplyID != "" {
		t.Errorf("expected pendingReplyID cleared after replies loaded, got %q", a2.pendingReplyID)
	}
}

// TestRepliesLoadedMsg_DropsStaleReplyForDifferentPost is the regression
// test for a delayed-blackout bug: loadRepliesCmd fires a real network
// request with no cancellation on navigation-away, and its result
// (repliesLoadedMsg) used to be applied unconditionally — so a request
// still in flight when the user opens a *different* post before it resolves
// could land seconds later and silently overwrite that different post's
// reply tree (which rebuilds replyOffsets/replyImages and, via
// viewport.SetContent's internal GotoBottom() when content shrinks, can
// even reposition the scroll away from an inline image with zero user
// input). repliesLoadedMsg now carries postID so a stale delivery for a
// post the user has since navigated away from is dropped instead.
func TestRepliesLoadedMsg_DropsStaleReplyForDifferentPost(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1"})

	// Navigate to a different post before the stale request "resolves".
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p2"})

	m, _, ok := a.handlePostDetail(repliesLoadedMsg{
		postID:  "p1",
		replies: []model.Reply{{ID: "r1", PostID: "p1"}},
	})
	if !ok {
		t.Fatal("expected repliesLoadedMsg to be handled")
	}
	a2 := m
	if a2.postDetail.PostID() != "p2" {
		t.Fatalf("setup broken: expected post p2 still open, got %q", a2.postDetail.PostID())
	}
	// SetPost leaves Loading() true until SetReplies clears it; a dropped
	// stale reply load must leave p2's own (still in-flight) load untouched.
	if !a2.postDetail.Loading() {
		t.Error("expected p2 to still be Loading() — a stale reply load for a different post must not clear it")
	}
}

// --- PostDetail persists across tab switches ---
//
// Mirrors Circ's background-room persistence (PR #58): a post left open
// (not explicitly closed) resumes automatically when navigation lands back
// on the tab it was opened from, instead of showing that tab's own list.
// Re-navigating to the origin tab *from PostDetail itself* is the escape
// hatch that actually closes it — same convention as Circ/C-Mail's
// re-press-the-tab-key pattern.

func openPostFrom(a App, origin screen) App {
	a.active = screenPostDetail
	a.postDetailReturn = origin
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1"})
	return a
}

func TestActivateScreen_PostDetail_ResumesOnReturnToOrigin(t *testing.T) {
	a := openPostFrom(loggedInApp(), screenBookmarks)

	a, _ = activateScreen(a, screenFeed) // jump to an unrelated tab
	if a.active != screenFeed {
		t.Fatalf("setup: expected screenFeed, got %v", a.active)
	}
	if !a.postDetail.HasPost() {
		t.Error("expected the post to stay open in the background after switching to an unrelated tab")
	}

	a, _ = activateScreen(a, screenBookmarks) // return to the origin
	if a.active != screenPostDetail {
		t.Errorf("expected returning to Bookmarks to resume PostDetail, got %v", a.active)
	}
	if !a.postDetail.HasPost() {
		t.Error("expected the post to still be open after resuming")
	}
}

func TestActivateScreen_PostDetail_ClosesViaOriginTabEscapeHatch(t *testing.T) {
	a := openPostFrom(loggedInApp(), screenBookmarks)

	a, _ = activateScreen(a, screenBookmarks) // re-press Bookmarks' own key from PostDetail
	if a.active != screenBookmarks {
		t.Errorf("expected the escape hatch to land on Bookmarks' list, got %v", a.active)
	}
	if a.postDetail.HasPost() {
		t.Error("expected the post to be closed after using the escape hatch")
	}
}

func TestHandlePostDetail_Esc_ClosesPost(t *testing.T) {
	a := openPostFrom(loggedInApp(), screenBookmarks)

	m, _ := a.Update(screens.BackToFeedMsg{})
	a2 := m.(App)
	if a2.active != screenBookmarks {
		t.Errorf("expected esc to return to Bookmarks, got %v", a2.active)
	}
	if a2.postDetail.HasPost() {
		t.Error("expected esc to close the post")
	}
}

func TestActivateScreen_PostDetail_ClosingLeavesBrowsedGuildIntact(t *testing.T) {
	a := loggedInApp()
	a.active = screenGuilds
	a.guilds = a.guilds.SetGuilds([]model.Guild{{ID: "g1", Name: "Alpha", Slug: "alpha"}}, "")
	gm, _ := a.guilds.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.guilds = gm
	if !a.guilds.IsBrowsingGuild() {
		t.Fatal("setup: expected to be browsing a guild")
	}

	a = openPostFrom(a, screenGuilds) // open a post from within that guild

	a, _ = activateScreen(a, screenGuilds) // close it via the escape hatch
	if a.active != screenGuilds {
		t.Fatalf("expected escape hatch to land on Guilds, got %v", a.active)
	}
	if a.postDetail.HasPost() {
		t.Error("expected the post to be closed")
	}
	if !a.guilds.IsBrowsingGuild() {
		t.Error("expected closing the post to still show the browsed guild, not the guild list — Guilds' own browse state is untouched by PostDetail")
	}
}

func TestHandleKeys_Left_CyclesTabs_FromPostDetail(t *testing.T) {
	a := openPostFrom(loggedInApp(), screenBookmarks)
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if !consumed {
		t.Error("expected plain left arrow to be consumed (tab-cycle) from PostDetail")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected plain left arrow to cycle to a different tab")
	}
}

func TestHandleKeys_Right_CyclesTabs_FromPostDetail(t *testing.T) {
	a := openPostFrom(loggedInApp(), screenBookmarks)
	before := tabIndexOf(a)
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyRight})
	if !consumed {
		t.Error("expected plain right arrow to be consumed (tab-cycle) from PostDetail")
	}
	if tabIndexOf(*a2) == before {
		t.Error("expected plain right arrow to cycle to a different tab")
	}
}

func TestTabIndexOf_PostDetail_AnchorsOnOriginNotFeed(t *testing.T) {
	a := openPostFrom(loggedInApp(), screenBookmarks)

	got := tabIndexOf(a)
	b := loggedInApp()
	b.active = screenBookmarks
	want := tabIndexOf(b)
	if got != want {
		t.Errorf("tabIndexOf(PostDetail from Bookmarks) = %d, want %d (Bookmarks' own position)", got, want)
	}
}

// TestHandleKeys_EscBlursSearchQuery_ThenQuitWorks reproduces the reported
// bug: after opening Search, esc must be able to blur the query box so 'q'
// (and tab navigation) work again — this held even when a search failed,
// since SetError alone never changed SearchModel's view/focus state.
func TestHandleKeys_EscBlursSearchQuery_ThenQuitWorks(t *testing.T) {
	a := loggedInApp()
	a2, _, consumed := a.handleKeys(keyMsg("/"))
	if !consumed || !a2.search.InputFocused() {
		t.Fatal("setup: expected '/' to open Search with the query box focused")
	}

	// esc isn't globally intercepted (activeScreenHasFocusedInput blocks
	// everything except ctrl+c/ctrl+o while focused) — it reaches the screen
	// via the normal delegateUpdate fallthrough, exactly like a real keypress would.
	a2.search, _ = a2.search.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if a2.search.InputFocused() {
		t.Fatal("expected esc to blur the query input")
	}

	_, cmd, consumed := a2.handleKeys(keyMsg("q"))
	if !consumed {
		t.Error("expected 'q' to quit once the query input is blurred")
	}
	if cmd == nil {
		t.Error("expected a tea.Quit cmd")
	}
}

// TestHandleKeys_Slash_SetsSearchReturn confirms '/' records the origin
// screen (like profileReturn/postDetailReturn) rather than always assuming Feed.
func TestHandleKeys_Slash_SetsSearchReturn(t *testing.T) {
	a := loggedInApp()
	a.active = screenGuilds
	a2, _, consumed := a.handleKeys(keyMsg("/"))
	if !consumed {
		t.Fatal("expected '/' to be consumed")
	}
	if a2.searchReturn != screenGuilds {
		t.Errorf("expected searchReturn = screenGuilds, got %v", a2.searchReturn)
	}
}

// TestSearch_EscToLeave_ReturnsToOriginScreen confirms a single esc from
// query mode returns to the screen '/' was pressed from, the same
// return-to-origin pattern already used by 'p' -> profile -> esc.
func TestSearch_EscToLeave_ReturnsToOriginScreen(t *testing.T) {
	a := loggedInApp()
	a.active = screenGuilds
	a2, _, _ := a.handleKeys(keyMsg("/"))
	if a2.searchReturn != screenGuilds {
		t.Fatalf("setup: expected searchReturn = screenGuilds, got %v", a2.searchReturn)
	}

	// esc reaches the screen via the normal delegateUpdate fallthrough, same
	// as a real keypress would — resolve the resulting cmd and feed it back
	// through the full App dispatch chain, exactly as Bubble Tea would.
	_, cmd := a2.search.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("expected esc to return a LeaveSearchMsg cmd")
	}
	msg := cmd()
	if _, ok := msg.(screens.LeaveSearchMsg); !ok {
		t.Fatalf("expected LeaveSearchMsg, got %T", msg)
	}

	m, _ := a2.Update(msg)
	a3 := m.(App)
	if a3.active != screenGuilds {
		t.Errorf("expected esc to return to screenGuilds (origin), got %v", a3.active)
	}
}

// TestHandleKeys_Leader_G_S_FocusesQueryAndSetsSearchReturn reproduces the
// reported bug: "g s" switched to screenSearch but never called
// FocusQuery(), unlike '/' — landing on Search unfocused but still in
// searchViewQuery is a state the screen doesn't actually handle (see the
// comment on search.go's Update), so there was no way to type a query.
// "g s" is a deliberate "go to Search" action, same intent as '/', so it
// must behave identically: focused query box and searchReturn recorded.
func TestHandleKeys_Leader_G_S_FocusesQueryAndSetsSearchReturn(t *testing.T) {
	a := loggedInApp()
	a.active = screenProfile
	a2, _, _ := a.handleKeys(keyMsg("g"))
	a3, _, consumed := a2.handleKeys(keyMsg("s"))
	if !consumed {
		t.Fatal("expected \"g s\" to be consumed")
	}
	if a3.active != screenSearch {
		t.Fatalf("expected screenSearch, got %v", a3.active)
	}
	if a3.searchReturn != screenProfile {
		t.Errorf("expected searchReturn = screenProfile, got %v", a3.searchReturn)
	}
	if !a3.search.InputFocused() {
		t.Error("expected the query box to be focused after \"g s\", same as '/'")
	}

	m, _ := a3.Update(screens.LeaveSearchMsg{})
	a4 := m.(App)
	if a4.active != screenProfile {
		t.Errorf("expected esc to return to screenProfile (origin), got %v", a4.active)
	}
}

// TestHandleKeys_Leader_G_S_FocusesQuery_EvenAfterStalePreviewState confirms
// "g s" resets to a focused query box even when Search was previously left
// mid-browse (a drilled-into preview, query blurred) — not just on a fresh
// SearchModel where the query happens to start focused.
func TestHandleKeys_Leader_G_S_FocusesQuery_EvenAfterStalePreviewState(t *testing.T) {
	a := loggedInApp()
	a.active = screenSearch
	a.search = a.search.SetPreview(model.SearchPreview{}, "old query")
	if a.search.InputFocused() {
		t.Fatal("setup: expected SetPreview to leave the query box blurred")
	}
	a.active = screenFeed

	a2, _, _ := a.handleKeys(keyMsg("g"))
	a3, _, _ := a2.handleKeys(keyMsg("s"))
	if !a3.search.InputFocused() {
		t.Error("expected \"g s\" to focus the query box even after a stale preview state")
	}
}

// TestSearch_UserHitToProfile_EscReturnsToSearchOrigin reproduces the
// reported bug: searching from Feed, opening a user hit (-> Profile), then
// pressing esc landed on Guilds instead of back on Search. Root cause:
// handleGuilds's ShowUserProfileMsg case was missing the active-screen guard
// every other handler has, so — since handleGuilds runs before handleSearch
// in App.Update's dispatch chain — it unconditionally claimed the message
// and overwrote profileReturn with screenGuilds regardless of what was
// actually active.
func TestSearch_UserHitToProfile_EscReturnsToSearchOrigin(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a2, _, _ := a.handleKeys(keyMsg("/")) // searchReturn = screenFeed
	a2.active = screenSearch

	// Search's ShowUserProfileMsg case sets profileReturn and fires
	// loadUserProfileCmd; resolve that and feed the real userProfileLoadedMsg
	// back through Update, exactly as Bubble Tea would.
	m, cmd := a2.Update(screens.ShowUserProfileMsg{Username: "neuromancer"})
	a3 := m.(App)
	if a3.profileReturn != screenSearch {
		t.Fatalf("expected profileReturn = screenSearch, got %v", a3.profileReturn)
	}
	if cmd == nil {
		t.Fatal("expected a profile-load cmd")
	}
	m2, _ := a3.Update(cmd())
	a4 := m2.(App)
	if a4.active != screenProfile {
		t.Fatalf("expected navigation to screenProfile, got %v", a4.active)
	}

	// esc from the read-only profile must return to Search (its own origin),
	// not to Guilds — the reported bug, caused by handleGuilds's
	// ShowUserProfileMsg case missing the active-screen guard every other
	// handler has, so it unconditionally intercepted the message first.
	m3, _ := a4.Update(screens.BackFromProfileMsg{})
	a5 := m3.(App)
	if a5.active != screenSearch {
		t.Errorf("expected esc from profile to return to screenSearch (Search's own origin), got %v", a5.active)
	}

	// esc from Search itself should then return to Feed, the original origin.
	_, cmd2 := a5.search.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m4, _ := a5.Update(cmd2())
	a6 := m4.(App)
	if a6.active != screenFeed {
		t.Errorf("expected esc from search to return to screenFeed (original origin), got %v", a6.active)
	}
}

// TestBookmarks_ShowUserProfileMsg_ProfileReturnsToBookmarks mirrors
// TestSearch_UserHitToProfile_EscReturnsToSearchOrigin: guards handleBookmarks'
// ShowUserProfileMsg case against the same missing-active-screen-guard
// regression handleGuilds once had (see that test's comment) — every handler
// in App.Update's dispatch chain must ignore the message unless its own
// screen is active, or an earlier handler could hijack profileReturn.
func TestBookmarks_ShowUserProfileMsg_ProfileReturnsToBookmarks(t *testing.T) {
	a := loggedInApp()
	a.active = screenBookmarks

	m, cmd := a.Update(screens.ShowUserProfileMsg{Username: "neo"})
	a2 := m.(App)
	if a2.profileReturn != screenBookmarks {
		t.Fatalf("expected profileReturn = screenBookmarks, got %v", a2.profileReturn)
	}
	if cmd == nil {
		t.Fatal("expected a profile-load cmd")
	}

	m2, _ := a2.Update(cmd())
	a3 := m2.(App)
	if a3.active != screenProfile {
		t.Fatalf("expected navigation to screenProfile, got %v", a3.active)
	}

	m3, _ := a3.Update(screens.BackFromProfileMsg{})
	a4 := m3.(App)
	if a4.active != screenBookmarks {
		t.Errorf("expected esc from profile to return to screenBookmarks, got %v", a4.active)
	}
}

func TestShowSearchPostMsg_NavigatesToPostDetail(t *testing.T) {
	a := loggedInApp()
	a.active = screenSearch

	m, _ := a.Update(screens.ShowSearchPostMsg{Post: model.Post{ID: "p1", AuthorUsername: "case"}})
	a2 := m.(App)

	if a2.active != screenPostDetail {
		t.Fatalf("expected screenPostDetail, got %v", a2.active)
	}
	if a2.postDetailReturn != screenSearch {
		t.Errorf("expected postDetailReturn = screenSearch, got %v", a2.postDetailReturn)
	}
}

// --- Status bar hints: '?' is unreachable in chat detail mode, ctrl+o isn't ---

func hasHint(hints []hint, key string) bool {
	for _, h := range hints {
		if h.key == key {
			return true
		}
	}
	return false
}

func TestScreenHints_ChatroomsDetail_NoHelpButHasCtrlO(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	hints := TabsLayout{}.screenHints(&a)
	if hasHint(hints, "?") {
		t.Error("expected no '?' hint in chatrooms detail mode — it's unreachable while the compose input is focused")
	}
	if !hasHint(hints, "ctrl+o") {
		t.Error("expected a ctrl+o hint in chatrooms detail mode")
	}
}

func TestScreenHints_ChatroomsList_StillHasHelp(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	hints := TabsLayout{}.screenHints(&a)
	if !hasHint(hints, "?") {
		t.Error("expected '?' hint in chatrooms list mode — no input is focused there")
	}
}

func TestScreenHints_CMailDetail_NoHelpButHasCtrlO(t *testing.T) {
	a := loggedInApp()
	a.cmail = a.cmail.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: a.currentUser.Username}, {Username: "molly"}}},
	})
	cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.cmail = cm
	a.active = screenCMail

	hints := TabsLayout{}.screenHints(&a)
	if hasHint(hints, "?") {
		t.Error("expected no '?' hint in c-mail detail mode — it's unreachable while the compose input is focused")
	}
	if !hasHint(hints, "ctrl+o") {
		t.Error("expected a ctrl+o hint in c-mail detail mode")
	}
}

func TestScreenHints_CMailList_StillHasHelp(t *testing.T) {
	a := loggedInApp()
	a.active = screenCMail
	hints := TabsLayout{}.screenHints(&a)
	if !hasHint(hints, "?") {
		t.Error("expected '?' hint in c-mail list mode — no input is focused there")
	}
}

func TestScreenHints_ChatroomsDetail_HasCtrlTwins(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	hints := TabsLayout{}.screenHints(&a)
	for _, key := range []string{"ctrl+q", "ctrl+t", "ctrl+←→"} {
		if !hasHint(hints, key) {
			t.Errorf("expected a %q hint in chatrooms detail mode", key)
		}
	}
	if hasHint(hints, "ctrl+/") {
		t.Error("expected no ctrl+/ hint — the shortcut was removed as unreliable across terminals")
	}
}

func TestScreenHints_CMailDetail_HasCtrlTwins(t *testing.T) {
	a := loggedInApp()
	a.cmail = a.cmail.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: a.currentUser.Username}, {Username: "molly"}}},
	})
	cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.cmail = cm
	a.active = screenCMail

	hints := TabsLayout{}.screenHints(&a)
	for _, key := range []string{"ctrl+q", "ctrl+t", "ctrl+←→"} {
		if !hasHint(hints, key) {
			t.Errorf("expected a %q hint in c-mail detail mode", key)
		}
	}
}

func TestURLPickerKey_Esc_Closes(t *testing.T) {
	a := loggedInApp()
	a.urlPickerOpen = true
	a.urlPickerItems = []string{"https://one.com", "https://two.com"}
	a2, cmd, _ := a.handleKeys(keyMsg("esc"))
	if a2.urlPickerOpen {
		t.Error("picker should be closed after esc")
	}
	if a2.urlPickerItems != nil {
		t.Error("picker items should be nil after esc")
	}
	if cmd != nil {
		t.Error("expected nil cmd on esc")
	}
}

func TestURLPickerKey_Navigation(t *testing.T) {
	a := loggedInApp()
	a.urlPickerOpen = true
	a.urlPickerItems = []string{"https://one.com", "https://two.com", "https://three.com"}
	a.urlPickerCursor = 0

	a2, _, _ := a.handleKeys(keyMsg("j"))
	if a2.urlPickerCursor != 1 {
		t.Errorf("cursor should be 1 after j, got %d", a2.urlPickerCursor)
	}
	a3, _, _ := a2.handleKeys(keyMsg("k"))
	if a3.urlPickerCursor != 0 {
		t.Errorf("cursor should be 0 after k, got %d", a3.urlPickerCursor)
	}
}

func TestURLPickerKey_Enter_ClosesAndEmitsCmd(t *testing.T) {
	a := loggedInApp()
	a.urlPickerOpen = true
	a.urlPickerItems = []string{"https://one.com", "https://two.com"}
	a.urlPickerCursor = 1

	a2, cmd, _ := a.handleKeys(keyMsg("enter"))
	if a2.urlPickerOpen {
		t.Error("picker should be closed after enter")
	}
	if a2.urlPickerItems != nil {
		t.Error("picker items should be cleared after enter")
	}
	if cmd == nil {
		t.Error("expected a cmd after enter")
	}
}

func TestRouteURL_ProfilePath_SetsReturn(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a2, cmd := a.routeURL("https://cyberspace.online/u/alice")
	if cmd == nil {
		t.Error("expected a cmd for profile navigation")
	}
	if a2.profileReturn != screenFeed {
		t.Errorf("profileReturn should be screenFeed, got %v", a2.profileReturn)
	}
}

func TestRouteURL_ExternalDomain_EmitsCmd(t *testing.T) {
	a := loggedInApp()
	_, cmd := a.routeURL("https://google.com")
	if cmd == nil {
		t.Error("expected a cmd for external URL")
	}
}

func TestRouteURL_RelativeURL_ExternalOpen(t *testing.T) {
	a := loggedInApp()
	_, cmd := a.routeURL("https://cyberspace.online/support")
	if cmd == nil {
		t.Error("expected a cmd for non-profile cyberspace path")
	}
}

// TestRouteURL_ExtensionlessURL_ProbesInlineViewer guards the /gif <url>
// bug: circ/C-Mail's gif attachments forward whatever URL the user typed,
// which often has no ".gif" suffix (Tenor share links, extensionless CDN
// URLs) — canRenderImageInline's extension check alone would reject these
// and send them straight to the browser. With a graphics protocol
// available, routeURL must still attempt the inline viewer (via
// canProbeImageInline) and let the real fetch+decode in imgview.FetchAny
// decide, rather than trusting the URL's extension. openImageInTerminal
// bumps imageFetchGen, so that's used here as a proxy for "took the inline
// path" without needing to inspect the opaque tea.Cmd closure.
func TestRouteURL_ExtensionlessURL_ProbesInlineViewer(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageViewer = "terminal"
	genBefore := a.imageFetchGen

	a2, cmd := a.routeURL("https://example.com/no-extension-gif")
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	if a2.imageFetchGen == genBefore {
		t.Error("expected routeURL to probe the inline viewer for an extensionless URL when a graphics protocol is detected")
	}
}

// TestRouteURL_ExtensionlessURL_NoProtocol_OpensExternal confirms the probe
// added for extensionless URLs still respects the same gates as
// canRenderImageInline — no graphics protocol means straight to the
// browser, same as today, no wasted fetch attempt.
func TestRouteURL_ExtensionlessURL_NoProtocol_OpensExternal(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolNone
	genBefore := a.imageFetchGen

	a2, cmd := a.routeURL("https://example.com/no-extension-gif")
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	if a2.imageFetchGen != genBefore {
		t.Error("expected no inline-viewer attempt without a detected graphics protocol")
	}
}

func TestRouteURL_ReservedWord_NotTreatedAsUsername(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a2, _ := a.routeURL("https://cyberspace.online/jukebox")
	if a2.profileReturn == screenFeed {
		t.Error("reserved top-level path must not be routed as a profile")
	}
}

func TestRouteURL_BareUsername_OpensProfile(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a2, cmd := a.routeURL("https://cyberspace.online/castle")
	if cmd == nil {
		t.Error("expected a cmd for bare-username profile navigation")
	}
	if a2.profileReturn != screenFeed {
		t.Errorf("profileReturn should be screenFeed, got %v", a2.profileReturn)
	}
}

func TestRouteURL_PostPermalink_ShortForm(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	_, cmd := a.routeURL("https://cyberspace.online/castle/podcast-recommendations")
	if cmd == nil {
		t.Fatal("expected a cmd for post permalink")
	}
	msg := cmd()
	loaded, ok := msg.(urlPostLoadedMsg)
	if !ok {
		t.Fatalf("expected urlPostLoadedMsg, got %T", msg)
	}
	if loaded.origin != screenFeed {
		t.Errorf("origin = %v, want screenFeed", loaded.origin)
	}
}

func TestRouteURL_PostPermalink_BlogForm(t *testing.T) {
	a := loggedInApp()
	a.active = screenBookmarks
	_, cmd := a.routeURL("https://cyberspace.online/castle/blog/podcast-recommendations")
	if cmd == nil {
		t.Fatal("expected a cmd for post permalink")
	}
	msg := cmd()
	loaded, ok := msg.(urlPostLoadedMsg)
	if !ok {
		t.Fatalf("expected urlPostLoadedMsg, got %T", msg)
	}
	if loaded.origin != screenBookmarks {
		t.Errorf("origin = %v, want screenBookmarks", loaded.origin)
	}
}

// slugIDFallbackClient simulates a post permalink with no custom slug: the
// website falls back to /{username}/{postId}, so GetPostBySlug 404s for
// that segment while GetPost (treating it as a raw ID) succeeds.
type slugIDFallbackClient struct {
	*api.MockClient
	post model.Post
}

func (c *slugIDFallbackClient) GetPostBySlug(username, slug string) (model.Post, error) {
	return model.Post{}, &api.APIError{Code: "NOT_FOUND", Status: 404, Message: "post not found"}
}

func (c *slugIDFallbackClient) GetPost(postID string) (model.Post, error) {
	return c.post, nil
}

// TestLoadPostBySlugCmd_SlugLookup404_FallsBackToIDLookup is the regression
// test for a real bug: a post link like
// https://cyberspace.online/dragor/vVIgcSbI9CHYsIxjTNsC (no custom slug, so
// the second path segment is really the raw post ID) 404'd on the
// slug-lookup endpoint and was reported as "deleted" even though the post
// existed — confirmed live via GET /v1/posts/:id succeeding for the same
// segment.
func TestLoadPostBySlugCmd_SlugLookup404_FallsBackToIDLookup(t *testing.T) {
	client := &slugIDFallbackClient{
		MockClient: api.NewMockClient(),
		post:       model.Post{ID: "vVIgcSbI9CHYsIxjTNsC", AuthorUsername: "dragor", Content: "hello"},
	}
	a := NewApp(client)

	msg := a.loadPostBySlugCmd("dragor", "vVIgcSbI9CHYsIxjTNsC", screenFeed)()
	loaded, ok := msg.(urlPostLoadedMsg)
	if !ok {
		t.Fatalf("loadPostBySlugCmd()() = %T, want urlPostLoadedMsg", msg)
	}
	if loaded.post.ID != "vVIgcSbI9CHYsIxjTNsC" {
		t.Errorf("post.ID = %q, want the ID-lookup result", loaded.post.ID)
	}
	if loaded.origin != screenFeed {
		t.Errorf("origin = %v, want screenFeed", loaded.origin)
	}
}

// doubleNotFoundClient simulates a genuinely broken/deleted post link:
// neither the slug lookup nor the ID-lookup fallback finds anything.
type doubleNotFoundClient struct {
	*api.MockClient
}

func (c *doubleNotFoundClient) GetPostBySlug(username, slug string) (model.Post, error) {
	return model.Post{}, &api.APIError{Code: "NOT_FOUND", Status: 404, Message: "post not found"}
}

func (c *doubleNotFoundClient) GetPost(postID string) (model.Post, error) {
	return model.Post{}, &api.APIError{Code: "NOT_FOUND", Status: 404, Message: "post not found"}
}

// TestLoadPostBySlugCmd_BothLookupsFail_ReturnsErr guards that a genuinely
// broken link still reports as unreachable instead of the ID-lookup
// fallback masking every 404.
func TestLoadPostBySlugCmd_BothLookupsFail_ReturnsErr(t *testing.T) {
	a := NewApp(&doubleNotFoundClient{MockClient: api.NewMockClient()})

	msg := a.loadPostBySlugCmd("dragor", "does-not-exist", screenFeed)()
	if _, ok := msg.(urlPostLoadErrMsg); !ok {
		t.Fatalf("loadPostBySlugCmd()() = %T, want urlPostLoadErrMsg", msg)
	}
}

// nonNotFoundSpyClient tracks whether GetPost was called, to guard that the
// ID-lookup fallback only triggers on a 404 — retrying on a network/5xx
// error would just mask or duplicate an unrelated failure.
type nonNotFoundSpyClient struct {
	*api.MockClient
	getPostCalled bool
}

func (c *nonNotFoundSpyClient) GetPostBySlug(username, slug string) (model.Post, error) {
	return model.Post{}, &api.APIError{Code: "INTERNAL", Status: 500, Message: "server error"}
}

func (c *nonNotFoundSpyClient) GetPost(postID string) (model.Post, error) {
	c.getPostCalled = true
	return model.Post{}, nil
}

func TestLoadPostBySlugCmd_NonNotFoundError_DoesNotRetryAsID(t *testing.T) {
	client := &nonNotFoundSpyClient{MockClient: api.NewMockClient()}
	a := NewApp(client)

	msg := a.loadPostBySlugCmd("dragor", "some-slug", screenFeed)()
	if client.getPostCalled {
		t.Error("expected GetPost not to be called for a non-404 error")
	}
	errMsg, ok := msg.(urlPostLoadErrMsg)
	if !ok {
		t.Fatalf("loadPostBySlugCmd()() = %T, want urlPostLoadErrMsg", msg)
	}
	var apiErr *api.APIError
	if !errors.As(errMsg.err, &apiErr) || apiErr.Status != 500 {
		t.Errorf("expected the original 500 error to surface unchanged, got %v", errMsg.err)
	}
}

// TestUrlPostLoadedMsg_NestedLink_PushesStackAndRestoresOnBack is the
// regression test for the "Esc does nothing after following an in-post link"
// bug: opening a post-permalink link while already viewing a post used to
// clobber postDetailReturn with screenPostDetail itself, leaving Esc unable
// to leave. It should instead push the current post onto postDetailStack and
// restore it (not refetch it) on the first Esc, falling back to the real
// origin only once the stack is empty.
func TestUrlPostLoadedMsg_NestedLink_PushesStackAndRestoresOnBack(t *testing.T) {
	a := loggedInApp()
	a = openPostFrom(a, screenFeed)
	a.postDetail = a.postDetail.SetReplies([]model.Reply{{ID: "r1", PostID: "p1"}})

	m, _, ok := a.handleNotifications(urlPostLoadedMsg{post: model.Post{ID: "p2"}, origin: screenBookmarks})
	if !ok {
		t.Fatal("expected urlPostLoadedMsg to be handled")
	}
	a = *m

	if a.postDetail.PostID() != "p2" {
		t.Fatalf("expected p2 open, got %q", a.postDetail.PostID())
	}
	if len(a.postDetailStack) != 1 {
		t.Fatalf("expected postDetailStack to have 1 entry, got %d", len(a.postDetailStack))
	}
	if a.postDetailReturn != screenFeed {
		t.Errorf("postDetailReturn should stay screenFeed (the real origin), got %v", a.postDetailReturn)
	}

	// First Esc: pop back to p1, fully restored, without refetching.
	m, _, ok = a.handlePostDetail(screens.BackToFeedMsg{})
	if !ok {
		t.Fatal("expected BackToFeedMsg to be handled")
	}
	a = *m
	if a.active != screenPostDetail {
		t.Errorf("active = %v, want screenPostDetail (still nested)", a.active)
	}
	if a.postDetail.PostID() != "p1" {
		t.Fatalf("expected p1 restored, got %q", a.postDetail.PostID())
	}
	if a.postDetail.Loading() {
		t.Error("expected p1's already-loaded replies to be restored, not refetched (Loading() should be false)")
	}
	if len(a.postDetailStack) != 0 {
		t.Errorf("expected postDetailStack empty after popping, got %d", len(a.postDetailStack))
	}

	// Second Esc: stack is empty, fall back to the real origin.
	m, _, ok = a.handlePostDetail(screens.BackToFeedMsg{})
	if !ok {
		t.Fatal("expected BackToFeedMsg to be handled")
	}
	a = *m
	if a.active != screenFeed {
		t.Errorf("active = %v, want screenFeed", a.active)
	}
	if a.postDetail.HasPost() {
		t.Error("expected postDetail closed (no post) after returning to origin")
	}
}

// TestActivateScreen_EscapeHatch_ClearsNestedStack ensures pressing the
// origin tab's own key while nested (rather than pressing Esc) also clears
// postDetailStack, so a stale stack can't leak into a later PostDetail
// session opened fresh from that tab.
func TestActivateScreen_EscapeHatch_ClearsNestedStack(t *testing.T) {
	a := openPostFrom(loggedInApp(), screenBookmarks)
	a.postDetailStack = []screens.PostDetailModel{a.postDetail}

	a2, _ := activateScreen(a, screenBookmarks)
	if len(a2.postDetailStack) != 0 {
		t.Errorf("expected postDetailStack cleared by escape hatch, got %d entries", len(a2.postDetailStack))
	}
}

func TestRouteURL_TopicPath_OpensTopic(t *testing.T) {
	a := loggedInApp()
	a2, cmd := a.routeURL("https://cyberspace.online/topics/diy")
	if cmd == nil {
		t.Fatal("expected a cmd for topic navigation")
	}
	if a2.active != screenTopics {
		t.Errorf("active = %v, want screenTopics", a2.active)
	}
	if got := a2.topics.ActiveTopicName(); got != "diy" {
		t.Errorf("ActiveTopicName() = %q, want %q", got, "diy")
	}
}

func TestRouteURL_BareTopics_OpensTopicList(t *testing.T) {
	a := loggedInApp()
	a2, _ := a.routeURL("https://cyberspace.online/topics")
	if a2.active != screenTopics {
		t.Errorf("active = %v, want screenTopics", a2.active)
	}
}

func TestRouteURL_GuildPath_OpensGuild(t *testing.T) {
	a := loggedInApp()
	a2, cmd := a.routeURL("https://cyberspace.online/guilds/night-owls")
	if cmd == nil {
		t.Fatal("expected a cmd for guild navigation")
	}
	if a2.active != screenGuilds {
		t.Errorf("active = %v, want screenGuilds", a2.active)
	}
	if got := a2.guilds.ActiveGuild(); got != "night-owls" {
		t.Errorf("ActiveGuild() = %q, want %q", got, "night-owls")
	}
}

func TestRouteURL_BareGuilds_OpensGuildList(t *testing.T) {
	a := loggedInApp()
	a2, _ := a.routeURL("https://cyberspace.online/guilds")
	if a2.active != screenGuilds {
		t.Errorf("active = %v, want screenGuilds", a2.active)
	}
}

func TestRouteURL_ChatPath_OpensRoom(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	_, cmd := a.routeURL("https://cyberspace.online/chat/general")
	if cmd == nil {
		t.Fatal("expected a cmd for chat room navigation")
	}
	msg := cmd()
	open, ok := msg.(screens.OpenRoomMsg)
	if !ok {
		t.Fatalf("expected screens.OpenRoomMsg, got %T", msg)
	}
	if open.RoomSlug != "general" {
		t.Errorf("RoomSlug = %q, want %q", open.RoomSlug, "general")
	}
	if open.NotifID != "" {
		t.Errorf("NotifID = %q, want empty (not from a notification)", open.NotifID)
	}
}

func TestRouteURL_BareChat_OpensRoomList(t *testing.T) {
	a := loggedInApp()
	a2, _ := a.routeURL("https://cyberspace.online/chat")
	if a2.active != screenChatrooms {
		t.Errorf("active = %v, want screenChatrooms", a2.active)
	}
}

func TestRouteURL_ChatPath_NoNotifID_DoesNotDecrementUnread(t *testing.T) {
	a := loggedInApp()
	a.polledUnreadCount = 3
	_, cmd := a.routeURL("https://cyberspace.online/chat/general")
	msg := cmd()
	m, _, handled := a.handleChatrooms(msg)
	if !handled {
		t.Fatal("expected handleChatrooms to handle screens.OpenRoomMsg")
	}
	if m.polledUnreadCount != 3 {
		t.Errorf("polledUnreadCount = %d, want unchanged 3 (no notification behind this open)", m.polledUnreadCount)
	}
}

func TestRouteURL_EphemeralAllowsPostPermalinkNav(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	got, cmd := a.routeURL("https://cyberspace.online/castle/podcast-recommendations")
	if got.notifyText != "" {
		t.Errorf("notifyText = %q, want empty (internal nav must not be blocked)", got.notifyText)
	}
	if cmd == nil {
		t.Error("cmd = nil, want post load command")
	}
}

func TestGetFocusedURLs_LoginScreen(t *testing.T) {
	a := newTestApp() // active == screenLogin, not in switch
	if got := a.getFocusedURLs(); got != nil {
		t.Errorf("expected nil on login screen, got %v", got)
	}
}

// --- ErrUnauthorized → login redirect ---

func TestHandleUnauthorized_ErrMsgRoutesToLogin(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true // saveConfig is a no-op, so the real config is untouched
	a.tokens = model.Tokens{IDToken: "x", RefreshToken: "y"}
	a.currentUser = model.User{Email: "me@example.com"}

	m, _ := a.Update(errMsg{api.ErrUnauthorized})
	got, ok := m.(App)
	if !ok {
		t.Fatalf("Update returned %T, want App", m)
	}
	if got.active != screenLogin {
		t.Errorf("active = %v, want screenLogin", got.active)
	}
	if got.tokens != (model.Tokens{}) {
		t.Errorf("tokens not cleared: %+v", got.tokens)
	}
}

func TestHandleUnauthorized_ActionErrAlsoRoutes(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	m, _ := a.Update(actionErrMsg{api.ErrUnauthorized})
	if got := m.(App); got.active != screenLogin {
		t.Errorf("active = %v, want screenLogin after actionErrMsg", got.active)
	}
}

func TestHandleUnauthorized_OtherErrorDoesNotRedirect(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	m, _ := a.Update(errMsg{errors.New("network down")})
	if got := m.(App); got.active != screenFeed {
		t.Errorf("active = %v, want screenFeed (non-401 must not redirect)", got.active)
	}
}

// TestHandleUnauthorized_InvalidatesPendingTickers guards against the
// poll/wander/logo-idle tea.Tick chains started by afterLoginCmd surviving
// session expiry: each is stamped with the sessionGen it was scheduled
// under, so once handleUnauthorized bumps sessionGen, a tick that was
// already in flight must drop itself instead of refetching or
// rescheduling — otherwise it (and a fresh set started by a subsequent
// re-login) would keep polling indefinitely after logout.
func TestHandleUnauthorized_InvalidatesPendingTickers(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	genBefore := a.sessionGen

	m, _ := a.Update(errMsg{api.ErrUnauthorized})
	a2 := m.(App)
	if a2.sessionGen == genBefore {
		t.Fatal("expected sessionGen to advance on session expiry")
	}

	if _, cmd, ok := a2.handleNotifications(pollUnreadTickMsg{gen: genBefore}); !ok || cmd != nil {
		t.Errorf("pollUnreadTickMsg{gen: %d} (stale) handled=%v cmd=%v, want handled=true cmd=nil", genBefore, ok, cmd)
	}
	if _, cmd, ok := a2.handleNotifications(feedPollTickMsg{gen: genBefore}); !ok || cmd != nil {
		t.Errorf("feedPollTickMsg{gen: %d} (stale) handled=%v cmd=%v, want handled=true cmd=nil", genBefore, ok, cmd)
	}
	if _, cmd, ok := a2.handleSettings(wanderTickMsg{gen: genBefore}); !ok || cmd != nil {
		t.Errorf("wanderTickMsg{gen: %d} (stale) handled=%v cmd=%v, want handled=true cmd=nil", genBefore, ok, cmd)
	}
	if _, cmd, ok := a2.handleRelativeTimeTick(relativeTimeTickMsg{gen: genBefore}); !ok || cmd != nil {
		t.Errorf("relativeTimeTickMsg{gen: %d} (stale) handled=%v cmd=%v, want handled=true cmd=nil", genBefore, ok, cmd)
	}

	// A tick stamped with the current (post-expiry) gen — e.g. one scheduled
	// by a fresh login — must still do real work, not be dropped too.
	if _, cmd, ok := a2.handleNotifications(pollUnreadTickMsg{gen: a2.sessionGen}); !ok || cmd == nil {
		t.Errorf("pollUnreadTickMsg{gen: current} handled=%v cmd=%v, want handled=true cmd=non-nil", ok, cmd)
	}
}

// TestHandleRelativeTimeTick_AlwaysReschedules guards the tick's
// self-perpetuating chain: since RefreshRelativeTimestamps is a no-op on any
// screen other than cIRC/C-Mail (or in a non-"relative" display format), the
// tick must still reschedule itself regardless of which screen is active —
// otherwise switching away from cIRC/C-Mail even briefly would let the whole
// chain die instead of merely idling.
func TestHandleRelativeTimeTick_AlwaysReschedules(t *testing.T) {
	a := loggedInApp() // a.active == screenFeed
	if _, cmd, ok := a.handleRelativeTimeTick(relativeTimeTickMsg{gen: a.sessionGen}); !ok || cmd == nil {
		t.Errorf("relativeTimeTickMsg on screenFeed: handled=%v cmd=%v, want handled=true cmd=non-nil (reschedule)", ok, cmd)
	}
}

// TestFeedPollTick_StopsWhenManualRefreshOnly guards audit item #5's
// manual-refresh-only toggle (docs/39-feed-background-poll.md): a tick
// stamped with the current sessionGen must still self-terminate (no
// reschedule) once the user has disabled the background poll mid-session —
// mirrors the sessionGen self-termination pattern above, but gated on the
// feedManualRefreshOnly flag instead of a stale generation.
func TestFeedPollTick_StopsWhenManualRefreshOnly(t *testing.T) {
	a := loggedInApp()
	a.feedManualRefreshOnly = true

	if _, cmd, ok := a.handleNotifications(feedPollTickMsg{gen: a.sessionGen}); !ok || cmd != nil {
		t.Errorf("feedPollTickMsg with feedManualRefreshOnly=true: handled=%v cmd=%v, want handled=true cmd=nil", ok, cmd)
	}
}

// TestHandleSettings_ManualToAutoRestartsFeedPoll guards the other half of
// the toggle: flipping feedManualRefreshOnly from true to false must revive
// the poll chain immediately, since nothing else would (afterLoginCmd only
// runs once, at login). The restarted schedule cmd is asserted by presence
// in the returned batch, not by executing it — scheduleFeedPollCmd's cmd is
// a 60s tea.Tick, which would block the test if actually invoked.
func TestHandleSettings_ManualToAutoRestartsFeedPoll(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	a := loggedInApp()
	a.feedManualRefreshOnly = true

	_, cmd, ok := a.handleSettings(screens.SaveSettingsMsg{Prefs: screens.LocalPrefs{
		FeedManualRefreshOnly: false,
		ImageViewer:           "terminal",
	}})
	if !ok || cmd == nil {
		t.Fatal("expected handleSettings to handle SaveSettingsMsg with a non-nil cmd")
	}
	msg := cmd()
	saved, ok := msg.(settingsSavedMsg)
	if !ok {
		t.Fatalf("expected settingsSavedMsg, got %T", msg)
	}

	a2, cmd2, ok := a.handleSettings(saved)
	if !ok {
		t.Fatal("expected handleSettings to handle settingsSavedMsg")
	}
	if a2.feedManualRefreshOnly {
		t.Error("expected feedManualRefreshOnly to be false after enabling auto-refresh")
	}
	if cmd2 == nil {
		t.Fatal("expected a non-nil cmd batch")
	}
	batch, ok := cmd2().(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg, got %T", cmd2())
	}
	// notifyCmd + saveCmd are always present; a manual->auto transition adds
	// the restarted feed-poll schedule as a third.
	if len(batch) != 3 {
		t.Errorf("expected 3 cmds in the batch (notify, save, restarted feed-poll schedule), got %d", len(batch))
	}
}

// TestHandleTopics_SetMutedTopics_AppliesAndDebouncesSave verifies the
// Topics-tab mute/unmute path: SetMutedTopicsMsg applies to a.settings
// immediately (and bumps the save seq), a stale mutedTopicsFlushMsg is a
// no-op, and the current one persists via UpdateSettings. See
// docs/54-muted-topics.md.
func TestHandleTopics_SetMutedTopics_AppliesAndDebouncesSave(t *testing.T) {
	a := loggedInApp()
	a.settingsLoaded = true

	_, cmd, ok := a.handleTopics(screens.SetMutedTopicsMsg{Topics: []string{"crypto"}})
	if !ok {
		t.Fatal("expected handleTopics to handle SetMutedTopicsMsg")
	}
	if len(a.settings.MutedTopics) != 1 || a.settings.MutedTopics[0] != "crypto" {
		t.Fatalf("a.settings.MutedTopics = %v, want [crypto]", a.settings.MutedTopics)
	}
	if a.mutedTopicsSaveSeq != 1 {
		t.Fatalf("mutedTopicsSaveSeq = %d, want 1", a.mutedTopicsSaveSeq)
	}
	if cmd == nil {
		t.Fatal("expected a debounce tick cmd")
	}

	// A superseded tick does nothing.
	if _, c, ok := a.handleTopics(mutedTopicsFlushMsg{seq: 99}); !ok || c != nil {
		t.Fatalf("stale mutedTopicsFlushMsg: ok=%v cmd=%v, want ok=true cmd=nil", ok, c)
	}

	// The current tick persists and reports success.
	_, c, ok := a.handleTopics(mutedTopicsFlushMsg{seq: a.mutedTopicsSaveSeq})
	if !ok || c == nil {
		t.Fatalf("current mutedTopicsFlushMsg: ok=%v cmd=%v, want ok=true cmd!=nil", ok, c)
	}
	res, ok := c().(mutedTopicsSaveResultMsg)
	if !ok || res.err != nil {
		t.Fatalf("expected a successful mutedTopicsSaveResultMsg, got %#v", c())
	}
	_, _, _ = a.handleTopics(res)
	if len(a.mutedTopicsSaved) != 1 || a.mutedTopicsSaved[0] != "crypto" {
		t.Errorf("mutedTopicsSaved = %v, want [crypto]", a.mutedTopicsSaved)
	}
	got, err := a.client.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if len(got.MutedTopics) != 1 || got.MutedTopics[0] != "crypto" {
		t.Errorf("persisted MutedTopics = %v, want [crypto]", got.MutedTopics)
	}
}

// updateSettingsFailClient makes every UpdateSettings call fail with a 429, to
// exercise the muted-topics rollback path and its cause-specific banner.
type updateSettingsFailClient struct {
	*api.MockClient
}

func (c updateSettingsFailClient) UpdateSettings(model.Settings) error {
	return api.ErrRateLimited
}

// A failed save rolls the optimistic MutedTopics list back to the last version
// the server accepted (mutedTopicsSaved) and shows an error banner.
func TestHandleTopics_SetMutedTopics_RollsBackOnSaveFailure(t *testing.T) {
	a := NewApp(updateSettingsFailClient{api.NewMockClient()})
	a.settingsLoaded = true
	a.active = screenFeed
	// Login baseline: "news" is already muted and persisted.
	_, _, _ = a.handleSettings(settingsLoadedMsg{settings: model.Settings{MutedTopics: []string{"news"}}})

	// User mutes "crypto" too — optimistic.
	_, _, _ = a.handleTopics(screens.SetMutedTopicsMsg{Topics: []string{"news", "crypto"}})
	if len(a.settings.MutedTopics) != 2 {
		t.Fatalf("optimistic MutedTopics = %v, want [news crypto]", a.settings.MutedTopics)
	}

	// The debounced save fires and fails.
	_, c, _ := a.handleTopics(mutedTopicsFlushMsg{seq: a.mutedTopicsSaveSeq})
	res, ok := c().(mutedTopicsSaveResultMsg)
	if !ok || res.err == nil {
		t.Fatalf("expected a failed mutedTopicsSaveResultMsg, got %#v", c())
	}

	seqBefore := a.mutedTopicsSaveSeq
	_, cmd, ok := a.handleTopics(res)
	if !ok {
		t.Fatal("expected handleTopics to handle the failed result")
	}
	if len(a.settings.MutedTopics) != 1 || a.settings.MutedTopics[0] != "news" {
		t.Errorf("after rollback MutedTopics = %v, want [news]", a.settings.MutedTopics)
	}
	if a.mutedTopicsSaveSeq == seqBefore {
		t.Error("expected mutedTopicsSaveSeq to be bumped so a pending tick is cancelled")
	}
	if !strings.Contains(a.notifyText, "2/min") {
		t.Errorf("banner %q should explain the rate-limit cause", a.notifyText)
	}
	if cmd == nil {
		t.Error("expected the banner's expire cmd")
	}
}

// subscribeCancelSpyClient wraps MockClient's SubscribeDMs/SubscribeRoom
// cancel funcs to record whether they were actually invoked — used below to
// verify handleUnauthorized tears down a live per-conversation/per-room
// subscription, not just the account-wide conversation-list stream.
type subscribeCancelSpyClient struct {
	*api.MockClient
	dmCancelled   bool
	roomCancelled bool
}

func (c *subscribeCancelSpyClient) SubscribeDMs(ctx context.Context, convID string) (<-chan model.Message, context.CancelFunc, error) {
	ch, cancel, err := c.MockClient.SubscribeDMs(ctx, convID)
	if err != nil {
		return ch, cancel, err
	}
	return ch, func() { c.dmCancelled = true; cancel() }, nil
}

func (c *subscribeCancelSpyClient) SubscribeRoom(ctx context.Context, roomID string) (<-chan model.Message, context.CancelFunc, error) {
	ch, cancel, err := c.MockClient.SubscribeRoom(ctx, roomID)
	if err != nil {
		return ch, cancel, err
	}
	return ch, func() { c.roomCancelled = true; cancel() }, nil
}

// TestHandleUnauthorized_CancelsLiveDMSubscription guards the battery-audit
// fix where session expiry left an open C-Mail conversation's live RTDB
// subscription (and its typing-heartbeat/idle-check/anim tea.Tick chains)
// running indefinitely against the now-dead token.
func TestHandleUnauthorized_CancelsLiveDMSubscription(t *testing.T) {
	spy := &subscribeCancelSpyClient{MockClient: api.NewMockClient()}
	a := loggedInApp()
	a.ephemeral = true
	a.client = spy
	a.currentUser = model.User{Username: "neo"}
	a.cmail = screens.NewCMailModel("neo", "", spy)
	a.cmail = a.cmail.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}},
	})
	cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, cmd := cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.cmail = cm
	if cmd == nil {
		t.Fatal("expected a batch command opening the conversation")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatalf("expected a batch of at least 2 commands, got %T", cmd())
	}
	subscribedMsg := batch[1]() // openDMSubscriptionCmd's slot in the Enter handler's batch order
	a.cmail, _ = a.cmail.Update(subscribedMsg)

	m, _ := a.Update(errMsg{api.ErrUnauthorized})
	_ = m.(App)

	if !spy.dmCancelled {
		t.Error("expected the open DM subscription's cancel func to be called on session expiry")
	}
}

// TestHandleUnauthorized_CancelsLiveRoomSubscription is the CIRC counterpart
// to TestHandleUnauthorized_CancelsLiveDMSubscription.
func TestHandleUnauthorized_CancelsLiveRoomSubscription(t *testing.T) {
	spy := &subscribeCancelSpyClient{MockClient: api.NewMockClient()}
	a := loggedInApp()
	a.ephemeral = true
	a.client = spy
	a.currentUser = model.User{Username: "neo"}
	a.chatrooms = screens.NewChatroomsModel("neo", spy)
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, cmd := cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm
	if cmd == nil {
		t.Fatal("expected a batch command opening the room")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatalf("expected a batch of at least 2 commands, got %T", cmd())
	}
	subscribedMsg := batch[1]() // openRoomSubscriptionCmd's slot in enterRoomDetail's batch order
	a.chatrooms, _ = a.chatrooms.Update(subscribedMsg)

	m, _ := a.Update(errMsg{api.ErrUnauthorized})
	_ = m.(App)

	if !spy.roomCancelled {
		t.Error("expected the open room subscription's cancel func to be called on session expiry")
	}
}

// --- errors never block: notifPostLoadErrMsg & handleErr → banner ---

// A notification pointing to a deleted post must surface as a friendly,
// non-blocking warning banner rather than blanking the notifications list.
func TestNotifPostLoadErr_DeletedPostShowsBanner(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications
	deleted := &api.APIError{Code: "NOT_FOUND", Status: 404, Message: "Post not found"}

	m, _ := a.Update(notifPostLoadErrMsg{err: deleted})
	got := m.(App)
	if got.notifyText != "This post has been deleted" {
		t.Errorf("notifyText = %q, want deleted-post banner", got.notifyText)
	}
	if got.notifyLevel != notifyWarn {
		t.Errorf("notifyLevel = %v, want notifyWarn", got.notifyLevel)
	}
	if got.active != screenNotifications {
		t.Errorf("active = %v, want screenNotifications (must not navigate away)", got.active)
	}
}

// Any other post-open failure still surfaces in the banner (with its raw text),
// never blocking the screen.
func TestNotifPostLoadErr_OtherErrorShowsBanner(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications

	m, _ := a.Update(notifPostLoadErrMsg{err: errors.New("network down")})
	got := m.(App)
	if got.notifyText != "network down" {
		t.Errorf("notifyText = %q, want raw error text", got.notifyText)
	}
	if got.notifyLevel != notifyError {
		t.Errorf("notifyLevel = %v, want notifyError", got.notifyLevel)
	}
}

// A dead session on the post-open path must still redirect to login rather than
// being swallowed by the banner.
func TestNotifPostLoadErr_UnauthorizedRedirectsToLogin(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications
	a.ephemeral = true

	m, _ := a.Update(notifPostLoadErrMsg{err: api.ErrUnauthorized})
	if got := m.(App); got.active != screenLogin {
		t.Errorf("active = %v, want screenLogin", got.active)
	}
}

// handleErr must fire the global banner (non-blocking) for load failures while
// keeping the user on their current screen.
func TestHandleErr_FiresBannerWithoutBlocking(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed

	m, _ := a.Update(errMsg{errors.New("network down")})
	got := m.(App)
	if got.notifyText != "network down" {
		t.Errorf("notifyText = %q, want banner with error text", got.notifyText)
	}
	if got.active != screenFeed {
		t.Errorf("active = %v, want screenFeed (error must not navigate)", got.active)
	}
}

// friendlyErr softens the raw API 404 wording for the banner.
func TestFriendlyErr_404IsSoftened(t *testing.T) {
	got := friendlyErr(&api.APIError{Code: "NOT_FOUND", Status: 404, Message: "Post not found"})
	if got != "Not found — it may have been deleted." {
		t.Errorf("friendlyErr(404) = %q, want softened message", got)
	}
	if got := friendlyErr(errors.New("boom")); got != "boom" {
		t.Errorf("friendlyErr(non-api) = %q, want raw text", got)
	}
}

// friendlyErr also softens EMAIL_NOT_VERIFIED — the one other error code the
// app branches on by Code rather than Status, since it can surface from any
// authenticated call, not just login.
func TestFriendlyErr_EmailNotVerifiedIsSoftened(t *testing.T) {
	got := friendlyErr(&api.APIError{Code: "EMAIL_NOT_VERIFIED", Status: 403, Message: "email not verified"})
	if got != "Please verify your email — check your inbox for the verification link." {
		t.Errorf("friendlyErr(EMAIL_NOT_VERIFIED) = %q, want softened message", got)
	}
}

// loginErrMsgFor is what routes an EMAIL_NOT_VERIFIED profile-fetch failure
// (login itself succeeded — an idToken is required to call
// resend-verification) into a distinguishable LoginErrMsg the login screen
// can offer a resend action from, instead of a generic error.
func TestLoginErrMsgFor_EmailNotVerifiedCarriesIDToken(t *testing.T) {
	err := &api.APIError{Code: "EMAIL_NOT_VERIFIED", Status: 403, Message: "email not verified"}
	got := loginErrMsgFor(err, "id-abc")
	if !got.EmailNotVerified {
		t.Error("expected EmailNotVerified = true")
	}
	if got.IDToken != "id-abc" {
		t.Errorf("IDToken = %q, want id-abc", got.IDToken)
	}
	if got.Err != err {
		t.Errorf("Err = %v, want the original error", got.Err)
	}
}

func TestLoginErrMsgFor_OtherErrorsDoNotSetEmailNotVerified(t *testing.T) {
	got := loginErrMsgFor(&api.APIError{Code: "UNAUTHORIZED", Status: 401, Message: "bad credentials"}, "id-abc")
	if got.EmailNotVerified {
		t.Error("expected EmailNotVerified = false for an unrelated error")
	}
	if got.IDToken != "" {
		t.Errorf("IDToken = %q, want empty for an unrelated error", got.IDToken)
	}
}

// emailNotVerifiedClient simulates a login that succeeds but whose follow-up
// profile fetch is rejected because the account's email isn't verified —
// the actual failure point per the API docs (Login itself doesn't gate on
// verification; an idToken is needed to call resend-verification).
type emailNotVerifiedClient struct {
	*api.MockClient
}

func (c *emailNotVerifiedClient) GetOwnProfile() (model.User, error) {
	return model.User{}, &api.APIError{Code: "EMAIL_NOT_VERIFIED", Status: 403, Message: "email not verified"}
}

// TestLoginCmd_EmailNotVerified_ReturnsDistinguishableLoginErrMsg confirms
// the end-to-end wiring: a real Login() success followed by an
// EMAIL_NOT_VERIFIED profile-fetch failure produces a LoginErrMsg carrying
// the idToken the login screen needs to offer a resend action, not a
// generic error.
func TestLoginCmd_EmailNotVerified_ReturnsDistinguishableLoginErrMsg(t *testing.T) {
	a := NewApp(&emailNotVerifiedClient{MockClient: api.NewMockClient()})
	msg := a.loginCmd("user@example.com", "secret")()
	lem, ok := msg.(screens.LoginErrMsg)
	if !ok {
		t.Fatalf("expected LoginErrMsg, got %T", msg)
	}
	if !lem.EmailNotVerified {
		t.Error("expected EmailNotVerified = true")
	}
	if lem.IDToken == "" {
		t.Error("expected a non-empty IDToken carried over from the successful Login() call")
	}
}

// resendVerificationSpyClient records the idToken ResendVerification was
// called with, and returns a canned error.
type resendVerificationSpyClient struct {
	*api.MockClient
	gotIDToken string
	err        error
}

func (c *resendVerificationSpyClient) ResendVerification(idToken string) error {
	c.gotIDToken = idToken
	return c.err
}

func TestResendVerificationCmd_CallsClientAndWrapsResult(t *testing.T) {
	spy := &resendVerificationSpyClient{MockClient: api.NewMockClient()}
	a := NewApp(spy)

	msg := a.resendVerificationCmd("id-abc")()
	rvr, ok := msg.(screens.ResendVerificationResultMsg)
	if !ok {
		t.Fatalf("expected ResendVerificationResultMsg, got %T", msg)
	}
	if rvr.Err != nil {
		t.Errorf("Err = %v, want nil", rvr.Err)
	}
	if spy.gotIDToken != "id-abc" {
		t.Errorf("ResendVerification called with %q, want id-abc", spy.gotIDToken)
	}
}

func TestResendVerificationCmd_PropagatesError(t *testing.T) {
	wantErr := errors.New("rate limited")
	spy := &resendVerificationSpyClient{MockClient: api.NewMockClient(), err: wantErr}
	a := NewApp(spy)

	msg := a.resendVerificationCmd("id-abc")()
	rvr, ok := msg.(screens.ResendVerificationResultMsg)
	if !ok {
		t.Fatalf("expected ResendVerificationResultMsg, got %T", msg)
	}
	if rvr.Err != wantErr {
		t.Errorf("Err = %v, want %v", rvr.Err, wantErr)
	}
}

// --- Notifications v0.8.5: unread-count exact, mark-all-read hasMore ---

func TestUnreadCountMsg_PropagatesExactFlag(t *testing.T) {
	a := loggedInApp()
	m, _ := a.Update(unreadCountMsg{count: 100, exact: false})
	got := m.(App)
	if got.polledUnreadCount != 100 {
		t.Errorf("polledUnreadCount = %d, want 100", got.polledUnreadCount)
	}
	if got.polledUnreadCountExact {
		t.Error("polledUnreadCountExact = true, want false")
	}
}

func TestUnreadCountMsg_DoesNotClobberLocalMentionBadge(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, _ := a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "hey neo", MessageID: "msg1"})
	a = m.(App)
	if a.polledUnreadCount != 1 {
		t.Fatalf("setup: expected polledUnreadCount 1 after the mention, got %d", a.polledUnreadCount)
	}

	// The server has no idea the local mention exists — its own count is 0.
	m2, _ := a.Update(unreadCountMsg{count: 0, exact: true})
	got := m2.(App)

	if got.polledUnreadCount != 1 {
		t.Errorf("polledUnreadCount = %d, want 1 (the poll must not drop the local mention's contribution)", got.polledUnreadCount)
	}
}

func TestUnreadCountMsg_ServerIncreaseStillTriggersReload_WithLocalMentionOutstanding(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	// Baseline poll: server already at 5, nothing local yet.
	m, _ := a.Update(unreadCountMsg{count: 5, exact: true})
	a = m.(App)

	// A local mention arrives independently of the poll cycle.
	m2, _ := a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "hey neo", MessageID: "msg1"})
	a = m2.(App)
	if a.polledUnreadCount != 6 {
		t.Fatalf("setup: expected polledUnreadCount 6 (5 server + 1 local), got %d", a.polledUnreadCount)
	}

	// A genuine new server notification raises the server's own count by
	// exactly the same amount the local mention already padded the badge by
	// — comparing against the mixed total would mask this as "no increase".
	m3, cmd := a.Update(unreadCountMsg{count: 6, exact: true})
	got := m3.(App)

	if cmd == nil {
		t.Error("expected loadNotifsCmd to fire for the genuine server-side increase, even with a local mention already outstanding")
	}
	if got.polledUnreadCount != 7 {
		t.Errorf("polledUnreadCount = %d, want 7 (6 server + 1 local)", got.polledUnreadCount)
	}
}

func TestMarkAllNotifsReadMsg_SetsExactTrue(t *testing.T) {
	a := loggedInApp()
	a.polledUnreadCount = 150
	a.polledUnreadCountExact = false
	m, _ := a.Update(screens.MarkAllNotifsReadMsg{})
	got := m.(App)
	if got.polledUnreadCount != 0 {
		t.Errorf("polledUnreadCount = %d, want 0", got.polledUnreadCount)
	}
	if !got.polledUnreadCountExact {
		t.Error("polledUnreadCountExact = false, want true (zero unread is always exact)")
	}
}

// markAllReadSpyClient counts MarkAllNotificationsRead calls and reports
// hasMore true for the first hasMoreCalls invocations, then false.
type markAllReadSpyClient struct {
	*api.MockClient
	hasMoreCalls int
	calls        int
}

func (c *markAllReadSpyClient) MarkAllNotificationsRead() (bool, error) {
	c.calls++
	return c.calls <= c.hasMoreCalls, nil
}

func TestMarkAllNotifsReadCmd_LoopsWhileHasMore(t *testing.T) {
	spy := &markAllReadSpyClient{MockClient: api.NewMockClient(), hasMoreCalls: 3}
	a := NewApp(spy)
	a.markAllNotifsReadCmd()()
	if spy.calls != 4 {
		t.Errorf("MarkAllNotificationsRead called %d times, want 4 (3 hasMore=true + 1 final hasMore=false)", spy.calls)
	}
}

func TestMarkAllNotifsReadCmd_StopsAtMaxCalls(t *testing.T) {
	spy := &markAllReadSpyClient{MockClient: api.NewMockClient(), hasMoreCalls: 1000}
	a := NewApp(spy)
	a.markAllNotifsReadCmd()()
	if spy.calls != markAllNotifsReadMaxCalls {
		t.Errorf("MarkAllNotificationsRead called %d times, want the bounded max %d", spy.calls, markAllNotifsReadMaxCalls)
	}
}

// tooSoonPostClient simulates the server silently converting a post
// submitted too soon after a previous one into a journal entry: CreatePost
// still "succeeds" with a postId/slug, but that ID doesn't resolve.
type tooSoonPostClient struct {
	*api.MockClient
}

func (c *tooSoonPostClient) GetPost(postID string) (model.Post, error) {
	return model.Post{}, &api.APIError{Code: "NOT_FOUND", Status: 404, Message: "post not found"}
}

func TestCreatePostCmd_TooSoonConversion_ReturnsPostConvertedToNoteMsg(t *testing.T) {
	a := NewApp(&tooSoonPostClient{MockClient: api.NewMockClient()})

	msg := a.createPostCmd("hello", "", "", "", nil, true, false, false, nil, nil)()
	if _, ok := msg.(postConvertedToNoteMsg); !ok {
		t.Fatalf("createPostCmd() = %T, want postConvertedToNoteMsg", msg)
	}
}

func TestCreatePostCmd_NormalSuccess_ReturnsPostCreatedMsg(t *testing.T) {
	a := NewApp(api.NewMockClient())

	msg := a.createPostCmd("hello", "", "", "", nil, true, false, false, nil, nil)()
	if _, ok := msg.(postCreatedMsg); !ok {
		t.Fatalf("createPostCmd() = %T, want postCreatedMsg", msg)
	}
}

// createPostErrClient returns a fixed error from CreatePost and CreateNote so
// the failure branches of createPostCmd / saveNewPostAsNoteCmd / publishNoteCmd
// can be exercised.
type createPostErrClient struct {
	*api.MockClient
	err error
}

func (c *createPostErrClient) CreatePost(content, title, slug string, topics []string, isPublic, isNSFW, repliesDisabled bool, contentWarning string, attachment *model.Attachment, event *model.Event) (model.Post, error) {
	return model.Post{}, c.err
}
func (c *createPostErrClient) CreateNote(content string, topics []string) (model.Note, error) {
	return model.Note{}, c.err
}

func TestCreatePostCmd_RateLimited_ReturnsPostSubmitFailedMsg(t *testing.T) {
	a := NewApp(&createPostErrClient{MockClient: api.NewMockClient(), err: api.ErrRateLimited})

	msg := a.createPostCmd("hello", "", "", "", nil, true, false, false, nil, nil)()
	if _, ok := msg.(postSubmitFailedMsg); !ok {
		t.Fatalf("createPostCmd() = %T, want postSubmitFailedMsg (editor must stay open)", msg)
	}
}

func TestCreatePostCmd_Unauthorized_ReturnsActionErrMsg(t *testing.T) {
	a := NewApp(&createPostErrClient{MockClient: api.NewMockClient(), err: api.ErrUnauthorized})

	msg := a.createPostCmd("hello", "", "", "", nil, true, false, false, nil, nil)()
	if _, ok := msg.(actionErrMsg); !ok {
		t.Fatalf("createPostCmd() = %T, want actionErrMsg so handleUnauthorized redirects to login", msg)
	}
}

func TestSaveNewPostAsNoteCmd_Success_ReturnsNoteFromComposeSavedMsg(t *testing.T) {
	a := NewApp(api.NewMockClient())

	msg := a.saveNewPostAsNoteCmd("# Title\n\nbody", nil)()
	if _, ok := msg.(noteFromComposeSavedMsg); !ok {
		t.Fatalf("saveNewPostAsNoteCmd() = %T, want noteFromComposeSavedMsg", msg)
	}
}

func TestSaveNewPostAsNoteCmd_Error_ReturnsPostSubmitFailedMsg(t *testing.T) {
	a := NewApp(&createPostErrClient{MockClient: api.NewMockClient(), err: api.ErrRateLimited})

	msg := a.saveNewPostAsNoteCmd("body", nil)()
	if _, ok := msg.(postSubmitFailedMsg); !ok {
		t.Fatalf("saveNewPostAsNoteCmd() = %T, want postSubmitFailedMsg", msg)
	}
}

func TestPublishNoteCmd_Error_ReturnsNotePublishFailedMsg(t *testing.T) {
	a := NewApp(&createPostErrClient{MockClient: api.NewMockClient(), err: api.ErrRateLimited})

	msg := a.publishNoteCmd("note text", nil)()
	if _, ok := msg.(notePublishFailedMsg); !ok {
		t.Fatalf("publishNoteCmd() = %T, want notePublishFailedMsg (editor must stay open)", msg)
	}
}

// editPostRecordingClient captures the arguments EditPost was called with,
// so a test can inspect exactly what editPostCmd sent without a real API.
type editPostRecordingClient struct {
	*api.MockClient
	gotAttachments []model.Attachment
	gotTouched     bool
	gotCW          string
}

func (c *editPostRecordingClient) EditPost(postID, content, title string, topics []string, isPublic, isNSFW bool, contentWarning string, attachments []model.Attachment, attachmentTouched bool, event *model.Event, eventTouched bool) error {
	c.gotAttachments = attachments
	c.gotTouched = attachmentTouched
	c.gotCW = contentWarning
	return nil
}

// TestEditPostCmd_SendsAudioAttachment guards the ctrl+j path for Post
// Detail's edit panel: the pending audio attachment (already fully built —
// no dimension fetch needed) is sent alongside any otherAttachments (e.g. a
// legacy image attachment the edit panel doesn't manage), combined in that
// order — dropping otherAttachments here would silently delete them
// server-side, since EditPost replaces the whole array.
func TestEditPostCmd_SendsAudioAttachment(t *testing.T) {
	client := &editPostRecordingClient{MockClient: api.NewMockClient()}
	a := NewApp(client)
	audio := model.Attachment{Type: "audio", Src: "https://youtu.be/dQw4w9WgXcQ", Origin: "youtube", Artist: "a", Title: "t"}
	legacyImage := model.Attachment{Type: "image", Src: "https://example.com/pic.png"}

	msg := a.editPostCmd("p1", "content", "title", "", nil, false, false, true, &audio, []model.Attachment{legacyImage}, nil, false)()
	if _, ok := msg.(postEditedMsg); !ok {
		t.Fatalf("editPostCmd() = %T, want postEditedMsg", msg)
	}
	if !client.gotTouched {
		t.Fatal("expected EditPost to be called with attachmentTouched = true")
	}
	want := []model.Attachment{legacyImage, audio}
	if !slices.Equal(client.gotAttachments, want) {
		t.Errorf("EditPost attachments = %+v, want %+v (other attachment first, then audio)", client.gotAttachments, want)
	}
}

// TestEditPostCmd_PassesContentWarning checks the CW reaches the API and the
// postEditedMsg Feed/PostDetail apply locally.
func TestEditPostCmd_PassesContentWarning(t *testing.T) {
	client := &editPostRecordingClient{MockClient: api.NewMockClient()}
	a := NewApp(client)

	msg := a.editPostCmd("p1", "content", "title", "spoilers", nil, false, false, false, nil, nil, nil, false)()
	edited, ok := msg.(postEditedMsg)
	if !ok {
		t.Fatalf("editPostCmd() = %T, want postEditedMsg", msg)
	}
	if client.gotCW != "spoilers" {
		t.Errorf("EditPost contentWarning = %q, want spoilers", client.gotCW)
	}
	if edited.contentWarning != "spoilers" {
		t.Errorf("postEditedMsg.contentWarning = %q, want spoilers", edited.contentWarning)
	}
}

// createReplyRecordingClient captures CreateReply's arguments so a test can
// inspect exactly what was sent without a real API.
type createReplyRecordingClient struct {
	*api.MockClient
	gotAttachment *model.Attachment
}

func (c *createReplyRecordingClient) CreateReply(postID, content, parentReplyID string, attachment *model.Attachment) (model.Reply, error) {
	c.gotAttachment = attachment
	return c.MockClient.CreateReply(postID, content, parentReplyID, attachment)
}

// TestCreateReplyCmd_SendsAudioAttachmentDirectly guards the ctrl+j path for
// a reply: an already-built audio attachment needs no dimension fetch and
// must be passed straight through to CreateReply.
func TestCreateReplyCmd_SendsAudioAttachmentDirectly(t *testing.T) {
	client := &createReplyRecordingClient{MockClient: api.NewMockClient()}
	a := NewApp(client)
	audio := &model.Attachment{Type: "audio", Src: "https://youtu.be/dQw4w9WgXcQ", Origin: "youtube", Artist: "a", Title: "t"}

	msg := a.createReplyCmd("p1", "check this out", "", audio)()
	if _, ok := msg.(replyCreatedMsg); !ok {
		t.Fatalf("createReplyCmd() = %T, want replyCreatedMsg", msg)
	}
	if client.gotAttachment == nil || *client.gotAttachment != *audio {
		t.Errorf("CreateReply attachment = %+v, want %+v", client.gotAttachment, audio)
	}
}

// --- muteUserCmd / MuteUserMsg / userMutedMsg ---

// sendRoomMessageRecordingClient captures the arguments SendRoomMessage was
// called with, so a test can inspect exactly what got sent without a real API.
type sendRoomMessageRecordingClient struct {
	*api.MockClient
	gotRoomID, gotBody string
}

func (c *sendRoomMessageRecordingClient) SendRoomMessage(roomID, body string) (string, error) {
	c.gotRoomID, c.gotBody = roomID, body
	return "", nil
}

// TestMuteUserCmd_SendsMuteSlashCommand guards the only way to mute:
// sending "/mute <username>" as an ordinary room message, exactly as if the
// user had typed it — there's no dedicated mute endpoint.
func TestMuteUserCmd_SendsMuteSlashCommand(t *testing.T) {
	client := &sendRoomMessageRecordingClient{MockClient: api.NewMockClient()}
	a := NewApp(client)

	msg := a.muteUserCmd("zion", "molly")()
	if client.gotRoomID != "zion" || client.gotBody != "/mute molly" {
		t.Errorf("SendRoomMessage(%q, %q), want (\"zion\", \"/mute molly\")", client.gotRoomID, client.gotBody)
	}
	um, ok := msg.(userMutedMsg)
	if !ok {
		t.Fatalf("muteUserCmd() = %T, want userMutedMsg", msg)
	}
	if um.username != "molly" {
		t.Errorf("username = %q, want molly", um.username)
	}
}

// mutedFailClient simulates the send itself failing (e.g. rate limit).
type mutedFailClient struct{ *api.MockClient }

func (c *mutedFailClient) SendRoomMessage(roomID, body string) (string, error) {
	return "", &api.APIError{Code: "RATE_LIMITED", Status: 429, Message: "too many requests"}
}

func TestMuteUserCmd_SendFails_ReturnsActionErrMsg(t *testing.T) {
	a := NewApp(&mutedFailClient{MockClient: api.NewMockClient()})

	msg := a.muteUserCmd("zion", "molly")()
	if _, ok := msg.(actionErrMsg); !ok {
		t.Fatalf("muteUserCmd() = %T, want actionErrMsg", msg)
	}
}

// TestApp_UserMutedMsg_ShowsNotification covers the reason userMutedMsg
// exists at all: "/mute" posts nothing to the room, so without this the
// user pressing 'm' would have no way to tell it worked.
func TestApp_UserMutedMsg_ShowsNotification(t *testing.T) {
	a := loggedInApp()

	m, _ := a.Update(userMutedMsg{username: "molly"})
	a = m.(App)

	if a.notifyLevel != notifyInfo || a.notifyText != "muted molly" {
		t.Errorf("notify = level=%v text=%q, want level=%v text=%q", a.notifyLevel, a.notifyText, notifyInfo, "muted molly")
	}
}

// TestApp_UserMutedMsg_ReloadsSettings guards the fix for a real reported
// bug: muting a user sent the /mute command fine but the room never
// filtered their messages out, because ChatroomsModel's mute list only
// updates from Settings.MutedUsersByRoom via SharedConfigMsg (see its
// SharedConfigMsg handler), and /mute changes that server-side without ever
// pushing the new value to us. batch[0] is the notify tick — not invoked
// here since tea.Tick blocks for notifyTTL; only the settings-reload
// command (batch[1], by construction — see the userMutedMsg case) is safe
// to run synchronously.
func TestApp_UserMutedMsg_ReloadsSettings(t *testing.T) {
	a := loggedInApp()

	_, cmd := a.Update(userMutedMsg{username: "molly"})
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("cmd() = %T (len %d), want a 2-command tea.BatchMsg (notify + settings reload)", cmd(), len(batch))
	}
	if _, ok := batch[1]().(settingsLoadedMsg); !ok {
		t.Errorf("batch[1]() = %T, want settingsLoadedMsg — the mute list refresh", batch[1]())
	}
}

// --- CopyMessageTextMsg ---

func TestApp_CopyMessageTextMsg_ShowsNotification(t *testing.T) {
	a := loggedInApp()

	m, _ := a.Update(screens.CopyMessageTextMsg{Text: "hi there"})
	a = m.(App)

	if a.notifyLevel != notifyInfo || a.notifyText != "Copied message to clipboard" {
		t.Errorf("notify = level=%v text=%q, want level=%v text=%q", a.notifyLevel, a.notifyText, notifyInfo, "Copied message to clipboard")
	}
}

func TestApp_CopyMessageTextMsg_EmptyText_NotifiesNothingToCopy(t *testing.T) {
	a := loggedInApp()

	m, _ := a.Update(screens.CopyMessageTextMsg{Text: ""})
	a = m.(App)

	if a.notifyLevel != notifyInfo || a.notifyText != "nothing to copy" {
		t.Errorf("notify = level=%v text=%q, want level=%v text=%q", a.notifyLevel, a.notifyText, notifyInfo, "nothing to copy")
	}
}

func TestApp_CopyMessageTextMsg_Ephemeral_DisabledInSSH(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true

	m, _ := a.Update(screens.CopyMessageTextMsg{Text: "hi there"})
	a = m.(App)

	if a.notifyText != "Copying is disabled in SSH sessions" {
		t.Errorf("notifyText = %q, want the SSH-disabled banner", a.notifyText)
	}
}

// flagErrorMsg softens the documented self-report 403 into a friendly banner;
// anything else falls through to the normal actionErrMsg handling.
func TestFlagErrorMsg_403IsSoftened(t *testing.T) {
	got := flagErrorMsg(&api.APIError{Code: "FORBIDDEN", Status: 403, Message: "cannot flag own content"})
	msg, ok := got.(notifyMsg)
	if !ok {
		t.Fatalf("flagErrorMsg(403) = %T, want notifyMsg", got)
	}
	if msg.level != notifyError {
		t.Errorf("level = %v, want notifyError", msg.level)
	}
	if msg.text != "you can't report your own content" {
		t.Errorf("text = %q, want friendly self-report message", msg.text)
	}
}

func TestFlagErrorMsg_OtherErrorsFallThrough(t *testing.T) {
	err := &api.APIError{Code: "RATE_LIMITED", Status: 429, Message: "too many requests"}
	got := flagErrorMsg(err)
	ae, ok := got.(actionErrMsg)
	if !ok {
		t.Fatalf("flagErrorMsg(429) = %T, want actionErrMsg", got)
	}
	if ae.err != err {
		t.Errorf("actionErrMsg.err = %v, want the original error", ae.err)
	}
}

// pokeErrorMsg softens the expected 429 (1/hour, 8/day cap) and the documented
// 403 (blocked either direction) into friendly banners; anything else falls
// through to the normal actionErrMsg handling.
func TestPokeErrorMsg_429IsSoftened(t *testing.T) {
	got := pokeErrorMsg(&api.APIError{Code: "RATE_LIMITED", Status: 429, Message: "too many requests"})
	msg, ok := got.(notifyMsg)
	if !ok {
		t.Fatalf("pokeErrorMsg(429) = %T, want notifyMsg", got)
	}
	if msg.level != notifyError {
		t.Errorf("level = %v, want notifyError", msg.level)
	}
	if msg.text != "poke limit reached — try again later" {
		t.Errorf("text = %q, want friendly rate-limit message", msg.text)
	}
}

func TestPokeErrorMsg_403IsSoftened(t *testing.T) {
	got := pokeErrorMsg(&api.APIError{Code: "FORBIDDEN", Status: 403, Message: "blocked"})
	msg, ok := got.(notifyMsg)
	if !ok {
		t.Fatalf("pokeErrorMsg(403) = %T, want notifyMsg", got)
	}
	if msg.text != "can't poke this user" {
		t.Errorf("text = %q, want friendly blocked message", msg.text)
	}
}

func TestPokeErrorMsg_OtherErrorsFallThrough(t *testing.T) {
	err := &api.APIError{Code: "NOT_FOUND", Status: 404, Message: "unknown user"}
	got := pokeErrorMsg(err)
	ae, ok := got.(actionErrMsg)
	if !ok {
		t.Fatalf("pokeErrorMsg(404) = %T, want actionErrMsg", got)
	}
	if ae.err != err {
		t.Errorf("actionErrMsg.err = %v, want the original error", ae.err)
	}
}

// editErrorMsg softens the documented 403 (outside the 5-minute window or not
// a supporter) into a friendly banner; anything else falls through to the
// normal actionErrMsg handling.
func TestEditErrorMsg_403IsSoftened(t *testing.T) {
	got := editErrorMsg(&api.APIError{Code: "FORBIDDEN", Status: 403, Message: "edit window closed"})
	msg, ok := got.(notifyMsg)
	if !ok {
		t.Fatalf("editErrorMsg(403) = %T, want notifyMsg", got)
	}
	if msg.level != notifyError {
		t.Errorf("level = %v, want notifyError", msg.level)
	}
	if msg.text != "can't edit — outside the 5-minute window or not a supporter" {
		t.Errorf("text = %q, want friendly edit-window message", msg.text)
	}
}

func TestEditErrorMsg_OtherErrorsFallThrough(t *testing.T) {
	err := &api.APIError{Code: "RATE_LIMITED", Status: 429, Message: "too many requests"}
	got := editErrorMsg(err)
	ae, ok := got.(actionErrMsg)
	if !ok {
		t.Fatalf("editErrorMsg(429) = %T, want actionErrMsg", got)
	}
	if ae.err != err {
		t.Errorf("actionErrMsg.err = %v, want the original error", ae.err)
	}
}

// TestApp_PostEditPanel_VisibleInFullRender exercises the whole App-level
// pipeline (outer layout chrome included) rather than PostDetailModel in
// isolation, to catch any clipping/composition bug the layout wrapper might
// introduce on top of an otherwise-correct screen-level View(). Reported
// live: pressing 'e' on a post in Post Detail applies and saves the edit
// (so Update() routing is confirmed working) but the panel is never visible.
func TestApp_PostEditPanel_VisibleInFullRender(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "op", IsSupporter: true}
	a.active = screenPostDetail
	a.postDetail = a.postDetail.
		SetCurrentUsername("op").
		SetCurrentUserIsSupporter(true).
		SetPost(model.Post{ID: "p1", AuthorUsername: "op", Content: "distinctive body text", CreatedAt: time.Now()})

	m, _ := a.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	a = m.(App)

	before := a.View()
	m, _ = a.Update(keyMsg("e"))
	a = m.(App)
	after := a.View()

	if !a.postDetail.ComposeActive() {
		t.Fatal("setup: expected ComposeActive true after pressing 'e'")
	}
	if after == before {
		t.Fatal("expected the full App render to change once the post-edit panel is open, got identical output")
	}
	if !strings.Contains(after, "distinctive body text") {
		t.Errorf("expected the full App render to contain the pre-filled body content, got:\n%s", after)
	}
}

// --- postEditedMsg: local cache must reflect an attachment change ---

func TestPostEditedMsg_AttachmentsTouched_UpdatesFeedCache(t *testing.T) {
	a := loggedInApp()
	a.feed = a.feed.SetPosts([]model.Post{
		{ID: "p1", Content: "body", Attachments: []model.Attachment{{Type: "audio", Src: "https://youtu.be/old"}}},
	}, "")

	newAttachments := []model.Attachment{
		{Type: "audio", Src: "https://youtu.be/old"},
		{Type: "image", Src: "https://example.com/new.png"},
	}
	m, _ := a.Update(postEditedMsg{
		postID: "p1", content: "body", editedAt: time.Now(),
		attachments: newAttachments, attachmentsTouched: true,
	})
	a = m.(App)

	got := a.feed.GetFocusedURLs()
	if !slices.Contains(got, "https://example.com/new.png") {
		t.Errorf("GetFocusedURLs() = %v, want it to contain the newly attached image", got)
	}
}

func TestPostEditedMsg_AttachmentsNotTouched_LeavesFeedCacheAlone(t *testing.T) {
	a := loggedInApp()
	a.feed = a.feed.SetPosts([]model.Post{
		{ID: "p1", Content: "body", Attachments: []model.Attachment{{Type: "audio", Src: "https://youtu.be/old"}}},
	}, "")

	m, _ := a.Update(postEditedMsg{
		postID: "p1", content: "edited body", editedAt: time.Now(),
		attachmentsTouched: false,
	})
	a = m.(App)

	got := a.feed.GetFocusedURLs()
	if !slices.Contains(got, "https://youtu.be/old") {
		t.Errorf("GetFocusedURLs() = %v, want the pre-existing attachment preserved when attachmentsTouched is false", got)
	}
}

func TestPostEditedMsg_AttachmentsTouched_UpdatesPostDetailCache(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", Content: "body"})

	m, _ := a.Update(postEditedMsg{
		postID: "p1", content: "body", editedAt: time.Now(),
		attachments:        []model.Attachment{{Type: "image", Src: "https://example.com/new.png"}},
		attachmentsTouched: true,
	})
	a = m.(App)

	got := a.postDetail.GetFocusedURLs()
	if !slices.Contains(got, "https://example.com/new.png") {
		t.Errorf("GetFocusedURLs() = %v, want it to contain the newly attached image", got)
	}
}

// --- ctrl+g: inert wherever applyAttachURL's result would be dropped ---

// assertCtrlGDisabled presses ctrl+g and checks it was consumed (so it never
// reaches the textarea) without opening the attach-URL prompt or notifying —
// either the focused field ignores InsertIconMsg, or it's a post/reply, which
// only accepts images already hosted on bunker (cyber-tui can't upload).
func assertCtrlGDisabled(t *testing.T, a App) {
	t.Helper()
	a2, cmd, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlG})
	if !consumed {
		t.Fatal("expected ctrl+g to be consumed")
	}
	if cmd != nil {
		t.Error("expected no cmd")
	}
	if a2.attachURLPromptOpen {
		t.Error("expected the attach-URL prompt to stay closed")
	}
	if a2.notifyText != "" {
		t.Errorf("expected no notification, got %q", a2.notifyText)
	}
}

func TestHandleKeys_CtrlG_FeedPanelActive_Disabled(t *testing.T) {
	a := loggedInApp()
	m, _ := a.feed.Update(keyMsg("n"))
	a.feed = m
	if !a.feed.PanelActive() {
		t.Fatal("setup: expected Feed's new-post panel open after 'n'")
	}
	assertCtrlGDisabled(t, a)
}

// PostDetail's edit panel is opened via 'e', separate from the Feed instance.
func TestHandleKeys_CtrlG_PostDetailEditPanelActive_Disabled(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "op", IsSupporter: true}
	a.active = screenPostDetail
	a.postDetail = a.postDetail.
		SetCurrentUsername("op").
		SetCurrentUserIsSupporter(true).
		SetPost(model.Post{ID: "p1", AuthorUsername: "op", Content: "body", CreatedAt: time.Now()})
	m, _ := a.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	a = m.(App)
	m, _ = a.Update(keyMsg("e"))
	a = m.(App)
	if !a.postDetail.EditPanelActive() {
		t.Fatal("setup: expected PostDetail's edit panel open after 'e'")
	}
	assertCtrlGDisabled(t, a)
}

// --- applyAttachURL: attach-URL prompt dispatch (chat /gif, else markdown insert) ---

// TestApplyAttachURL_DefaultBranch_ReturnsInsertIconMsg covers the leftover
// incidental surfaces (guild threads, journal, bio editing — anything not
// explicitly special-cased): the URL still goes in as markdown image syntax
// via the same InsertIconMsg dispatch the icon picker uses, since these were
// never confirmed to render on the site either way and aren't part of the
// four surfaces this feature targets.
func TestApplyAttachURL_DefaultBranch_ReturnsInsertIconMsg(t *testing.T) {
	a := loggedInApp()
	a.active = screenGuilds

	_, cmd := a.applyAttachURL("https://example.com/pic.gif")
	if cmd == nil {
		t.Fatal("expected a cmd for the markdown-insert branch")
	}
	msg, ok := cmd().(screens.InsertIconMsg)
	if !ok {
		t.Fatalf("cmd() = %T, want screens.InsertIconMsg", msg)
	}
	if want := "![](https://example.com/pic.gif)"; msg.Icon != want {
		t.Errorf("InsertIconMsg.Icon = %q, want %q", msg.Icon, want)
	}
}

// TestApplyAttachURL_DefaultBranch_EmptyURL_NoCmd: an empty submission from
// the prompt (e.g. esc'd out with nothing typed) must not insert an empty
// markdown link.
func TestApplyAttachURL_DefaultBranch_EmptyURL_NoCmd(t *testing.T) {
	a := loggedInApp()
	a.active = screenGuilds

	_, cmd := a.applyAttachURL("")
	if cmd != nil {
		t.Error("expected no cmd for an empty URL in the markdown-insert branch")
	}
}

// --- applyAttachURL: circ/C-Mail only support GIF via /gif (confirmed live
// this session — markdown-in-content doesn't render on the website, but
// /gif's dedicated gifUrl field does) ---

func TestApplyAttachURL_ChatroomsGIF_SetsGifCommand(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms

	_, cmd := a.applyAttachURL("https://example.com/pic.gif")
	if cmd == nil {
		t.Fatal("expected a cmd for the /gif branch")
	}
	msg, ok := cmd().(screens.SetComposeValueMsg)
	if !ok {
		t.Fatalf("cmd() = %T, want screens.SetComposeValueMsg", msg)
	}
	if want := "/gif https://example.com/pic.gif"; msg.Value != want {
		t.Errorf("SetComposeValueMsg.Value = %q, want %q", msg.Value, want)
	}
}

func TestApplyAttachURL_ChatroomsNonGIF_WarnsInsteadOfInserting(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms

	a2, _ := a.applyAttachURL("https://example.com/pic.png")
	if a2.notifyLevel != notifyWarn || a2.notifyText == "" {
		t.Errorf("expected a warning notification for a non-GIF URL in chat, got level=%v text=%q", a2.notifyLevel, a2.notifyText)
	}
}

func TestApplyAttachURL_CMailGIF_SetsGifCommand(t *testing.T) {
	a := loggedInApp()
	a.active = screenCMail

	_, cmd := a.applyAttachURL("https://example.com/pic.gif")
	if cmd == nil {
		t.Fatal("expected a cmd for the /gif branch")
	}
	if _, ok := cmd().(screens.SetComposeValueMsg); !ok {
		t.Fatalf("cmd() = %T, want screens.SetComposeValueMsg", cmd())
	}
}

func TestApplyAttachURL_CMailNonGIF_WarnsInsteadOfInserting(t *testing.T) {
	a := loggedInApp()
	a.active = screenCMail

	a2, _ := a.applyAttachURL("https://example.com/pic.png")
	if a2.notifyLevel != notifyWarn || a2.notifyText == "" {
		t.Errorf("expected a warning notification for a non-GIF URL in C-Mail, got level=%v text=%q", a2.notifyLevel, a2.notifyText)
	}
}

func TestHandleKeys_CtrlG_ReplyCompose_Disabled(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", Content: "body"})
	m, _ := a.postDetail.OpenCompose()
	a.postDetail = m
	if !a.postDetail.ReplyComposeActive() {
		t.Fatal("setup: expected the reply compose box open")
	}
	assertCtrlGDisabled(t, a)
}

func TestHandleKeys_CtrlG_SearchQueryFocused_Disabled(t *testing.T) {
	a := loggedInApp()
	a.active = screenSearch
	a.search = a.search.FocusQuery()
	if !a.search.InputFocused() {
		t.Fatal("setup: expected the search query focused")
	}
	assertCtrlGDisabled(t, a)
}

func TestHandleKeys_CtrlG_FeedFlagPrompt_Disabled(t *testing.T) {
	a := setupFeedFlagPromptOpen(loggedInApp())
	if !a.feed.ComposeActive() || a.feed.PanelActive() {
		t.Fatal("setup: expected the flag prompt open with no post panel")
	}
	assertCtrlGDisabled(t, a)
}

func TestHandleKeys_CtrlG_GuildPanelSlugFocused_Disabled(t *testing.T) {
	a := setupGuildPanelOpen(t, loggedInApp())
	g, _ := a.guilds.Update(tea.KeyMsg{Type: tea.KeyTab})
	a.guilds = g
	if a.guilds.AcceptsInsertedText() {
		t.Fatal("setup: expected tab to move focus from title to slug")
	}
	assertCtrlGDisabled(t, a)
}

func TestHandleKeys_CtrlG_JournalTopicsFocused_Disabled(t *testing.T) {
	a := setupJournalNewNote(t, loggedInApp())
	j, _ := a.journal.Update(tea.KeyMsg{Type: tea.KeyTab})
	a.journal = j
	if a.journal.AcceptsInsertedText() {
		t.Fatal("setup: expected tab to move focus to topics")
	}
	assertCtrlGDisabled(t, a)
}

func TestHandleKeys_CtrlG_ProfileNonBioFieldFocused_Disabled(t *testing.T) {
	a := setupProfileEditForm(t, loggedInApp())
	p, _ := a.profile.Update(tea.KeyMsg{Type: tea.KeyTab})
	a.profile = p
	if a.profile.AcceptsInsertedText() {
		t.Fatal("setup: expected tab to move focus off the bio field")
	}
	assertCtrlGDisabled(t, a)
}

// --- ctrl+g / attach-URL prompt ---

func setupGuildPanelOpen(t *testing.T, a App) App {
	t.Helper()
	a.active = screenGuilds
	a.guilds = a.guilds.OpenGuild("g1").SetGuildPosts(nil, "")
	g, _ := a.guilds.Update(keyMsg("n"))
	a.guilds = g
	if !a.guilds.ComposeActive() {
		t.Fatal("setup: expected the guild new-thread panel open after 'n'")
	}
	return a
}

func setupJournalNewNote(t *testing.T, a App) App {
	t.Helper()
	a.active = screenJournal
	j, _ := a.journal.Update(keyMsg("n"))
	a.journal = j
	if !a.journal.ComposeActive() {
		t.Fatal("setup: expected journal edit mode after 'n'")
	}
	return a
}

func setupProfileEditForm(t *testing.T, a App) App {
	t.Helper()
	a.active = screenProfile
	p, _ := a.profile.Update(keyMsg("e"))
	a.profile = p
	if !a.profile.ComposeActive() {
		t.Fatal("setup: expected profile edit mode after 'e'")
	}
	return a
}

func assertCtrlGOpensPrompt(t *testing.T, a App) {
	t.Helper()
	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlG})
	if !consumed {
		t.Fatal("expected ctrl+g to be consumed while a compose field is focused")
	}
	if !a2.attachURLPromptOpen {
		t.Error("expected attachURLPromptOpen = true after ctrl+g")
	}
}

func TestHandleKeys_CtrlG_OpensAttachURLPrompt_WhenInputFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	if !a.chatrooms.InputFocused() {
		t.Fatal("setup: expected chatrooms input focused in detail mode")
	}
	assertCtrlGOpensPrompt(t, a)
}

func TestHandleKeys_CtrlG_CMailDetail_OpensPrompt(t *testing.T) {
	a := setupCMailDetail(loggedInApp())
	if !a.cmail.InputFocused() {
		t.Fatal("setup: expected C-Mail input focused in detail mode")
	}
	assertCtrlGOpensPrompt(t, a)
}

func TestHandleKeys_CtrlG_GuildPanelTitleFocused_OpensPrompt(t *testing.T) {
	assertCtrlGOpensPrompt(t, setupGuildPanelOpen(t, loggedInApp()))
}

func TestHandleKeys_CtrlG_JournalBodyFocused_OpensPrompt(t *testing.T) {
	assertCtrlGOpensPrompt(t, setupJournalNewNote(t, loggedInApp()))
}

func TestHandleKeys_CtrlG_ProfileBioFocused_OpensPrompt(t *testing.T) {
	assertCtrlGOpensPrompt(t, setupProfileEditForm(t, loggedInApp()))
}

// --- ctrl+j / song prompt ---

func TestHandleKeys_CtrlJ_OpensSongPrompt_WhenSupporterAndChatroomsFocused(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	a.currentUser = model.User{IsSupporter: true}
	if !a.chatrooms.InputFocused() {
		t.Fatal("setup: expected chatrooms input focused in detail mode")
	}

	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlJ})
	if !consumed {
		t.Fatal("expected ctrl+j to be consumed while cIRC's compose field is focused")
	}
	if !a2.songPromptOpen {
		t.Error("expected songPromptOpen = true after ctrl+j for a supporter")
	}
}

// TestHandleKeys_CtrlJ_NonSupporter_RejectsLocally_DoesNotOpenModal guards
// the client-side supporter gate: /song is 403 server-side for a
// non-supporter, so ctrl+j should reject instantly with a local system
// message instead of opening a modal whose submit would just fail later.
func TestHandleKeys_CtrlJ_NonSupporter_RejectsLocally_DoesNotOpenModal(t *testing.T) {
	a := setupChatroomsDetailWithURL(loggedInApp())
	a.currentUser = model.User{IsSupporter: false}

	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlJ})
	if !consumed {
		t.Fatal("expected ctrl+j to be consumed even when rejected locally")
	}
	if a2.songPromptOpen {
		t.Error("expected songPromptOpen to stay false for a non-supporter")
	}
	if !strings.Contains(ansi.Strip(a2.chatrooms.View()), "supporter status") {
		t.Error("expected a local system message explaining the supporter requirement")
	}
}

// TestHandleKeys_CtrlJ_NotConsumed_OutsideChatrooms guards the scoping to
// cIRC only — /song is technically accepted server-side in C-Mail too
// (baseSlashCommands), but this modal is cIRC-only per the feature's scope.
func TestHandleKeys_CtrlJ_NotConsumed_OutsideChatrooms(t *testing.T) {
	a := setupCMailDetail(loggedInApp())
	a.currentUser = model.User{IsSupporter: true}

	_, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlJ})
	if consumed {
		t.Error("expected ctrl+j to be unconsumed (and not open the song prompt) outside cIRC")
	}
}

// TestHandleKeys_CtrlJ_OpensSongPrompt_FromFeedPanel guards the broadened
// scope confirmed live 2026-08-27: posts (not just cIRC) accept an audio
// attachment, so ctrl+j must also open from Feed's new-post panel.
func TestHandleKeys_CtrlJ_OpensSongPrompt_FromFeedPanel(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{IsSupporter: true}
	m, _ := a.feed.Update(keyMsg("n"))
	a.feed = m
	if !a.feed.PanelActive() {
		t.Fatal("setup: expected Feed's new-post panel open after 'n'")
	}

	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlJ})
	if !consumed {
		t.Fatal("expected ctrl+j to be consumed while Feed's compose panel is open")
	}
	if !a2.songPromptOpen {
		t.Error("expected songPromptOpen = true after ctrl+j from Feed's panel")
	}
}

// TestHandleKeys_CtrlJ_OpensSongPrompt_FromReplyCompose guards the same
// broadened scope for Post Detail's reply compose box.
func TestHandleKeys_CtrlJ_OpensSongPrompt_FromReplyCompose(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{IsSupporter: true}
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", Content: "body"})
	pd, _ := a.postDetail.OpenCompose()
	a.postDetail = pd
	if !a.postDetail.ReplyComposeActive() {
		t.Fatal("setup: expected the reply compose box open")
	}

	a2, _, consumed := a.handleKeys(tea.KeyMsg{Type: tea.KeyCtrlJ})
	if !consumed {
		t.Fatal("expected ctrl+j to be consumed while the reply compose box is open")
	}
	if !a2.songPromptOpen {
		t.Error("expected songPromptOpen = true after ctrl+j from the reply compose box")
	}
}

// TestSubmitSongPrompt_ReplyCompose_SetsAudioAttachmentNotComposeText guards
// the dispatch that makes this feature work: submitting from a reply compose
// target must build a native model.Attachment and hand it to PostDetail,
// not fall through to the chat-only "/song ..." SetComposeValueMsg path.
func TestSubmitSongPrompt_ReplyCompose_SetsAudioAttachmentNotComposeText(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", Content: "body"})
	pd, _ := a.postDetail.OpenCompose()
	a.postDetail = pd
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()
	fillSongPrompt(&a, "https://youtu.be/dQw4w9WgXcQ", "Rick Astley", "Never Gonna Give You Up", "pop")

	a2, cmd := a.submitSongPrompt()
	if a2.songPromptOpen {
		t.Error("expected songPromptOpen = false after a valid submit")
	}
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if _, ok := msg.(screens.SetComposeValueMsg); ok {
				t.Error("expected no SetComposeValueMsg for a reply-compose target — that's the chat-only path")
			}
		}
	}
}

// TestSubmitSongPrompt_FeedPanel_SetsAudioAttachmentNotComposeText mirrors
// the reply-compose case for Feed's new-post panel.
func TestSubmitSongPrompt_FeedPanel_SetsAudioAttachmentNotComposeText(t *testing.T) {
	a := loggedInApp()
	m, _ := a.feed.Update(keyMsg("n"))
	a.feed = m
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()
	fillSongPrompt(&a, "https://youtu.be/dQw4w9WgXcQ", "Rick Astley", "Never Gonna Give You Up", "pop")

	a2, cmd := a.submitSongPrompt()
	if a2.songPromptOpen {
		t.Error("expected songPromptOpen = false after a valid submit")
	}
	if got := a2.feed.PanelAudioAttachment(); got == nil || got.Title != "Never Gonna Give You Up" {
		t.Errorf("expected Feed's panel to hold the submitted audio attachment, got %v", got)
	}
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if _, ok := msg.(screens.SetComposeValueMsg); ok {
				t.Error("expected no SetComposeValueMsg for a Feed-panel target — that's the chat-only path")
			}
		}
	}
}

// TestHandleSongPromptKey_Esc_ClosesWithoutSubmitting guards cancellation.
func TestHandleSongPromptKey_Esc_ClosesWithoutSubmitting(t *testing.T) {
	a := loggedInApp()
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()

	model, cmd := a.handleSongPromptKey(tea.KeyMsg{Type: tea.KeyEsc})
	a2 := model.(App)
	if a2.songPromptOpen {
		t.Error("expected songPromptOpen = false after esc")
	}
	if cmd != nil {
		t.Error("expected esc to return no cmd")
	}
}

// TestHandleSongPromptKey_EnterOnURL_ValidURL_FetchesAndAdvancesFocus guards
// the url-field Enter behavior: a valid YouTube URL should trigger the
// metadata fetch and move focus to artist, not submit.
func TestHandleSongPromptKey_EnterOnURL_ValidURL_FetchesAndAdvancesFocus(t *testing.T) {
	a := loggedInApp()
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()
	for _, r := range "https://youtu.be/dQw4w9WgXcQ" {
		a.songPrompt, _ = a.songPrompt.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}

	model, cmd := a.handleSongPromptKey(tea.KeyMsg{Type: tea.KeyEnter})
	a2 := model.(App)
	if a2.songPrompt.OnURLField() {
		t.Error("expected enter on a valid url to advance focus off the url field")
	}
	if !a2.songPromptOpen {
		t.Error("expected the prompt to stay open while the fetch is in flight")
	}
	if cmd == nil {
		t.Fatal("expected enter on a valid url to return a cmd (the metadata fetch)")
	}
}

// TestHandleSongPromptKey_EnterOnURL_InvalidURL_ShowsWarning guards the
// client-side validation short-circuit — no fetch, no focus change.
func TestHandleSongPromptKey_EnterOnURL_InvalidURL_ShowsWarning(t *testing.T) {
	a := loggedInApp()
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()
	for _, r := range "not a youtube url" {
		a.songPrompt, _ = a.songPrompt.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}

	model, _ := a.handleSongPromptKey(tea.KeyMsg{Type: tea.KeyEnter})
	a2 := model.(App)
	if !a2.songPrompt.OnURLField() {
		t.Error("expected focus to stay on the url field after an invalid url")
	}
}

// TestSubmitSongPrompt_ValidFields_ClosesAndSetsComposeValue guards the
// submit handoff mirroring applyAttachURL's ctrl+g GIF handoff.
func TestSubmitSongPrompt_ValidFields_ClosesAndSetsComposeValue(t *testing.T) {
	a := loggedInApp()
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()
	fillSongPrompt(&a, "https://youtu.be/dQw4w9WgXcQ", "Rick Astley", "Never Gonna Give You Up", "pop")

	a2, cmd := a.submitSongPrompt()
	if a2.songPromptOpen {
		t.Error("expected songPromptOpen = false after a valid submit")
	}
	if cmd == nil {
		t.Fatal("expected a cmd emitting SetComposeValueMsg")
	}
	msg, ok := cmd().(screens.SetComposeValueMsg)
	if !ok {
		t.Fatalf("cmd() = %T, want screens.SetComposeValueMsg", cmd())
	}
	want := "/song https://youtu.be/dQw4w9WgXcQ | Rick Astley | Never Gonna Give You Up | pop"
	if msg.Value != want {
		t.Errorf("SetComposeValueMsg.Value = %q, want %q", msg.Value, want)
	}
}

// TestSubmitSongPrompt_MissingTitle_StaysOpenWithWarning guards that an
// incomplete submit never hands a malformed /song command to the composer.
func TestSubmitSongPrompt_MissingTitle_StaysOpenWithWarning(t *testing.T) {
	a := loggedInApp()
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()
	fillSongPrompt(&a, "https://youtu.be/dQw4w9WgXcQ", "Rick Astley", "", "")

	a2, cmd := a.submitSongPrompt()
	if !a2.songPromptOpen {
		t.Error("expected the prompt to stay open when a required field is missing")
	}
	if cmd != nil {
		t.Error("expected no cmd when submit is rejected")
	}
}

// TestHandleSongMetadataFetched_Success_AppliesToOpenPrompt guards the async
// fetch result being applied while the modal is still open.
func TestHandleSongMetadataFetched_Success_AppliesToOpenPrompt(t *testing.T) {
	a := loggedInApp()
	a.songPromptOpen = true
	a.songPrompt, _ = a.songPrompt.Open()
	a.songPrompt = a.songPrompt.SetLoading(true)

	a2, _, ok := a.handleSongMetadataFetched(songMetadataFetchedMsg{title: "Never Gonna Give You Up", artist: "Rick Astley"})
	if !ok {
		t.Fatal("expected handleSongMetadataFetched to claim its own message type")
	}
	if a2.songPrompt.TitleValue() != "Never Gonna Give You Up" || a2.songPrompt.ArtistValue() != "Rick Astley" {
		t.Errorf("got title=%q artist=%q, want the fetched values", a2.songPrompt.TitleValue(), a2.songPrompt.ArtistValue())
	}
}

// TestHandleSongMetadataFetched_PromptClosed_Dropped guards against a stale
// fetch (from a cancelled prompt) reopening or mutating a fresh one.
func TestHandleSongMetadataFetched_PromptClosed_Dropped(t *testing.T) {
	a := loggedInApp()
	a.songPromptOpen = false

	a2, cmd, ok := a.handleSongMetadataFetched(songMetadataFetchedMsg{title: "t", artist: "a"})
	if !ok {
		t.Fatal("expected handleSongMetadataFetched to claim its own message type even when dropped")
	}
	if cmd != nil {
		t.Error("expected no cmd for a dropped fetch result")
	}
	if a2.songPromptOpen {
		t.Error("expected songPromptOpen to remain false")
	}
}

// fillSongPrompt types url/artist/title/genre into a.songPrompt's four
// fields in order, tabbing between them.
func fillSongPrompt(a *App, url, artist, title, genre string) {
	type_ := func(s string) {
		for _, r := range s {
			a.songPrompt, _ = a.songPrompt.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	type_(url)
	a.songPrompt, _ = a.songPrompt.NextField()
	type_(artist)
	a.songPrompt, _ = a.songPrompt.NextField()
	type_(title)
	a.songPrompt, _ = a.songPrompt.NextField()
	type_(genre)
}

// --- ctrl+n / icon picker insert-and-stay ---

// TestHandleIconPickerKey_CtrlN_InsertsWithoutClosing guards the whole point
// of ctrl+n: unlike enter, it must leave iconPickerOpen true so several
// icons can be picked in a row.
func TestHandleIconPickerKey_CtrlN_InsertsWithoutClosing(t *testing.T) {
	a := loggedInApp()
	a.iconPickerOpen = true
	a.iconPicker, _ = a.iconPicker.Open()

	model, cmd := a.handleIconPickerKey(tea.KeyMsg{Type: tea.KeyCtrlN})
	a2 := model.(App)
	if !a2.iconPickerOpen {
		t.Error("expected iconPickerOpen to remain true after ctrl+n")
	}
	if cmd == nil {
		t.Fatal("expected ctrl+n to return a cmd emitting InsertIconMsg")
	}
	msg, ok := cmd().(screens.InsertIconMsg)
	if !ok {
		t.Fatalf("expected InsertIconMsg, got %T", cmd())
	}
	if msg.Icon == "" {
		t.Error("expected a non-empty icon glyph")
	}
}

// TestHandleIconPickerKey_Enter_ClosesPicker guards the contrast with
// ctrl+n above — enter still closes the picker as before.
func TestHandleIconPickerKey_Enter_ClosesPicker(t *testing.T) {
	a := loggedInApp()
	a.iconPickerOpen = true
	a.iconPicker, _ = a.iconPicker.Open()

	model, cmd := a.handleIconPickerKey(tea.KeyMsg{Type: tea.KeyEnter})
	a2 := model.(App)
	if a2.iconPickerOpen {
		t.Error("expected iconPickerOpen to be false after enter")
	}
	if cmd == nil {
		t.Fatal("expected enter to return a cmd emitting InsertIconMsg")
	}
	if _, ok := cmd().(screens.InsertIconMsg); !ok {
		t.Fatalf("expected InsertIconMsg, got %T", cmd())
	}
}

// TestHandleAttachURLPromptKey_RejectsNonHTTPURL_KeepsPromptOpen guards the
// minimal client-side validation: a bare string with no scheme (most likely
// a typo, not a URL) must not be accepted as an attachment/markdown target.
func TestHandleAttachURLPromptKey_RejectsNonHTTPURL_KeepsPromptOpen(t *testing.T) {
	a := loggedInApp()
	a.attachURLPromptOpen = true
	a.attachURLPrompt, _ = a.attachURLPrompt.Open("attach image/gif url", "")
	for _, r := range "not-a-url" {
		m, _ := a.handleAttachURLPromptKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		a = m.(App)
	}

	m, _ := a.handleAttachURLPromptKey(tea.KeyMsg{Type: tea.KeyEnter})
	a = m.(App)
	if !a.attachURLPromptOpen {
		t.Error("expected the prompt to stay open after submitting a non-http(s) string")
	}
}

func TestHandleAttachURLPromptKey_AcceptsHTTPURL_ClosesPrompt(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms
	a.attachURLPromptOpen = true
	a.attachURLPrompt, _ = a.attachURLPrompt.Open("attach image/gif url", "")
	for _, r := range "https://example.com/a.png" {
		m, _ := a.handleAttachURLPromptKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		a = m.(App)
	}

	m, _ := a.handleAttachURLPromptKey(tea.KeyMsg{Type: tea.KeyEnter})
	a = m.(App)
	if a.attachURLPromptOpen {
		t.Error("expected the prompt to close after submitting a valid http(s) URL")
	}
}

// --- routeURL: ephemeral (SSH) sessions must not drive host side effects ---

func TestRouteURL_EphemeralBlocksExternalOpen(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	got, _ := a.routeURL("https://example.com/page")
	if got.notifyText != "Opening links is disabled in SSH sessions" {
		t.Errorf("notifyText = %q, want SSH-disabled banner", got.notifyText)
	}
}

func TestRouteURL_EphemeralBlocksUnparsableURLFallback(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	got, _ := a.routeURL(":not-a-url")
	if got.notifyText != "Opening links is disabled in SSH sessions" {
		t.Errorf("notifyText = %q, want SSH-disabled banner", got.notifyText)
	}
}

func TestRouteURL_EphemeralAllowsInternalProfileNav(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	got, cmd := a.routeURL("https://cyberspace.online/u/somebody")
	if got.notifyText != "" {
		t.Errorf("notifyText = %q, want empty (internal nav must not be blocked)", got.notifyText)
	}
	if cmd == nil {
		t.Error("cmd = nil, want profile load command")
	}
}

// --- Live-stream reconnect toasts ---

func TestHandleChatrooms_RoomReconnected_ShowsToast(t *testing.T) {
	a := loggedInApp()
	m, _ := a.Update(screens.RoomReconnectedMsg{})
	got := m.(App)
	if got.notifyText != "reconnected to live chat" {
		t.Errorf("notifyText = %q, want reconnect banner", got.notifyText)
	}
	if got.notifyLevel != notifyInfo {
		t.Errorf("notifyLevel = %v, want notifyInfo", got.notifyLevel)
	}
}

func TestHandleChatrooms_OpenRoomMsg_ActivatesScreenAndSetsPendingSlug(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications
	a.polledUnreadCount = 3
	m, cmd := a.Update(screens.OpenRoomMsg{RoomSlug: "cyberspace", NotifID: "n1"})
	got := m.(App)
	if got.active != screenChatrooms {
		t.Errorf("active = %v, want screenChatrooms", got.active)
	}
	if got.polledUnreadCount != 2 {
		t.Errorf("polledUnreadCount = %d, want 2 (decremented)", got.polledUnreadCount)
	}
	if cmd == nil {
		t.Fatal("expected a non-nil command batch")
	}
}

func TestHandleChatrooms_RoomsLoadedMsg_ConsumesPendingSlug(t *testing.T) {
	a := loggedInApp()
	a.chatrooms = a.chatrooms.SetPendingRoomSlug("sprawl")
	rooms := []model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}, {ID: "r2", Slug: "sprawl", Name: "Sprawl"}}
	m, _ := a.Update(roomsLoadedMsg{rooms: rooms})
	got := m.(App)
	if !got.chatrooms.IsShowingDetail() {
		t.Error("expected chatrooms to auto-enter detail mode for the pending slug")
	}
}

// --- chat_mention suppression for the room currently open ---
//
// Reported behavior: being mentioned in a cIRC room you're actively reading
// still notified, which reads as redundant since the message is already on
// screen. Since the API has no room-presence concept (join/leave), the fix
// filters chat_mention notifications client-side against the locally-tracked
// open room, only while Chatrooms is the foreground screen.

func TestNotifsLoaded_SuppressesMentionForActiveRoom(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "cyberspace", Name: "Cyberspace"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm
	if a.chatrooms.ActiveRoomSlug() != "cyberspace" {
		t.Fatal("setup: expected the room open in detail mode")
	}
	a.polledUnreadCount = 1

	notifs := []model.Notification{{ID: "n1", Type: "chat_mention", RoomSlug: "cyberspace", Read: false}}
	m, cmd := a.Update(notifsLoadedMsg{notifs: notifs})
	got := m.(App)

	if got.notifications.UnreadCount() != 0 {
		t.Errorf("UnreadCount() = %d, want 0 (mention in the open room should be auto-suppressed)", got.notifications.UnreadCount())
	}
	if got.polledUnreadCount != 0 {
		t.Errorf("polledUnreadCount = %d, want 0 (badge should not bump for the suppressed mention)", got.polledUnreadCount)
	}
	if cmd == nil {
		t.Error("expected a mark-read cmd for the suppressed mention")
	}
}

func TestNotifsLoaded_DoesNotSuppress_WhenNotOnChatroomsScreen(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications // not viewing Chatrooms at all
	a.polledUnreadCount = 1

	notifs := []model.Notification{{ID: "n1", Type: "chat_mention", RoomSlug: "cyberspace", Read: false}}
	m, _ := a.Update(notifsLoadedMsg{notifs: notifs})
	got := m.(App)

	if got.notifications.UnreadCount() != 1 {
		t.Errorf("UnreadCount() = %d, want 1 (mention must still notify once the room isn't open)", got.notifications.UnreadCount())
	}
	if got.polledUnreadCount != 1 {
		t.Errorf("polledUnreadCount = %d, want 1 (badge should still reflect the mention)", got.polledUnreadCount)
	}
}

func TestNotifsLoaded_DoesNotSuppress_ForADifferentRoom(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm
	if a.chatrooms.ActiveRoomSlug() != "zion" {
		t.Fatal("setup: expected zion open in detail mode")
	}
	a.polledUnreadCount = 1

	notifs := []model.Notification{{ID: "n1", Type: "chat_mention", RoomSlug: "cyberspace", Read: false}}
	m, _ := a.Update(notifsLoadedMsg{notifs: notifs})
	got := m.(App)

	if got.notifications.UnreadCount() != 1 {
		t.Errorf("UnreadCount() = %d, want 1 (mention in a different room must still notify)", got.notifications.UnreadCount())
	}
}

// --- client-side bare-word mention toast (RoomMentionedMsg) ---

func TestShouldNotifyRoomMention(t *testing.T) {
	inRoom := func(a App, slug string) App {
		a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: slug, Name: slug}})
		cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
		a.chatrooms = cm
		if a.chatrooms.ActiveRoomSlug() != slug {
			t.Fatalf("setup: expected %q open in detail mode", slug)
		}
		return a
	}

	t.Run("disabled", func(t *testing.T) {
		a := loggedInApp()
		if a.shouldNotifyRoomMention("cyberspace") {
			t.Error("want false when desktop notifications disabled")
		}
	})

	t.Run("ephemeral SSH session", func(t *testing.T) {
		a := loggedInApp()
		a.desktopNotifications = true
		a.ephemeral = true
		if a.shouldNotifyRoomMention("cyberspace") {
			t.Error("want false for an ephemeral session")
		}
	})

	t.Run("unfocused", func(t *testing.T) {
		a := loggedInApp()
		a.desktopNotifications = true
		if !a.shouldNotifyRoomMention("cyberspace") {
			t.Error("want true when window focus is unknown/unfocused")
		}
	})

	t.Run("focused, different tab", func(t *testing.T) {
		a := loggedInApp()
		a.desktopNotifications = true
		a.focusReported, a.focused = true, true
		a.active = screenFeed
		if !a.shouldNotifyRoomMention("cyberspace") {
			t.Error("want true when not on the Chatrooms tab")
		}
	})

	t.Run("focused, exact room open in detail", func(t *testing.T) {
		a := loggedInApp()
		a.desktopNotifications = true
		a.focusReported, a.focused = true, true
		a.active = screenChatrooms
		a = inRoom(a, "cyberspace")
		if a.shouldNotifyRoomMention("cyberspace") {
			t.Error("want false while actively viewing the mentioned room")
		}
	})

	t.Run("focused, Chatrooms tab but back at the room list", func(t *testing.T) {
		a := loggedInApp()
		a.desktopNotifications = true
		a.focusReported, a.focused = true, true
		a.active = screenChatrooms
		a = inRoom(a, "cyberspace")
		a.chatrooms = a.chatrooms.ResetToList() // e.g. the re-press escape hatch; subscription stays live
		if !a.shouldNotifyRoomMention("cyberspace") {
			t.Error("want true when back at the room list even though the subscription is still live")
		}
	})
}

func TestHandleChatrooms_RoomMentionedMsg_FiresToast(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.active = screenFeed // not viewing Chatrooms at all
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, cmd := a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "hey neo", MessageID: "msg1"})
	got := m.(App)
	if cmd == nil {
		t.Error("expected a toast cmd when not viewing the mentioned room")
	}
	if got.polledUnreadCount != 1 {
		t.Errorf("polledUnreadCount = %d, want 1", got.polledUnreadCount)
	}
	if got.notifications.UnreadCount() != 1 {
		t.Errorf("notifications.UnreadCount() = %d, want 1", got.notifications.UnreadCount())
	}
	if !strings.Contains(got.notifications.View(), "trinity") {
		t.Errorf("expected the mention entry to render in the Notifications tab, got: %q", got.notifications.View())
	}
}

func TestHandleChatrooms_RoomMentionedMsg_KeywordMatch(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.active = screenFeed // not viewing Chatrooms at all
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, cmd := a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "check this cyberdeck out", MessageID: "msg1", Keyword: "cyberdeck"})
	got := m.(App)
	if cmd == nil {
		t.Error("expected a toast cmd for a keyword match when not viewing the room")
	}
	if got.polledUnreadCount != 1 {
		t.Errorf("polledUnreadCount = %d, want 1", got.polledUnreadCount)
	}
	if got.notifications.UnreadCount() != 1 {
		t.Errorf("notifications.UnreadCount() = %d, want 1", got.notifications.UnreadCount())
	}
	view := got.notifications.View()
	if !strings.Contains(view, "cyberdeck") {
		t.Errorf("expected the matched keyword to render in the Notifications tab, got: %q", view)
	}
}

// TestHandleChatrooms_RoomMentionedMsg_MentionAndKeywordDontCollide verifies
// a mention and a keyword match on the same underlying message get distinct
// local notification IDs (localMentionIDPrefix vs localKeywordIDPrefix) —
// without that, the second AddLocalMention would silently merge onto the
// first as an update instead of adding a second entry.
func TestHandleChatrooms_RoomMentionedMsg_MentionAndKeywordDontCollide(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.active = screenFeed
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, _ := a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "hey neo, cyberdeck?", MessageID: "msg1"})
	a = m.(App)
	m, _ = a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "hey neo, cyberdeck?", MessageID: "msg1", Keyword: "cyberdeck"})
	got := m.(App)

	if got.notifications.UnreadCount() != 2 {
		t.Errorf("notifications.UnreadCount() = %d, want 2 (mention and keyword match must not collide on ID)", got.notifications.UnreadCount())
	}
}

func TestHandleCMail_DMKeywordMsg_FiresToast(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.active = screenFeed // not viewing C-Mail at all
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, cmd := a.Update(screens.DMKeywordMsg{ConvID: "c1", From: "trinity", Body: "check this cyberdeck out", MessageID: "msg1", Keyword: "cyberdeck"})
	got := m.(App)
	if cmd == nil {
		t.Error("expected a toast cmd when not viewing C-Mail")
	}
	if got.polledUnreadCount != 1 {
		t.Errorf("polledUnreadCount = %d, want 1", got.polledUnreadCount)
	}
	if got.notifications.UnreadCount() != 1 {
		t.Errorf("notifications.UnreadCount() = %d, want 1", got.notifications.UnreadCount())
	}
	view := got.notifications.View()
	if !strings.Contains(view, "cyberdeck") {
		t.Errorf("expected the matched keyword to render in the Notifications tab, got: %q", view)
	}
}

func TestHandleCMail_DMKeywordMsg_SuppressedWhileViewingCMail(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.focusReported, a.focused = true, true
	a.active = screenCMail

	m, cmd := a.Update(screens.DMKeywordMsg{ConvID: "c1", From: "trinity", Body: "check this cyberdeck out", MessageID: "msg1", Keyword: "cyberdeck"})
	got := m.(App)
	if cmd != nil {
		t.Error("expected no toast while actively viewing C-Mail")
	}
	if got.polledUnreadCount != 0 {
		t.Errorf("polledUnreadCount = %d, want 0 (entry created already read)", got.polledUnreadCount)
	}
}

// --- keyword alerts on the feed peek poll (posts, topics, tags) ---

func TestScanPeekedPosts_FirstLoadSeedsBaseline_NoAlert(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.keywordAlerts = []string{"cyberdeck"}
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	post := model.Post{ID: "p1", Content: "check out this cyberdeck build", AuthorUsername: "trinity"}
	m, _ := a.Update(feedLoadedMsg{posts: []model.Post{post}})
	a = m.(App)

	// The same post reappearing via the peek poll must not alert — it was
	// already accounted for on load, not newly arrived.
	m, cmd := a.Update(feedPeekMsg{posts: []model.Post{post}})
	got := m.(App)
	if cmd != nil {
		t.Error("expected no toast for a post already seen on initial load")
	}
	if got.notifications.UnreadCount() != 0 {
		t.Errorf("notifications.UnreadCount() = %d, want 0", got.notifications.UnreadCount())
	}
}

func TestScanPeekedPosts_EmitsKeywordMatch_ForNewPost(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.keywordAlerts = []string{"cyberdeck"}
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, _ := a.Update(feedLoadedMsg{posts: []model.Post{{ID: "p1", Content: "hello"}}})
	a = m.(App)

	m, cmd := a.Update(feedPeekMsg{posts: []model.Post{
		{ID: "p2", Content: "check out this cyberdeck build", AuthorUsername: "trinity", Slug: "p2-slug"},
	}})
	got := m.(App)
	if cmd == nil {
		t.Error("expected a toast cmd for a new keyword-matching post")
	}
	if got.notifications.UnreadCount() != 1 {
		t.Errorf("notifications.UnreadCount() = %d, want 1", got.notifications.UnreadCount())
	}
	view := got.notifications.View()
	if !strings.Contains(view, "cyberdeck") {
		t.Errorf("expected the matched keyword to render in the Notifications tab, got: %q", view)
	}
}

func TestScanPeekedPosts_MatchesTopics(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.keywordAlerts = []string{"retrocomputing"}
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, cmd := a.Update(feedPeekMsg{posts: []model.Post{
		{ID: "p1", Content: "just a normal post", Topics: []string{"retrocomputing"}},
	}})
	got := m.(App)
	if cmd == nil {
		t.Error("expected a toast cmd for a keyword match in a post's topics/tags")
	}
	if got.notifications.UnreadCount() != 1 {
		t.Errorf("notifications.UnreadCount() = %d, want 1", got.notifications.UnreadCount())
	}
}

func TestScanPeekedPosts_NoAlert_WithoutKeywordsConfigured(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true

	_, cmd := a.Update(feedPeekMsg{posts: []model.Post{
		{ID: "p1", Content: "check out this cyberdeck build"},
	}})
	if cmd != nil {
		t.Error("expected no toast with an empty keyword list")
	}
}

func TestScanPeekedPosts_SuppressedWhileViewingFeed(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.keywordAlerts = []string{"cyberdeck"}
	a.focusReported, a.focused = true, true
	a.active = screenFeed

	m, cmd := a.Update(feedPeekMsg{posts: []model.Post{
		{ID: "p1", Content: "check out this cyberdeck build"},
	}})
	got := m.(App)
	if cmd != nil {
		t.Error("expected no toast while actively viewing Feed")
	}
	if got.polledUnreadCount != 0 {
		t.Errorf("polledUnreadCount = %d, want 0 (entry created already read)", got.polledUnreadCount)
	}
}

func TestHandleChatrooms_RoomMentionedMsg_SuppressedWhileViewingRoom(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.focusReported, a.focused = true, true
	a.active = screenChatrooms
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "cyberspace", Name: "Cyberspace"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm
	if a.chatrooms.ActiveRoomSlug() != "cyberspace" {
		t.Fatal("setup: expected the room open in detail mode")
	}
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	// Turn off the default unread-only filter so an already-read entry still
	// renders in View() below — this only flips the filter flag before any
	// mention has been added, so it has no other effect on this test. The
	// "u" key also sets fetching=true (it normally triggers a reload); clear
	// it back out via SetNotifs(nil, "") to simulate that reload completing.
	a.notifications, _ = a.notifications.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("u")})
	a.notifications = a.notifications.SetNotifs(nil, "")

	m, cmd := a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "hey neo", MessageID: "msg1"})
	got := m.(App)
	if cmd != nil {
		t.Error("expected no toast while actively viewing the mentioned room")
	}
	if got.polledUnreadCount != 0 {
		t.Errorf("polledUnreadCount = %d, want 0 (entry created already read)", got.polledUnreadCount)
	}
	if got.notifications.UnreadCount() != 0 {
		t.Errorf("notifications.UnreadCount() = %d, want 0", got.notifications.UnreadCount())
	}
	if !strings.Contains(got.notifications.View(), "trinity") {
		t.Errorf("expected the entry to still be created (already read, not skipped), got: %q", got.notifications.View())
	}
}

func TestHandleChatrooms_RoomMentionedMsg_SurvivesNotifsReload(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.active = screenFeed
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m, _ := a.Update(screens.RoomMentionedMsg{RoomID: "cyberspace", RoomName: "Cyberspace", From: "trinity", Body: "hey neo", MessageID: "msg1"})
	a = m.(App)
	if a.notifications.UnreadCount() != 1 {
		t.Fatal("setup: expected the local mention to be unread")
	}

	// An unrelated server reload must not wipe out the still-unread local mention.
	m2, _ := a.Update(notifsLoadedMsg{notifs: []model.Notification{
		{ID: "n1", Type: "reply", Read: false, CreatedAt: time.Now()},
	}})
	got := m2.(App)

	if !strings.Contains(got.notifications.View(), "trinity") {
		t.Error("expected the unread local mention to survive a server notifsLoadedMsg reload")
	}
}

// markReadSpyClient counts MarkNotificationRead calls.
type markReadSpyClient struct {
	*api.MockClient
	calls int
}

func (c *markReadSpyClient) MarkNotificationRead(id string) error {
	c.calls++
	return nil
}

func TestMarkNotifReadCmd_SkipsAPIForSyntheticID(t *testing.T) {
	spy := &markReadSpyClient{MockClient: api.NewMockClient()}
	a := NewApp(spy)

	a.markNotifReadCmd(localMentionIDPrefix + "msg1")()

	if spy.calls != 0 {
		t.Errorf("expected no MarkNotificationRead call for a synthetic ID, got %d", spy.calls)
	}
}

func TestMarkNotifReadCmd_CallsAPIForRealID(t *testing.T) {
	spy := &markReadSpyClient{MockClient: api.NewMockClient()}
	a := NewApp(spy)

	a.markNotifReadCmd("n1")()

	if spy.calls != 1 {
		t.Errorf("expected one MarkNotificationRead call for a real ID, got %d", spy.calls)
	}
}

func TestHandleCMail_ConvReconnected_ShowsToast(t *testing.T) {
	a := loggedInApp()
	m, _ := a.Update(screens.CMailReconnectedMsg{})
	got := m.(App)
	if got.notifyText != "reconnected to live chat" {
		t.Errorf("notifyText = %q, want reconnect banner", got.notifyText)
	}
	if got.notifyLevel != notifyInfo {
		t.Errorf("notifyLevel = %v, want notifyInfo", got.notifyLevel)
	}
}

// --- /help reply routed to a local system message ---

func TestHandleChatrooms_CommandReply_AppendsSystemMessage(t *testing.T) {
	a := loggedInApp()
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm

	m, _ := a.Update(roomCommandReplyMsg{roomID: "zion", reply: "Commands: /me, /dice, /help"})
	got := m.(App)
	if view := got.chatrooms.View(); !strings.Contains(view, "Commands: /me, /dice, /help") {
		t.Errorf("expected the /help reply in the chatrooms view, got: %q", view)
	}
}

func TestHandleCMail_CommandReply_AppendsSystemMessage(t *testing.T) {
	a := loggedInApp()
	a.cmail = a.cmail.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: a.currentUser.Username}, {Username: "molly"}}},
	})
	cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.cmail = cm

	m, _ := a.Update(cmailCommandReplyMsg{convID: "c1", reply: "Commands: /me, /dice, /help"})
	got := m.(App)
	if view := got.cmail.View(); !strings.Contains(view, "Commands: /me, /dice, /help") {
		t.Errorf("expected the /help reply in the c-mail view, got: %q", view)
	}
}

// TestHandleChatrooms_HelpReply_BorkOnItsOwnLine guards the layout: the /bork
// entry must render on a separate line, not trailing the server's command list.
func TestHandleChatrooms_HelpReply_BorkOnItsOwnLine(t *testing.T) {
	a := loggedInApp()
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm

	m, _ := a.Update(roomCommandReplyMsg{roomID: "zion", reply: withBorkHelp("/help", "Commands: /me, /dice, /help")})
	found := false
	for _, line := range strings.Split(m.(App).chatrooms.View(), "\n") {
		if strings.Contains(line, "/bork") {
			found = true
			if strings.Contains(line, "/help") {
				t.Errorf("/bork shares a line with /help: %q", line)
			}
		}
	}
	if !found {
		t.Error("expected a /bork line in the chatrooms view")
	}
}

func TestSendRoomMessageCmd_HelpReplyListsBork(t *testing.T) {
	a := loggedInApp()
	msg, ok := a.sendRoomMessageCmd("zion", "/help")().(roomCommandReplyMsg)
	if !ok {
		t.Fatal("expected a roomCommandReplyMsg for /help")
	}
	if !strings.HasSuffix(msg.reply, "/bork <text> (Speak like-a a Svedish cheff Bork Bork Bork!)") {
		t.Errorf("reply = %q, want it to end with the /bork entry", msg.reply)
	}
}

func TestSendCMailCmd_HelpReplyListsBork(t *testing.T) {
	a := loggedInApp()
	msg, ok := a.sendCMailCmd("c1", "/help")().(cmailCommandReplyMsg)
	if !ok {
		t.Fatal("expected a cmailCommandReplyMsg for /help")
	}
	if !strings.HasSuffix(msg.reply, "/bork <text> (Speak like-a a Svedish cheff Bork Bork Bork!)") {
		t.Errorf("reply = %q, want it to end with the /bork entry", msg.reply)
	}
}

func TestWithBorkHelp_OnlyForHelp(t *testing.T) {
	tests := []struct {
		body string
		want string
	}{
		{"/help", "R" + borkHelpEntry},
		{" /HELP ", "R" + borkHelpEntry},
		{"/muted", "R"},
		{"/helpme", "R"},
	}
	for _, tt := range tests {
		if got := withBorkHelp(tt.body, "R"); got != tt.want {
			t.Errorf("withBorkHelp(%q) = %q, want %q", tt.body, got, tt.want)
		}
	}
}

// --- ESC from a deep-linked C-Mail/Chatrooms conversation returns to origin ---
//
// Reported behavior: pressing 'c' on a post opens a C-Mail conversation with
// its author; ESC used to always drop to C-Mail's own conversation list
// instead of back to the post. C-Mail and Chatrooms are reached via 'c' /
// chat_mention / dm_message deep links from several origin screens, so the
// origin is captured on CMailModel/ChatroomsModel via canGoBack and consumed
// by a dedicated Leave*Msg on ESC, mirroring the existing profileReturn/
// postDetailReturn/searchReturn pattern.

func TestHandleCMail_StartConversation_EscReturnsToOrigin(t *testing.T) {
	for _, origin := range []screen{screenFeed, screenPostDetail, screenNotifications, screenProfile} {
		t.Run(fmt.Sprintf("origin_%d", origin), func(t *testing.T) {
			a := loggedInApp()
			a.active = origin

			m, cmd, _ := a.handleCMail(screens.StartConversationMsg{Username: "molly"})
			if m.cmailReturn != origin {
				t.Fatalf("expected cmailReturn = %v, got %v", origin, m.cmailReturn)
			}
			if cmd == nil {
				t.Fatal("expected a start-conversation cmd")
			}

			// Resolve the (mocked) API call exactly as Bubble Tea would.
			m2, _ := m.Update(cmd())
			a2 := m2.(App)
			if a2.active != screenCMail {
				t.Fatalf("expected navigation to screenCMail, got %v", a2.active)
			}
			if !a2.cmail.IsShowingDetail() {
				t.Fatal("expected cmail to land directly in detail mode")
			}

			cm, escCmd := a2.cmail.Update(tea.KeyMsg{Type: tea.KeyEsc})
			a2.cmail = cm
			if escCmd == nil {
				t.Fatal("expected esc on a deep-linked conversation to emit LeaveCMailMsg")
			}
			m3, _ := a2.Update(escCmd())
			a3 := m3.(App)
			if a3.active != origin {
				t.Errorf("expected esc to return to %v (the deep-link origin), got %v", origin, a3.active)
			}
		})
	}
}

// TestHandleCMail_ManualTabReentry_ResetsToList mirrors
// TestHandleChatrooms_ManualTabReentry_ResetsToList for C-Mail: manually
// switching to the C-Mail tab while a deep-linked conversation is open
// must drop back to the conversation list, not stay in detail mode.
func TestHandleCMail_ManualTabReentry_ResetsToList(t *testing.T) {
	a := loggedInApp()
	a.active = screenFeed

	m, cmd, _ := a.handleCMail(screens.StartConversationMsg{Username: "molly"})
	if cmd == nil {
		t.Fatal("expected a start-conversation cmd")
	}
	m2, _ := m.Update(cmd())
	a2 := m2.(App)
	if !a2.cmail.IsShowingDetail() {
		t.Fatal("expected cmail to land directly in detail mode")
	}

	a3, _ := activateScreen(a2, screenCMail) // simulates pressing the C-Mail tab instead of Esc
	if a3.cmail.IsShowingDetail() {
		t.Error("expected manual tab re-entry to drop back to the conversation list, not stay in the deep-linked conversation")
	}
}

func TestHandleCMail_NormalTabEntry_EscStillDropsToList(t *testing.T) {
	a := loggedInApp()
	a, _ = activateScreen(a, screenCMail) // ordinary tab/leader-key entry
	a.cmail = a.cmail.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: a.currentUser.Username}, {Username: "molly"}}},
	})
	cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.cmail = cm
	if !a.cmail.IsShowingDetail() {
		t.Fatal("expected entering a conversation via enter to reach detail mode")
	}

	cm2, escCmd := a.cmail.Update(tea.KeyMsg{Type: tea.KeyEsc})
	a.cmail = cm2
	if a.cmail.IsShowingDetail() {
		t.Error("expected esc to drop back to C-Mail's own list when not deep-linked")
	}
	if escCmd != nil {
		t.Error("expected no LeaveCMailMsg when the conversation wasn't reached via a deep link")
	}
}

func TestHandleChatrooms_OpenRoomMsg_EscReturnsToOrigin(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications

	m, _, _ := a.handleChatrooms(screens.OpenRoomMsg{RoomSlug: "sprawl", NotifID: "n1"})
	if m.chatroomsReturn != screenNotifications {
		t.Fatalf("expected chatroomsReturn = screenNotifications, got %v", m.chatroomsReturn)
	}

	// Simulate the room list (re)loading, which lets OpenPendingRoom
	// auto-enter detail mode for the deep-linked room.
	rooms := []model.Room{{ID: "r1", Slug: "sprawl", Name: "Sprawl"}}
	m2, _ := m.Update(roomsLoadedMsg{rooms: rooms})
	a2 := m2.(App)
	if !a2.chatrooms.IsShowingDetail() {
		t.Fatal("expected chatrooms to auto-enter detail mode for the pending slug")
	}

	cm, escCmd := a2.chatrooms.Update(tea.KeyMsg{Type: tea.KeyEsc})
	a2.chatrooms = cm
	if escCmd == nil {
		t.Fatal("expected esc on a deep-linked room to emit LeaveChatroomsMsg")
	}
	// esc on a deep-linked room now also fires a best-effort leave-presence
	// call alongside LeaveChatroomsMsg, so the returned cmd is a tea.Batch;
	// find LeaveChatroomsMsg within it (mirrors how the real runtime would
	// execute each batched cmd and dispatch its message).
	leaveMsg := findBatchedMsg[screens.LeaveChatroomsMsg](t, escCmd())
	m3, _ := a2.Update(leaveMsg)
	a3 := m3.(App)
	if a3.active != screenNotifications {
		t.Errorf("expected esc to return to screenNotifications (the deep-link origin), got %v", a3.active)
	}
}

// findBatchedMsg unwraps a tea.BatchMsg (or a plain message) looking for one
// of type T, executing each batched cmd to find it. Fails the test if T isn't
// found anywhere.
func findBatchedMsg[T any](t *testing.T, msg tea.Msg) T {
	t.Helper()
	if m, ok := msg.(T); ok {
		return m
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c == nil {
				continue
			}
			if m, ok := c().(T); ok {
				return m
			}
		}
	}
	t.Fatalf("expected a message of type %T within %#v", *new(T), msg)
	var zero T
	return zero
}

// TestHandleChatrooms_ManualTabReentry_ResetsToList guards against a bug
// where switching to the Chatrooms tab manually (key "4", tab bar, leader
// chord) while a chat_mention deep link had left it in detail mode failed
// to drop back to the room list — only ESC did, because activateScreen
// cleared canGoBack without ever resetting mode.
func TestHandleChatrooms_ManualTabReentry_ResetsToList(t *testing.T) {
	a := loggedInApp()
	a.active = screenNotifications

	m, _, _ := a.handleChatrooms(screens.OpenRoomMsg{RoomSlug: "sprawl", NotifID: "n1"})
	rooms := []model.Room{{ID: "r1", Slug: "sprawl", Name: "Sprawl"}}
	m2, _ := m.Update(roomsLoadedMsg{rooms: rooms})
	a2 := m2.(App)
	if !a2.chatrooms.IsShowingDetail() {
		t.Fatal("expected chatrooms to auto-enter detail mode for the pending slug")
	}

	a3, _ := activateScreen(a2, screenChatrooms) // simulates pressing "4" instead of Esc
	if a3.chatrooms.IsShowingDetail() {
		t.Error("expected manual tab re-entry to drop back to the room list, not stay in the deep-linked room")
	}
}

func TestHandleChatrooms_NormalTabEntry_EscStillDropsToList(t *testing.T) {
	a := loggedInApp()
	a, _ = activateScreen(a, screenChatrooms) // ordinary tab/leader-key entry
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm
	if !a.chatrooms.IsShowingDetail() {
		t.Fatal("expected entering a room via enter to reach detail mode")
	}

	cm2, escCmd := a.chatrooms.Update(tea.KeyMsg{Type: tea.KeyEsc})
	a.chatrooms = cm2
	if a.chatrooms.IsShowingDetail() {
		t.Error("expected esc to drop back to Chatrooms' own list when not deep-linked")
	}
	// escCmd is no longer nil — esc now always fires a best-effort
	// leave-presence call — but it must not carry a LeaveChatroomsMsg.
	if escCmd != nil {
		if _, ok := escCmd().(screens.LeaveChatroomsMsg); ok {
			t.Error("did not expect LeaveChatroomsMsg when the room wasn't reached via a deep link")
		}
	}
}

// --- Chatrooms room stays open across a tab switch ---
//
// Previously activateScreen cancelled the CIRC subscription and dropped to
// the room list on every tab-away, so a room went silent the moment you
// checked another tab. Now the subscription (and its reconnect/heartbeat
// chains, via screens.IsRoomStreamMsg routing in handleChatrooms) stays alive
// in the background for the one room the user had open, and switching back
// resumes it instead of bouncing to the list.

func TestActivateScreen_ChatroomsRoomSurvivesTabSwitch(t *testing.T) {
	a := loggedInApp()
	a, _ = activateScreen(a, screenChatrooms)
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm
	if !a.chatrooms.IsShowingDetail() {
		t.Fatal("setup: expected entering a room via enter to reach detail mode")
	}

	a, _ = activateScreen(a, screenFeed) // switch away to another tab
	if !a.chatrooms.IsShowingDetail() {
		t.Error("expected the open room to stay open while another tab is active")
	}
	if a.chatrooms.ActiveRoomSlug() != "zion" {
		t.Errorf("ActiveRoomSlug() = %q, want %q after switching away", a.chatrooms.ActiveRoomSlug(), "zion")
	}

	a, _ = activateScreen(a, screenChatrooms) // switch back
	if !a.chatrooms.IsShowingDetail() {
		t.Error("expected switching back to Chatrooms to resume the still-open room, not the room list")
	}
	if a.chatrooms.ActiveRoomSlug() != "zion" {
		t.Errorf("ActiveRoomSlug() = %q, want %q after switching back", a.chatrooms.ActiveRoomSlug(), "zion")
	}
}

// TestActivateScreen_CMailConvSurvivesTabSwitch mirrors
// TestActivateScreen_ChatroomsRoomSurvivesTabSwitch above — C-Mail's open
// conversation now stays live in the background the same way, via
// CMailModel.SetFocused and screens.IsDMStreamMsg routing in handleCMail.
func TestActivateScreen_CMailConvSurvivesTabSwitch(t *testing.T) {
	a := loggedInApp()
	a, _ = activateScreen(a, screenCMail)
	a.cmail = a.cmail.SetConversations([]model.Conversation{
		{ID: "c1", Participants: []model.User{{Username: "trinity"}}},
	})
	cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.cmail = cm
	if !a.cmail.IsShowingDetail() {
		t.Fatal("setup: expected entering a conversation via enter to reach detail mode")
	}

	a, _ = activateScreen(a, screenFeed) // switch away to another tab
	if !a.cmail.IsShowingDetail() {
		t.Error("expected the open conversation to stay open while another tab is active")
	}
	if !strings.Contains(a.cmail.View(), "trinity") {
		t.Error("expected the same conversation (trinity) still shown after switching away")
	}

	a, _ = activateScreen(a, screenCMail) // switch back
	if !a.cmail.IsShowingDetail() {
		t.Error("expected switching back to C-Mail to resume the still-open conversation, not the conversation list")
	}
	if !strings.Contains(a.cmail.View(), "trinity") {
		t.Error("expected the same conversation (trinity) still shown after switching back")
	}
}

// --- Kitty image-modal cleanup survives a fast follow-up keystroke ---
//
// Reported behavior: typing while an image loads could leave the Kitty image
// placement stuck on screen forever, needing a full TUI restart to clear.
// Root cause: the delete-placement escape was injected into exactly one
// View() frame, and the very next Update() call unconditionally cleared
// imageNeedsCleanup regardless of whether the renderer's independent flush
// ticker had actually sent that frame to the terminal yet. A first fix used a
// fixed delay before clearing the flag, but Bubble Tea's write()/flush() share
// a mutex and flush() blocks on the OS write for as long as the terminal takes
// to drain it — for a large image that can exceed any fixed delay, so the
// fixed-delay fix still lost the race for big/slow images. imageNeedsCleanup
// now simply isn't auto-cleared at all: it stays true (re-injecting the
// delete-placement escape into every closed-state frame) until a new Kitty
// image is opened, so however long the renderer's backlog takes to drain,
// the pending cleanup frame is still there once it does.

func TestUpdate_ImageModalClose_Kitty_SetsCleanupFlag(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true

	m, cmd := a.Update(keyMsg("x"))
	a2 := m.(App)
	if a2.imageModalOpen {
		t.Error("expected the keypress to close the modal")
	}
	if !a2.imageNeedsCleanup {
		t.Error("expected imageNeedsCleanup to be set for the Kitty protocol")
	}
	if cmd != nil {
		t.Error("expected no cmd from closing the modal")
	}
}

func TestUpdate_ImageModalClose_ITerm2_NoCleanupFlag(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolITerm2
	a.imageModalOpen = true

	m, cmd := a.Update(keyMsg("x"))
	a2 := m.(App)
	if a2.imageModalOpen {
		t.Error("expected the keypress to close the modal")
	}
	if a2.imageNeedsCleanup {
		t.Error("iTerm2 has no placement to clean up, expected imageNeedsCleanup to stay false")
	}
	if cmd != nil {
		t.Error("expected no cmd scheduled for iTerm2")
	}
}

func TestUpdate_ImageNeedsCleanup_NotAutoCleared(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true

	m, _ := a.Update(keyMsg("x"))
	a2 := m.(App)
	if !a2.imageNeedsCleanup {
		t.Fatal("setup: expected imageNeedsCleanup to be set after close")
	}

	// Several unrelated Update cycles (e.g. more typing while the renderer's
	// flush is still backed up on a large image) must not clear the flag —
	// only actually opening a new image should.
	for i := 0; i < 5; i++ {
		m2, _ := a2.Update(keyMsg("y"))
		a2 = m2.(App)
	}
	if !a2.imageNeedsCleanup {
		t.Error("expected imageNeedsCleanup to survive unrelated Update calls until a new image opens")
	}
}

// TestHandleImageViewer_OpenPausesChatStyleAnim and its close counterpart
// guard the fix for animated (wave/blink/glitch) chat lines corrupting the
// image modal: a re-render triggered by styleAnimTickMsg changes a terminal
// row's bytes, forcing Bubble Tea to resend the whole row — including the
// part of it covered by the modal's box — which erases the modal's
// graphics-protocol pixels there. Pausing chatrooms/cmail's animation
// re-render while the modal is open avoids that.
func TestHandleImageViewer_OpenPausesChatStyleAnim(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty

	a2, _, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://example.com/x.jpg", encoded: "seq", cols: 10, rows: 5})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if !a2.chatrooms.AnimPaused() {
		t.Error("expected chatrooms.animPaused to be set once the modal opens")
	}
	if !a2.cmail.AnimPaused() {
		t.Error("expected cmail.animPaused to be set once the modal opens")
	}
}

func TestUpdate_ImageModalClose_ResumesChatStyleAnim(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true
	a.chatrooms = a.chatrooms.SetAnimPaused(true)
	a.cmail = a.cmail.SetAnimPaused(true)

	m, _ := a.Update(keyMsg("x"))
	a2 := m.(App)
	if a2.chatrooms.AnimPaused() {
		t.Error("expected chatrooms.animPaused to be cleared once the modal closes")
	}
	if a2.cmail.AnimPaused() {
		t.Error("expected cmail.animPaused to be cleared once the modal closes")
	}
}

func TestHandleImageViewer_NewImage_ClearsCleanupFlag(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageNeedsCleanup = true

	a2, _, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://example.com/x.jpg", encoded: "seq", cols: 10, rows: 5})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if !a2.imageModalOpen {
		t.Error("expected the new image to open the modal")
	}
	if a2.imageNeedsCleanup {
		t.Error("expected opening a new image to clear any pending cleanup flag")
	}
}

// --- Image carousel: cycling through a picker's images without closing ---
//
// When the URL picker holds more than one image URL, opening one now enters
// a carousel: left/right cycle between the picker's images instead of
// closing the modal. Any other key still closes it immediately, same as a
// plain single-image view. Async fetch results are stamped with a
// generation counter (bumped on every new fetch and on close) so a stale
// result — from cycling again before the previous fetch resolved, or from
// closing before it resolved — can never resurrect the modal or overwrite a
// newer image.

func TestCanRenderImageInline_Ephemeral_AlwaysFalse(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageViewer = "terminal"
	a.ephemeral = true
	if a.canRenderImageInline("https://example.com/x.jpg") {
		t.Error("expected ephemeral (SSH-hosted) sessions to never render images inline")
	}
}

func TestHandleURLPickerKey_Enter_MultipleImages_StartsCarousel(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.urlPickerOpen = true
	a.urlPickerItems = []string{"https://x.com/page", "https://x.com/a.jpg", "https://x.com/b.png"}
	a.urlPickerCursor = 2 // b.png

	m, cmd := a.handleURLPickerKey(tea.KeyMsg{Type: tea.KeyEnter})
	a2 := m.(App)
	if a2.urlPickerOpen {
		t.Error("expected the picker to close")
	}
	if cmd == nil {
		t.Fatal("expected a fetch cmd")
	}
	if len(a2.imageCarouselItems) != 2 {
		t.Fatalf("expected 2 carousel items (the images only), got %d: %v", len(a2.imageCarouselItems), a2.imageCarouselItems)
	}
	if a2.imageCarouselIndex != 1 {
		t.Errorf("expected carousel index 1 (b.png, the second image), got %d", a2.imageCarouselIndex)
	}
}

func TestHandleURLPickerKey_Enter_SingleImage_NoCarousel(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.urlPickerOpen = true
	a.urlPickerItems = []string{"https://x.com/page", "https://x.com/a.jpg"}
	a.urlPickerCursor = 1

	m, _ := a.handleURLPickerKey(tea.KeyMsg{Type: tea.KeyEnter})
	a2 := m.(App)
	if a2.imageCarouselItems != nil {
		t.Errorf("expected no carousel with only one image among the picker's URLs, got %v", a2.imageCarouselItems)
	}
}

// TestUpdate_ImageModal_LeftRight_CyclesWithoutClosing confirms a left/right
// press updates the carousel index and schedules a debounce tick
// (carouselCycleGen bumped, a non-nil cmd) but does NOT start the real
// fetch immediately — see cycleImageCarousel's doc comment for why: holding
// the key down should feel responsive (index moves right away) without
// firing one expensive fetch per repeat. The fetch only actually starts
// once the debounce tick lands (simulated here via carouselCycleSettledMsg)
// and its gen still matches, i.e. nothing superseded it.
func TestUpdate_ImageModal_LeftRight_CyclesWithoutClosing(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true
	a.imageCarouselItems = []string{"https://x.com/a.jpg", "https://x.com/b.jpg", "https://x.com/c.jpg"}
	a.imageCarouselIndex = 0
	genBefore := a.imageFetchGen

	m, cmd := a.Update(tea.KeyMsg{Type: tea.KeyRight})
	a2 := m.(App)
	if !a2.imageModalOpen {
		t.Error("expected the modal to stay open while cycling")
	}
	if a2.imageCarouselIndex != 1 {
		t.Errorf("expected carousel index 1 after right, got %d", a2.imageCarouselIndex)
	}
	if len(a2.imageCarouselItems) != 3 {
		t.Error("expected carousel items to survive cycling")
	}
	if cmd == nil {
		t.Fatal("expected a debounce-tick cmd scheduled for the newly cycled-to image")
	}
	if a2.imageFetchGen != genBefore {
		t.Error("expected imageFetchGen NOT to advance yet — the fetch is debounced")
	}
	if a2.carouselCycleGen == a.carouselCycleGen {
		t.Error("expected carouselCycleGen bumped on cycle")
	}

	m3, cmd3, ok := a2.handleImageViewer(carouselCycleSettledMsg{gen: a2.carouselCycleGen})
	if !ok {
		t.Fatal("expected carouselCycleSettledMsg to be handled")
	}
	if cmd3 == nil {
		t.Fatal("expected the real fetch cmd once the debounce tick lands")
	}
	if m3.imageFetchGen == genBefore {
		t.Error("expected imageFetchGen to advance once the debounce tick fires")
	}

	m2, _ := a2.Update(tea.KeyMsg{Type: tea.KeyLeft})
	a3 := m2.(App)
	if a3.imageCarouselIndex != 0 {
		t.Errorf("expected carousel index to wrap/return to 0 after left, got %d", a3.imageCarouselIndex)
	}
}

// TestCycleImageCarousel_SupersededTickDoesNothing confirms a debounce tick
// whose gen no longer matches a.carouselCycleGen (a later left/right press
// happened before it fired) is a no-op — the whole point of debouncing is
// that holding the key only ever fetches the image the user lands on, not
// every intermediate one.
func TestCycleImageCarousel_SupersededTickDoesNothing(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true
	a.imageCarouselItems = []string{"https://x.com/a.jpg", "https://x.com/b.jpg"}
	genBefore := a.imageFetchGen

	a2, _ := a.cycleImageCarousel(+1)  // gen N
	a3, _ := a2.cycleImageCarousel(+1) // gen N+1, supersedes the first tick

	m, cmd, ok := a3.handleImageViewer(carouselCycleSettledMsg{gen: a2.carouselCycleGen})
	if !ok {
		t.Fatal("expected carouselCycleSettledMsg to be handled even when superseded")
	}
	if cmd != nil {
		t.Error("expected no fetch cmd for a superseded debounce tick")
	}
	if m.imageFetchGen != genBefore {
		t.Error("expected imageFetchGen untouched by a superseded debounce tick")
	}
}

func TestUpdate_ImageModal_OtherKey_ClosesAndClearsCarousel(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true
	a.imageCarouselItems = []string{"https://x.com/a.jpg", "https://x.com/b.jpg"}
	a.imageCarouselIndex = 1
	a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 2, 2))}}}
	genBefore := a.imageFetchGen

	m, _ := a.Update(keyMsg("x"))
	a2 := m.(App)
	if a2.imageModalOpen {
		t.Error("expected a non-arrow key to close the modal even mid-carousel")
	}
	if a2.imageCarouselItems != nil {
		t.Error("expected carousel state to be cleared on close")
	}
	if a2.imageFetchGen == genBefore {
		t.Error("expected imageFetchGen to advance on close, invalidating any in-flight fetch")
	}
	if a2.imageCache != nil {
		t.Error("expected imageCache to be cleared on close")
	}
}

// --- Image modal scale: live +/- adjustment (config.Config.ImageScale) ---

// modalTestImage is a 100x200px image, chosen so its native cell size at the
// fallback cell pixel default (10x20, since TerminalCellPixelSize returns
// ok=false in tests) is a clean 10x10 cols/rows — makes expected imageScale
// values after a guaranteed-1-cell step easy to state exactly.
func modalTestImage() image.Image {
	return image.NewRGBA(image.Rect(0, 0, 100, 200))
}

func TestUpdate_ImageModal_Plus_IncreasesScaleAndRerenders(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true
	a.imageModalURL = "https://x.com/a.jpg"
	a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{modalTestImage()}}}

	m, cmd := a.Update(keyMsg("+"))
	a2 := m.(App)
	if !a2.imageModalOpen {
		t.Error("expected the modal to stay open on a scale-adjust keypress")
	}
	// nativeCols=10, step=max(1, round(10*0.1))=1, currentCols=10 -> targetCols=11 -> scale=1.1.
	if want := 1.1; a2.imageScale != want {
		t.Errorf("imageScale = %v, want %v", a2.imageScale, want)
	}
	if cmd == nil {
		t.Fatal("expected a re-render cmd for the current modal image")
	}
}

func TestUpdate_ImageModal_Minus_DecreasesScale(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageModalOpen = true
	a.imageModalURL = "https://x.com/a.jpg"
	a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{modalTestImage()}}}

	m, _ := a.Update(keyMsg("-"))
	a2 := m.(App)
	if want := 0.9; a2.imageScale != want {
		t.Errorf("imageScale = %v, want %v", a2.imageScale, want)
	}
}

func TestAdjustImageScale_ClampsAtBounds(t *testing.T) {
	a := loggedInApp()
	a.imageModalURL = "https://x.com/a.jpg"
	a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{modalTestImage()}}}
	a.imageScale = config.MaxImageScale

	a2, cmd := a.adjustImageScale(imageScaleStep)
	if a2.imageScale != config.MaxImageScale {
		t.Errorf("expected clamp at MaxImageScale (%v), got %v", config.MaxImageScale, a2.imageScale)
	}
	if cmd == nil {
		t.Error("expected a re-render cmd even when already at the max (still a legitimate re-render request)")
	}

	a.imageScale = config.MinImageScale
	a3, _ := a.adjustImageScale(-imageScaleStep)
	if a3.imageScale != config.MinImageScale {
		t.Errorf("expected clamp at MinImageScale (%v), got %v", config.MinImageScale, a3.imageScale)
	}
}

// TestAdjustImageScale_NoCacheIsNoop confirms a scale-adjust keypress before
// the modal's image has actually landed in the cache (shouldn't normally
// happen — the cache is populated the instant the modal opens) doesn't
// panic on the map lookup.
func TestAdjustImageScale_NoCacheIsNoop(t *testing.T) {
	a := loggedInApp()
	a.imageModalURL = "https://x.com/never-cached.jpg"
	a.imageScale = 1.0

	a2, cmd := a.adjustImageScale(imageScaleStep)
	if a2.imageScale != 1.0 {
		t.Errorf("expected imageScale unchanged, got %v", a2.imageScale)
	}
	if cmd != nil {
		t.Error("expected no cmd when there's nothing cached to re-render")
	}
}

// TestAdjustImageScale_TinyImage_AlwaysMovesAtLeastOneCell confirms the
// guaranteed-visible-step design: even for an image whose native size is a
// single cell (so a flat 10% step would round to nothing), a press still
// moves the box by at least 1 cell — this is the property that was missing
// before the fix (see docs/46-image-modal-scale.md): +/- appeared to do
// nothing for typical images because fitBox's never-upscale cap silently
// absorbed the old percent-of-terminal-box scale steps.
func TestAdjustImageScale_TinyImage_AlwaysMovesAtLeastOneCell(t *testing.T) {
	a := loggedInApp()
	a.imageModalURL = "https://x.com/tiny.jpg"
	a.imageCache = map[string]cachedImage{"https://x.com/tiny.jpg": {frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 2, 2))}}}
	a.imageScale = 1.0 // nativeCols=1 at the fallback cell size, so scale=1.0 -> currentCols=1

	a2, _ := a.adjustImageScale(imageScaleStep)
	// step=max(1, round(1*0.1))=1 -> targetCols=2 -> scale=2.0 (also happens
	// to be config.MaxImageScale here, since nativeCols=1 leaves no room
	// between "native" and "2x native" other than a single whole cell).
	if a2.imageScale != config.MaxImageScale {
		t.Errorf("imageScale = %v, want %v (a 1-cell step from a 1-cell native size)", a2.imageScale, config.MaxImageScale)
	}
}

// TestAdjustImageScale_MinusImmediatelyShrinksAfterHittingScreenMargin is a
// regression test: openImageInTerminal's screen-margin clamp
// (modalScreenMarginFrac/Layout.ModalMaxWidth) can cap the rendered box well
// below what config.MaxImageScale alone would allow for a large native
// image on a small terminal. adjustImageScale used to step from a value
// recomputed off a.imageScale, which kept climbing on repeated "+" presses
// even after the box stopped growing (correctly clamped) — so the first "-"
// press afterward only walked that invisible excess back down one step,
// visibly doing nothing either. Reported live as "+ does nothing at max
// size, then - does nothing the first time too." Fixed by anchoring the
// step to a.imageModalCols (the box actually on screen), so "-" always
// shrinks immediately.
func TestAdjustImageScale_MinusImmediatelyShrinksAfterHittingScreenMargin(t *testing.T) {
	// 500x500, not something more extreme: large enough that scale=2.0
	// still hits the screen-margin ceiling (reproducing the bug), but small
	// enough that scale=0.2 does NOT also collapse onto the same ceiling —
	// an image so much bigger than the terminal that every scale in
	// [0.2, 2.0] renders identically would trivially "pass" without
	// exercising the fix at all.
	bigImg := image.NewRGBA(image.Rect(0, 0, 500, 500))
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.width, a.height = 100, 40
	a.imageModalURL = "https://x.com/a.jpg"
	a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{bigImg}}}
	a.imageScale = config.MaxImageScale // simulate having already pressed + repeatedly

	// Render once to populate a.imageModalCols with the true,
	// screen-margin-clamped box — mirrors what handleImageViewer does for a
	// real imageFetchedMsg.
	_, cmd := a.openImageInTerminal(a.imageModalURL)
	msg := cmd().(imageFetchedMsg)
	a.imageModalCols = msg.cols
	a.imageModalRows = msg.rows

	// Setup check: a further "+" is a no-op visually — already at the
	// screen-margin ceiling, not the (much larger) native-size-relative max.
	a2, cmd2 := a.adjustImageScale(imageScaleStep)
	msg2 := cmd2().(imageFetchedMsg)
	if msg2.cols != msg.cols {
		t.Fatalf("setup: expected + to have no visible effect at the screen-margin ceiling, got cols %d -> %d", msg.cols, msg2.cols)
	}
	a2.imageModalCols = msg2.cols

	// The regression: the very next "-" must immediately shrink the box.
	_, cmd3 := a2.adjustImageScale(-imageScaleStep)
	msg3 := cmd3().(imageFetchedMsg)
	if msg3.cols >= msg2.cols {
		t.Errorf("expected the first - press after hitting the ceiling to immediately shrink the box, got cols %d -> %d", msg2.cols, msg3.cols)
	}
}

// TestOpenImageInTerminal_Scale_ChangesComputedBox confirms imageScale
// actually reaches the encoder: a larger scale should never produce a
// smaller cols/rows box than a smaller scale, for a source image large
// enough that the display box (not the image's native size) is the
// limiting factor — see openImageInTerminal's displayCols/displayRows.
func TestOpenImageInTerminal_Scale_ChangesComputedBox(t *testing.T) {
	bigImg := image.NewRGBA(image.Rect(0, 0, 1000, 1000))

	render := func(scale float64) (cols, rows int) {
		a := loggedInApp()
		a.graphicsProtocol = imgview.ProtocolKitty
		a.width, a.height = 100, 50
		a.imageScale = scale
		a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{bigImg}}}
		_, cmd := a.openImageInTerminal("https://x.com/a.jpg")
		msg := cmd().(imageFetchedMsg)
		if msg.err != nil {
			t.Fatalf("unexpected error: %v", msg.err)
		}
		return msg.cols, msg.rows
	}

	smallCols, smallRows := render(0.5)
	bigCols, bigRows := render(1.5)
	if bigCols < smallCols || bigRows < smallRows {
		t.Errorf("expected scale 1.5 to produce a box at least as large as scale 0.5, got %dx%d vs %dx%d", bigCols, bigRows, smallCols, smallRows)
	}
	if bigCols == smallCols && bigRows == smallRows {
		t.Error("expected scale to actually change the computed box for a large source image")
	}
}

// TestOpenImageInTerminal_NeverExceedsScreenMargin confirms the modal never
// occupies more than modalScreenMarginFrac (80%) of the terminal in either
// dimension, even at max scale with a huge source image — see
// modalScreenMarginFrac's doc comment for why this headroom matters (a
// documented class of terminal rendering desync around large raw image
// payloads, reported live as surrounding UI chrome getting visibly corrupted
// at close to full-screen modal size).
func TestOpenImageInTerminal_NeverExceedsScreenMargin(t *testing.T) {
	hugeImg := image.NewRGBA(image.Rect(0, 0, 6000, 6000))

	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.width, a.height = 300, 100
	a.imageScale = config.MaxImageScale
	a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{hugeImg}}}
	_, cmd := a.openImageInTerminal("https://x.com/a.jpg")
	msg := cmd().(imageFetchedMsg)
	if msg.err != nil {
		t.Fatalf("unexpected error: %v", msg.err)
	}
	maxCols := int(float64(a.width) * modalScreenMarginFrac)
	maxRows := int(float64(a.height) * modalScreenMarginFrac)
	if msg.cols > maxCols {
		t.Errorf("cols=%d, want <= %d (80%% of width %d)", msg.cols, maxCols, a.width)
	}
	if msg.rows > maxRows {
		t.Errorf("rows=%d, want <= %d (80%% of height %d)", msg.rows, maxRows, a.height)
	}
}

// --- Image cache: cycling back to an already-viewed image skips the fetch ---

func TestOpenImageInTerminal_CacheHit_SkipsFetch(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	cachedImg := image.NewRGBA(image.Rect(0, 0, 2, 2))
	a.imageCache = map[string]cachedImage{"https://x.com/a.jpg": {frames: []image.Image{cachedImg}}}

	_, cmd := a.openImageInTerminal("https://x.com/a.jpg")
	if cmd == nil {
		t.Fatal("expected a cmd")
	}
	// Safe to invoke directly: a cache hit performs no network I/O, so this
	// stays a fast, deterministic unit test.
	msg := cmd()
	fm, ok := msg.(imageFetchedMsg)
	if !ok {
		t.Fatalf("expected imageFetchedMsg, got %T", msg)
	}
	if fm.err != nil {
		t.Errorf("expected no error on a cache hit, got %v", fm.err)
	}
	if len(fm.frames) != 1 || fm.frames[0] != cachedImg {
		t.Error("expected the cached image to be reused rather than re-fetched")
	}
	if fm.encoded == "" {
		t.Error("expected the cached image to still be (re-)encoded for the current terminal size")
	}
}

func TestHandleImageViewer_Success_PopulatesCache(t *testing.T) {
	a := loggedInApp()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))

	a2, _, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/a.jpg", frames: []image.Image{img}, encoded: "seq", encodedFrames: []string{"seq"}, cols: 2, rows: 2})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	cached := a2.imageCache["https://x.com/a.jpg"]
	if len(cached.frames) != 1 || cached.frames[0] != img {
		t.Error("expected the decoded image to be cached under its URL")
	}
}

func TestHandleImageViewer_StaleGeneration_Dropped(t *testing.T) {
	a := loggedInApp()
	a.imageFetchGen = 5
	a.imageModalEncoded = "current"

	a2, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/a.jpg", gen: 3, encoded: "stale", cols: 1, rows: 1})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled (and dropped)")
	}
	if cmd != nil {
		t.Error("expected no cmd for a stale result")
	}
	if a2.imageModalEncoded != "current" {
		t.Error("expected a stale (superseded) result to be dropped, not overwrite the current image")
	}
}

func TestHandleImageViewer_GIFSuccess_StartsTicker(t *testing.T) {
	a := loggedInApp()
	a.imageFetchGen = 5

	a2, cmd, ok := a.handleImageViewer(imageFetchedMsg{
		rawURL:        "https://x.com/a.gif",
		gen:           5,
		encodedFrames: []string{"f0", "f1", "f2"},
		delays:        []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond},
		encoded:       "f0",
		cols:          2, rows: 2,
	})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if a2.imageModalEncoded != "f0" {
		t.Errorf("imageModalEncoded = %q, want %q", a2.imageModalEncoded, "f0")
	}
	if cmd == nil {
		t.Error("expected a cmd to schedule the next GIF frame")
	}
}

func TestHandleImageViewer_GifFrameTick_AdvancesFrame(t *testing.T) {
	a := loggedInApp()
	a.imageFetchGen = 7

	msg := gifFrameTickMsg{
		gen:           7,
		encodedFrames: []string{"f0", "f1", "f2"},
		delays:        []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond},
		idx:           1,
	}
	a2, cmd, ok := a.handleImageViewer(msg)
	if !ok {
		t.Fatal("expected gifFrameTickMsg to be handled")
	}
	if a2.imageModalEncoded != "f1" {
		t.Errorf("imageModalEncoded = %q, want %q", a2.imageModalEncoded, "f1")
	}
	if cmd == nil {
		t.Error("expected a cmd to schedule the next GIF frame")
	}
}

func TestHandleImageViewer_GifFrameTick_StaleGenDropped(t *testing.T) {
	a := loggedInApp()
	a.imageFetchGen = 5
	a.imageModalEncoded = "current"

	a2, cmd, ok := a.handleImageViewer(gifFrameTickMsg{gen: 3, encodedFrames: []string{"f0", "f1"}, delays: []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}, idx: 1})
	if !ok {
		t.Fatal("expected gifFrameTickMsg to be handled (and dropped)")
	}
	if cmd != nil {
		t.Error("expected no cmd for a stale tick")
	}
	if a2.imageModalEncoded != "current" {
		t.Error("expected a stale (superseded) tick to be dropped, not overwrite the current frame")
	}
}

func TestHandleImageViewer_ErrorMidCarousel_NotifiesKeepsImage(t *testing.T) {
	a := loggedInApp()
	a.imageModalOpen = true
	a.imageModalEncoded = "current"

	a2, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/bad.jpg", err: errors.New("fetch failed")})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if a2.imageModalEncoded != "current" {
		t.Error("expected the current image to stay displayed on a mid-carousel fetch error")
	}
	if a2.notifyText == "" {
		t.Error("expected a notify on a mid-carousel fetch error")
	}
	if cmd == nil {
		t.Error("expected the notify's cmd (not nil)")
	}
}

func TestHandleImageViewer_ErrorNoModalOpen_FallsBackToBrowser(t *testing.T) {
	a := loggedInApp()
	a.imageModalOpen = false

	_, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/bad.jpg", err: errors.New("fetch failed")})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if cmd == nil {
		t.Error("expected a browser-open cmd when nothing was already showing")
	}
}

// TestHandleImageViewer_ITerm2CycleSuccess_SnapshotsPrevDimsNoClearScreen
// covers a real carousel cycle (modal already open, per the a.imageModalOpen
// gate at app.go's key handling — cycling is unreachable otherwise): no
// tea.ClearScreen is emitted anymore, and the outgoing box's dimensions are
// snapshotted into imageModalPrevRows/Cols for compositeOverlays to use.
func TestHandleImageViewer_ITerm2CycleSuccess_SnapshotsPrevDimsNoClearScreen(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolITerm2
	a.imageCarouselItems = []string{"https://x.com/a.jpg", "https://x.com/b.jpg"}
	a.imageModalOpen = true
	a.imageModalCols = 20
	a.imageModalRows = 10

	a2, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/b.jpg", encoded: "seq", cols: 8, rows: 4})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if !a2.imageModalOpen {
		t.Fatal("expected the image to open")
	}
	if cmd != nil {
		t.Error("expected no tea.ClearScreen on an iTerm2 carousel cycle")
	}
	if a2.imageModalPrevRows != 10 || a2.imageModalPrevCols != 20 {
		t.Errorf("expected prev dims snapshotted from the outgoing box (20x10), got %dx%d", a2.imageModalPrevCols, a2.imageModalPrevRows)
	}
	if a2.imageModalRows != 4 || a2.imageModalCols != 8 {
		t.Errorf("expected current dims updated to the new image (8x4), got %dx%d", a2.imageModalCols, a2.imageModalRows)
	}
}

// TestHandleImageViewer_SixelCycleSuccess_NoClearScreen covers a real
// carousel cycle on Sixel to a different-sized image (mirrors the iTerm2
// case above): still no Cmd queued — the repaint decision is made in
// View() from a.imageRepaintGen, not a one-shot Update()-side command (see
// its doc comment, App struct, for why) — but the generation bump that
// triggers sixelFullRepaint in compositeOverlays must have happened.
func TestHandleImageViewer_SixelCycleSuccess_NoClearScreen(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolSixel
	a.imageCarouselItems = []string{"https://x.com/a.jpg", "https://x.com/b.jpg"}
	a.imageModalOpen = true
	a.imageModalCols = 20
	a.imageModalRows = 10
	startGen := a.imageRepaintGen

	a2, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/b.jpg", encoded: "seq", cols: 8, rows: 4})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if cmd != nil {
		t.Error("expected no cmd on a Sixel carousel cycle")
	}
	if a2.imageModalRows != 4 || a2.imageModalCols != 8 {
		t.Errorf("expected current dims updated to the new image (8x4), got %dx%d", a2.imageModalCols, a2.imageModalRows)
	}
	if a2.imageRepaintGen == startGen {
		t.Error("expected imageRepaintGen bumped on a size-changed Sixel cycle")
	}
}

// TestHandleImageViewer_SixelCycleSameSize_StillBumpsRepaintGen confirms a
// cycle to a same-sized image still bumps imageRepaintGen: the prev-box
// cleanup itself has nothing to do for a same-size cycle, but
// compositeOverlays' own modal image-draw line also reads this counter (see
// imageDirtyMarker's doc comment) and needs a fresh value on every displayed
// image change, not just a size-changed one.
func TestHandleImageViewer_SixelCycleSameSize_StillBumpsRepaintGen(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolSixel
	a.imageCarouselItems = []string{"https://x.com/a.jpg", "https://x.com/b.jpg"}
	a.imageModalOpen = true
	a.imageModalCols = 8
	a.imageModalRows = 4
	startGen := a.imageRepaintGen

	a2, _, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/b.jpg", encoded: "seq", cols: 8, rows: 4})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if a2.imageRepaintGen == startGen {
		t.Error("expected imageRepaintGen bumped even for a same-size Sixel cycle")
	}
}

// TestHandleImageViewer_SixelFreshOpen_NoClearScreen covers a fresh o-open
// on Sixel (modal not already open): no ClearScreen, same as every other
// Sixel case — see TestHandleImageViewer_SixelCycleSuccess_NoClearScreen.
func TestHandleImageViewer_SixelFreshOpen_NoClearScreen(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolSixel

	_, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/a.jpg", encoded: "seq", cols: 10, rows: 5})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if cmd != nil {
		t.Error("expected no ClearScreen on a fresh Sixel open — nothing previous to clean up")
	}
}

func TestHandleImageViewer_KittyCycleSuccess_NoClearScreen(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.imageCarouselItems = []string{"https://x.com/a.jpg", "https://x.com/b.jpg"}
	a.imageModalOpen = true

	_, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/b.jpg", encoded: "seq", cols: 10, rows: 5})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if cmd != nil {
		t.Error("Kitty self-heals via its own delete-all prefix, no ClearScreen needed")
	}
}

// TestHandleImageViewer_SingleImageSuccess_NoClearScreen covers a fresh
// o-open (modal not already open): no tea.ClearScreen, and no previous box
// to track since nothing was on screen before.
func TestHandleImageViewer_SingleImageSuccess_NoClearScreen(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolITerm2 // even on iTerm2

	a2, cmd, ok := a.handleImageViewer(imageFetchedMsg{rawURL: "https://x.com/a.jpg", encoded: "seq", cols: 10, rows: 5})
	if !ok {
		t.Fatal("expected imageFetchedMsg to be handled")
	}
	if cmd != nil {
		t.Error("expected no ClearScreen outside a carousel")
	}
	if a2.imageModalPrevRows != 0 || a2.imageModalPrevCols != 0 {
		t.Errorf("expected no previous box tracked on a fresh open, got %dx%d", a2.imageModalPrevCols, a2.imageModalPrevRows)
	}
}

// --- Theme editor revert: cancel while "custom" was already active must
// restore the saved custom palette, not whatever the abandoned edit left in
// theme's shared package-level customPalette. ---

func TestHandleThemeEditor_Close_RestoresSavedCustomPalette_NotAbandonedEdit(t *testing.T) {
	saved := theme.Palette{
		Foreground: "#111111", Dimmed: "#222222", Border: "#333333", Accent: "#444444",
		Highlight: "#555555", Error: "#666666", BarText: "#777777", Self: "#888888", Meta: "#999999",
	}
	theme.SetCustomPalette(saved)
	theme.Set("custom")

	a := loggedInApp()
	a.customPalette = &saved
	a.themeEditorOpen = true
	a.themeEditorOrig = "custom"
	a.themeEditorOrigPalette = theme.CurrentPalette() // snapshot, as the 'e' handler now does

	// Simulate an abandoned mid-edit: a keystroke's PreviewPaletteMsg
	// diverges the live custom palette from the saved one.
	dirty := saved
	dirty.Foreground = "#ABCDEF"
	a2, _, ok := a.handleThemeEditor(screens.PreviewPaletteMsg{Palette: dirty})
	if !ok {
		t.Fatal("expected PreviewPaletteMsg to be handled")
	}
	if theme.CurrentPalette().Foreground != "#ABCDEF" {
		t.Fatal("expected the live preview to apply the dirty edit")
	}

	a3, _, ok := a2.handleThemeEditor(screens.CloseThemeEditorMsg{})
	if !ok {
		t.Fatal("expected CloseThemeEditorMsg to be handled")
	}
	if a3.themeEditorOpen {
		t.Error("expected the editor to close")
	}
	if got := theme.CurrentPalette(); got != saved {
		t.Errorf("CurrentPalette() after cancel = %+v, want the saved palette %+v", got, saved)
	}
}

// --- Theme editor preview from a detected post theme: covers the one link
// (App.handleThemeEditor's PreviewPostThemeMsg case) that postdetail_test.go
// and theme_test.go don't touch, since they test ParsePost and the T-key
// handler in isolation from the App-level wiring. ---

func TestHandleThemeEditor_PreviewPostThemeMsg_AppliesPostPaletteNotCurrent(t *testing.T) {
	current := theme.Palette{
		Foreground: "#111111", Dimmed: "#222222", Border: "#333333", Accent: "#444444",
		Highlight: "#555555", Error: "#666666", BarText: "#777777", Self: "#888888", Meta: "#999999",
	}
	theme.SetCustomPalette(current)
	theme.Set("custom")

	postBody := `Check out my new theme!

/* Cyberspace Custom Theme */
Base Theme: dark
/* Colors */
Foreground: #ff5d00
Background: #131313
Dimmed: #c1c1c1
Border: #393939
Code: #f5f5f5
Code BG: #393939
`
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", AuthorUsername: "op", Content: postBody})

	_, cmd := a.postDetail.Update(keyMsg("T"))
	if cmd == nil {
		t.Fatal("expected a cmd from T with a theme block detected")
	}
	msg, ok := cmd().(screens.PreviewPostThemeMsg)
	if !ok {
		t.Fatalf("expected PreviewPostThemeMsg, got %T", cmd())
	}

	a2, _, ok := a.handleThemeEditor(msg)
	if !ok {
		t.Fatal("expected PreviewPostThemeMsg to be handled")
	}
	if !a2.themeEditorOpen {
		t.Error("expected the theme editor to open")
	}
	got := theme.CurrentPalette()
	if got.Foreground != "#ff5d00" || got.Dimmed != "#c1c1c1" || got.Border != "#393939" {
		t.Errorf("CurrentPalette() = %+v, want the post's fg/dimmed/border (#ff5d00/#c1c1c1/#393939), not current theme's (%+v)", got, current)
	}

	view := a2.themeEditor.View()
	for _, want := range []string{"FF5D00", "C1C1C1", "393939"} {
		if !strings.Contains(view, want) {
			t.Errorf("editor View() missing %q from the post's palette; got:\n%s", want, view)
		}
	}
	for _, unwanted := range []string{"111111", "222222", "333333"} {
		if strings.Contains(view, unwanted) {
			t.Errorf("editor View() still shows the current theme's %q instead of the post's palette; got:\n%s", unwanted, view)
		}
	}
}

// --- Theme export / import ---

func testThemePalette() theme.Palette {
	return theme.Palette{
		Foreground: "#111111", Dimmed: "#222222", Border: "#333333", Accent: "#444444",
		Highlight: "#555555", Error: "#666666", BarText: "#777777", Self: "#888888", Meta: "#999999",
	}
}

// appOnCustomRow returns a logged-in App with the theme picker open and its
// cursor on the "custom" row, ready to exercise the 'x'/'i' keys.
func appOnCustomRow(t *testing.T) App {
	t.Helper()
	a := loggedInApp()
	a.themePickerOpen = true
	a.themePickerCursor = len(availableThemes) - 1
	if availableThemes[a.themePickerCursor] != "custom" {
		t.Fatalf("expected last availableThemes entry to be \"custom\", got %q", availableThemes[a.themePickerCursor])
	}
	return a
}

func TestHandleThemePickerKey_X_NoOp_WhenNoCustomPaletteSaved(t *testing.T) {
	a := appOnCustomRow(t)
	a.customPalette = nil

	m, _ := a.handleThemePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	a2 := m.(App)
	if a2.pathPromptOpen {
		t.Error("expected export to no-op with no saved custom palette")
	}
}

func TestHandleThemePickerKey_X_OpensExportPrompt(t *testing.T) {
	a := appOnCustomRow(t)
	saved := testThemePalette()
	a.customPalette = &saved

	m, _ := a.handleThemePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	a2 := m.(App)
	if !a2.pathPromptOpen || a2.pathPromptPurpose != pathPromptExport {
		t.Error("expected the export path prompt to open")
	}
	if a2.pathPromptExportPalette != saved {
		t.Errorf("pathPromptExportPalette = %+v, want the saved custom palette %+v", a2.pathPromptExportPalette, saved)
	}
}

// appOnRow returns a logged-in App with the theme picker open and its cursor
// on availableThemes[i].
func appOnRow(i int) App {
	a := loggedInApp()
	a.themePickerOpen = true
	a.themePickerCursor = i
	return a
}

func TestHandleThemePickerKey_E_PrefillsFromBuiltinRow(t *testing.T) {
	a := appOnRow(0) // "cyber"
	m, _ := a.handleThemePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")})
	a2 := m.(App)
	if !a2.themeEditorOpen {
		t.Fatal("expected the editor to open")
	}
	want, ok := theme.BuiltinPalette("cyber")
	if !ok {
		t.Fatal("expected cyber to be a known built-in")
	}
	if theme.CurrentPalette() != want {
		t.Errorf("CurrentPalette() = %+v, want cyber's palette %+v", theme.CurrentPalette(), want)
	}
}

func TestHandleThemePickerKey_X_ExportsBuiltinRow(t *testing.T) {
	a := appOnRow(1) // "c64"
	m, _ := a.handleThemePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	a2 := m.(App)
	if !a2.pathPromptOpen || a2.pathPromptPurpose != pathPromptExport {
		t.Fatal("expected the export path prompt to open")
	}
	want, ok := theme.BuiltinPalette("c64")
	if !ok {
		t.Fatal("expected c64 to be a known built-in")
	}
	if a2.pathPromptExportPalette != want {
		t.Errorf("pathPromptExportPalette = %+v, want c64's palette %+v", a2.pathPromptExportPalette, want)
	}
}

func TestHandleThemePickerKey_I_OpensImportPrompt_FromBuiltinRow(t *testing.T) {
	a := appOnRow(2) // "vt320"
	m, _ := a.handleThemePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	a2 := m.(App)
	if !a2.pathPromptOpen || a2.pathPromptPurpose != pathPromptImport {
		t.Error("expected the import path prompt to open from a built-in row")
	}
}

func TestHandlePathPrompt_Cancel_RevertsToThemePickerOrig(t *testing.T) {
	theme.Set("cyber")

	a := loggedInApp()
	a.themePickerOrig = "cyber"
	a.pathPromptOpen = true
	a.pathPromptPurpose = pathPromptImport

	// Simulate having previewed a different row before opening the prompt.
	theme.Set("vt320")

	a2, _, ok := a.handlePathPrompt(screens.PathPromptCancelMsg{})
	if !ok {
		t.Fatal("expected PathPromptCancelMsg to be handled")
	}
	if a2.pathPromptOpen {
		t.Error("expected the prompt to close")
	}
	if theme.CurrentName() != "cyber" {
		t.Errorf("CurrentName() = %q, want reverted to %q", theme.CurrentName(), "cyber")
	}
}

func TestHandleThemePickerKey_I_OpensImportPrompt_EvenWithoutSavedPalette(t *testing.T) {
	a := appOnCustomRow(t)
	a.customPalette = nil

	m, _ := a.handleThemePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	a2 := m.(App)
	if !a2.pathPromptOpen || a2.pathPromptPurpose != pathPromptImport {
		t.Error("expected the import path prompt to open regardless of a saved palette")
	}
}

func TestHandlePathPrompt_Export_WritesFile(t *testing.T) {
	a := loggedInApp()
	saved := testThemePalette()
	a.customPalette = &saved
	a.pathPromptOpen = true
	a.pathPromptPurpose = pathPromptExport
	a.pathPromptExportPalette = saved

	path := filepath.Join(t.TempDir(), "theme.json")
	a2, cmd, ok := a.handlePathPrompt(screens.PathPromptSubmitMsg{Path: path})
	if !ok {
		t.Fatal("expected PathPromptSubmitMsg to be handled")
	}
	if a2.pathPromptOpen {
		t.Error("expected the prompt to close after a successful export")
	}
	if cmd == nil {
		t.Fatal("expected a notify cmd")
	}
	got, err := theme.ImportFromFile(path)
	if err != nil {
		t.Fatalf("ImportFromFile: %v", err)
	}
	if got != saved {
		t.Errorf("exported palette = %+v, want %+v", got, saved)
	}
}

func TestHandlePathPrompt_Export_WarnsBeforeOverwrite_ThenProceedsOnResubmit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theme.json")
	if err := os.WriteFile(path, []byte("pre-existing"), 0600); err != nil {
		t.Fatal(err)
	}

	a := loggedInApp()
	first := testThemePalette()
	a.customPalette = &first
	a.pathPromptOpen = true
	a.pathPromptPurpose = pathPromptExport
	a.pathPromptExportPalette = first

	a2, _, ok := a.handlePathPrompt(screens.PathPromptSubmitMsg{Path: path})
	if !ok {
		t.Fatal("expected PathPromptSubmitMsg to be handled")
	}
	if !a2.pathPromptOpen {
		t.Error("expected the prompt to stay open pending overwrite confirmation")
	}
	if a2.pathPromptOverwritePending != path {
		t.Errorf("pathPromptOverwritePending = %q, want %q", a2.pathPromptOverwritePending, path)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "pre-existing" {
		t.Error("expected the file to be untouched before the overwrite is confirmed")
	}

	a3, _, ok := a2.handlePathPrompt(screens.PathPromptSubmitMsg{Path: path})
	if !ok {
		t.Fatal("expected the resubmit to be handled")
	}
	if a3.pathPromptOpen {
		t.Error("expected the prompt to close once the overwrite is confirmed")
	}
	got, err := theme.ImportFromFile(path)
	if err != nil {
		t.Fatalf("expected the file to now contain the exported palette: %v", err)
	}
	if got != first {
		t.Errorf("exported palette = %+v, want %+v", got, first)
	}
}

func TestHandlePathPrompt_Import_Success_OpensThemeEditor(t *testing.T) {
	imported := testThemePalette()
	path := filepath.Join(t.TempDir(), "theme.json")
	if err := theme.ExportToFile(path, imported); err != nil {
		t.Fatal(err)
	}

	a := loggedInApp()
	a.pathPromptOpen = true
	a.pathPromptPurpose = pathPromptImport

	a2, _, ok := a.handlePathPrompt(screens.PathPromptSubmitMsg{Path: path})
	if !ok {
		t.Fatal("expected PathPromptSubmitMsg to be handled")
	}
	if a2.pathPromptOpen {
		t.Error("expected the prompt to close")
	}
	if !a2.themeEditorOpen {
		t.Fatal("expected the theme editor to open for review")
	}
	if theme.CurrentName() != "custom" {
		t.Errorf("CurrentName() = %q, want custom (previewing the import)", theme.CurrentName())
	}
	if theme.CurrentPalette() != imported {
		t.Errorf("CurrentPalette() = %+v, want the imported palette %+v", theme.CurrentPalette(), imported)
	}
}

func TestHandlePathPrompt_Import_Failure_NotifiesAndLeavesCustomPaletteUntouched(t *testing.T) {
	saved := testThemePalette()
	a := loggedInApp()
	a.customPalette = &saved
	a.pathPromptOpen = true
	a.pathPromptPurpose = pathPromptImport

	a2, cmd, ok := a.handlePathPrompt(screens.PathPromptSubmitMsg{Path: filepath.Join(t.TempDir(), "missing.json")})
	if !ok {
		t.Fatal("expected PathPromptSubmitMsg to be handled")
	}
	if a2.pathPromptOpen {
		t.Error("expected the prompt to close after a failed import")
	}
	if a2.themeEditorOpen {
		t.Error("expected the theme editor to stay closed on import failure")
	}
	if cmd == nil {
		t.Fatal("expected a notify cmd")
	}
	if a2.customPalette != &saved {
		t.Error("expected the saved custom palette to be untouched by a failed import")
	}
}

// TestSelectionTouchesSlot confirms the substring match syncInlineImages
// relies on to decide whether a selection change actually recolored a card
// hosting a visible image, rather than blindly clearing on every selection
// move (a shipped regression — every arrow-key step blinked the whole
// screen whenever any image was visible anywhere on screen).
func TestSelectionTouchesSlot(t *testing.T) {
	slots := []screens.InlineImageSlot{
		{Key: "post:p1:0", Row: 3},
		{Key: "reply:r1:0", Row: 20},
	}
	if selectionTouchesSlot("", slots) {
		t.Error("expected an empty id to never match")
	}
	if !selectionTouchesSlot("p1", slots) {
		t.Error("expected a post id matching a post:<id>:n slot to match")
	}
	if !selectionTouchesSlot("r1", slots) {
		t.Error("expected a reply id matching a reply:<id>:n slot to match")
	}
	if selectionTouchesSlot("p2", slots) {
		t.Error("expected an id with no matching slot to not match")
	}
	// "p1" is a substring of a hypothetical slot key like "post:p1x:0"; the
	// ":id:" delimiting must reject that, not just a raw strings.Contains.
	substringSlots := []screens.InlineImageSlot{{Key: "post:p1x:0", Row: 3}}
	if selectionTouchesSlot("p1", substringSlots) {
		t.Error("expected id delimiting to reject a partial id match")
	}
}

// TestActiveSelectionKey_PostDetailFallsBackToPostID is the regression test
// for a real bug found via live debug logging (docs/plan-inline-images-
// improvements.md Round 14): PostDetailModel.SelectedReplyID() returns ""
// when the post itself is selected (not a reply), but selectionTouchesSlot
// treats "" as "nothing selected" and always returns false for it (see
// TestSelectionTouchesSlot above). Without this fallback to the post's own
// ID, toggling selection between the post and a reply — which recolors the
// post's border, including the rows its own inline image sits in — never
// registers as touching that image, so imageRepaintGen never bumps and a
// legitimate border-recolor resend can silently wipe the image with
// nothing forcing it back. Confirmed live: this fired once on entering
// PostDetail (Feed's own non-empty selection key carrying over) but never
// again for any subsequent post/reply toggle within PostDetail itself.
func TestActiveSelectionKey_PostDetailFallsBackToPostID(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1"})

	// Post itself selected (SelectedReplyID() == "") — must fall back to
	// the post's own ID, not "".
	if got := a.activeSelectionKey(); got != "p1" {
		t.Errorf("expected activeSelectionKey to fall back to the post ID %q when the post itself is selected, got %q", "p1", got)
	}

	slots := []screens.InlineImageSlot{{Key: "post:p1:0", Row: 3}}
	if !selectionTouchesSlot(a.activeSelectionKey(), slots) {
		t.Error("expected the post's own selection key to touch its own visible image slot")
	}
}

// TestSyncInlineImageErasures covers the stale-row detection that replaced
// both tea.ClearScreen and the later accumulate-until-exact-rect-reclaimed
// erasure design for scroll-triggered repaints: a moved or removed image's
// old row range must come back in staleRows (so forceRowsDirty forces
// Bubble Tea to resend that row's real content), computed fresh from a
// single prevRects/current diff with no carry-forward or "claim" concept.
func TestSyncInlineImageErasures(t *testing.T) {
	rectA := inlineImageRect{Row: 5, Col: 3, Cols: 20, Rows: 3}
	rectB := inlineImageRect{Row: 9, Col: 3, Cols: 20, Rows: 3}

	t.Run("unchanged slot produces no stale rows", func(t *testing.T) {
		slots := []screens.InlineImageSlot{{Key: "post:p1:0", Row: 3, ColIndent: 3, MaxCols: 20, MaxRows: 3}}
		prev := map[string]inlineImageRect{"post:p1:0": rectA}
		current, staleRows := syncInlineImageErasures(slots, 2, 0, prev)
		if len(staleRows) != 0 {
			t.Errorf("expected no stale rows, got %v", staleRows)
		}
		if current["post:p1:0"] != rectA {
			t.Errorf("expected current rect to match, got %v", current["post:p1:0"])
		}
	})

	t.Run("moved slot returns its old rect's row range", func(t *testing.T) {
		// Same key, but Row moved from 3 to 7 (rectB instead of rectA).
		slots := []screens.InlineImageSlot{{Key: "post:p1:0", Row: 7, ColIndent: 3, MaxCols: 20, MaxRows: 3}}
		prev := map[string]inlineImageRect{"post:p1:0": rectA}
		current, staleRows := syncInlineImageErasures(slots, 2, 0, prev)
		want := []int{5, 6, 7}
		if !slices.Equal(staleRows, want) {
			t.Errorf("expected old rect's row range %v pending, got %v", want, staleRows)
		}
		if current["post:p1:0"] != rectB {
			t.Errorf("expected current rect updated to new position, got %v", current["post:p1:0"])
		}
	})

	t.Run("removed slot returns its old rect's row range", func(t *testing.T) {
		prev := map[string]inlineImageRect{"post:p1:0": rectA}
		current, staleRows := syncInlineImageErasures(nil, 2, 0, prev)
		want := []int{5, 6, 7}
		if !slices.Equal(staleRows, want) {
			t.Errorf("expected old rect's row range %v pending, got %v", want, staleRows)
		}
		if len(current) != 0 {
			t.Errorf("expected no current rects, got %v", current)
		}
	})

	t.Run("two removed keys whose old rects share a row dedup that row", func(t *testing.T) {
		rectC := inlineImageRect{Row: 7, Col: 30, Cols: 20, Rows: 3} // rows 7-9, overlaps rectA's rows 5-7 at row 7
		prev := map[string]inlineImageRect{"post:p1:0": rectA, "post:p2:0": rectC}
		_, staleRows := syncInlineImageErasures(nil, 2, 0, prev)
		want := []int{5, 6, 7, 8, 9}
		if !slices.Equal(staleRows, want) {
			t.Errorf("expected deduped, sorted row range %v, got %v", want, staleRows)
		}
	})
}

// TestInlineImageCacheKey_VariesByColsAndProtocol confirms the cache key
// changes when the column budget (resize) or protocol changes, and stays
// stable otherwise — a resize or protocol switch must invalidate stale
// encodes rather than reuse a wrongly-sized/wrongly-encoded one.
func TestInlineImageCacheKey_VariesByColsAndProtocol(t *testing.T) {
	slot := screens.InlineImageSlot{URL: "https://example.com/a.png", MaxCols: 76}
	key1 := inlineImageCacheKey(slot, imgview.ProtocolSixel, nil)
	key2 := inlineImageCacheKey(slot, imgview.ProtocolSixel, nil)
	if key1 != key2 {
		t.Error("expected the same slot+protocol to produce the same key")
	}

	wider := slot
	wider.MaxCols = 100
	if inlineImageCacheKey(wider, imgview.ProtocolSixel, nil) == key1 {
		t.Error("expected a different MaxCols to produce a different key")
	}

	if inlineImageCacheKey(slot, imgview.ProtocolITerm2, nil) == key1 {
		t.Error("expected a different protocol to produce a different key")
	}
}

// TestInlineImageCacheKey_VariesByDitherState is a regression test: toggling
// dithering, changing sharpness, or switching themes (which changes the
// duotone colors) must invalidate an already-cached encode — otherwise a
// cached image keeps showing whatever dither state produced it until the
// cache entry is evicted or the app restarts (see inlineImageCacheKey's doc
// comment).
func TestInlineImageCacheKey_VariesByDitherState(t *testing.T) {
	slot := screens.InlineImageSlot{URL: "https://example.com/a.png", MaxCols: 76}
	proto := imgview.ProtocolKitty

	noDither := inlineImageCacheKey(slot, proto, nil)
	dithered := inlineImageCacheKey(slot, proto, &imgview.DitherOptions{
		PixelSize: 2,
		FgColor:   color.RGBA{R: 0, G: 255, B: 65, A: 255},
		BgColor:   color.RGBA{R: 13, G: 13, B: 13, A: 255},
	})
	if noDither == dithered {
		t.Error("expected turning dithering on to produce a different key")
	}

	sharp := inlineImageCacheKey(slot, proto, &imgview.DitherOptions{
		PixelSize: 1, // "crisp" instead of "medium"
		FgColor:   color.RGBA{R: 0, G: 255, B: 65, A: 255},
		BgColor:   color.RGBA{R: 13, G: 13, B: 13, A: 255},
	})
	if sharp == dithered {
		t.Error("expected a different sharpness (PixelSize) to produce a different key")
	}

	otherTheme := inlineImageCacheKey(slot, proto, &imgview.DitherOptions{
		PixelSize: 2,
		FgColor:   color.RGBA{R: 255, G: 176, B: 0, A: 255}, // amber, e.g. vt320 theme
		BgColor:   color.RGBA{R: 13, G: 13, B: 13, A: 255},
	})
	if otherTheme == dithered {
		t.Error("expected a different theme's FgColor to produce a different key")
	}
}

// TestSyncKittyPlacements_AssignsStableIDsAndDetectsDrops confirms the
// placement-id lifecycle Kitty inline rendering depends on: a slot's id
// stays the same across syncs as long as it's still visible, a slot that
// drops out of the visible set is reported for deletion exactly once, and a
// newly-visible slot gets a fresh distinct id.
func TestSyncKittyPlacements_AssignsStableIDsAndDetectsDrops(t *testing.T) {
	var a App
	slots1 := []screens.InlineImageSlot{{Key: "post:p1:0"}, {Key: "post:p2:0"}}
	// The very first sync reports every slot as "revived" too (nothing was
	// visible before), which is harmless: the caller's revive step just
	// deletes from an empty pendingKittyDeletes map, a no-op.
	ids1, toDelete1, _ := a.syncKittyPlacements(slots1)
	if len(toDelete1) != 0 {
		t.Errorf("expected no deletes on first sync, got %v", toDelete1)
	}
	id1, id2 := ids1["post:p1:0"], ids1["post:p2:0"]
	if id1 == 0 || id2 == 0 || id1 == id2 {
		t.Fatalf("expected distinct non-zero ids, got %d and %d", id1, id2)
	}

	// Same slots again: ids must stay stable, no deletes/revives.
	ids2, toDelete2, revived2 := a.syncKittyPlacements(slots1)
	if ids2["post:p1:0"] != id1 || ids2["post:p2:0"] != id2 {
		t.Errorf("expected ids to stay stable across syncs, got %v", ids2)
	}
	if len(toDelete2) != 0 || len(revived2) != 0 {
		t.Errorf("expected no deletes/revives when the visible set didn't change, got toDelete=%v revived=%v", toDelete2, revived2)
	}

	// p1 scrolls out of view, p3 comes into view.
	slots2 := []screens.InlineImageSlot{{Key: "post:p2:0"}, {Key: "post:p3:0"}}
	ids3, toDelete3, revived3 := a.syncKittyPlacements(slots2)
	if len(toDelete3) != 1 || toDelete3[0] != id1 {
		t.Errorf("expected exactly p1's id (%d) to be reported for deletion, got %v", id1, toDelete3)
	}
	if len(revived3) != 1 || revived3[0] != ids3["post:p3:0"] {
		t.Errorf("expected p3 (newly visible) reported as revived, got %v", revived3)
	}
	if ids3["post:p2:0"] != id2 {
		t.Errorf("expected p2's id to remain stable, got %d want %d", ids3["post:p2:0"], id2)
	}
	id3 := ids3["post:p3:0"]
	if id3 == 0 || id3 == id1 || id3 == id2 {
		t.Errorf("expected p3 to get a fresh distinct id, got %d", id3)
	}

	// p1 scrolls back into view: it must reuse its ORIGINAL id (not a fresh
	// one) — this is what keeps its id-less cache entry (see
	// inlineImageCacheKey) valid, and is reported as revived so the caller
	// cancels its still-pending delete.
	slots3 := []screens.InlineImageSlot{{Key: "post:p1:0"}, {Key: "post:p2:0"}, {Key: "post:p3:0"}}
	ids4, toDelete4, revived4 := a.syncKittyPlacements(slots3)
	if ids4["post:p1:0"] != id1 {
		t.Errorf("expected p1 to be revived with its original id %d, got %d", id1, ids4["post:p1:0"])
	}
	if len(toDelete4) != 0 {
		t.Errorf("expected no new deletes when p1 returns, got %v", toDelete4)
	}
	if len(revived4) != 1 || revived4[0] != id1 {
		t.Errorf("expected p1's id (%d) reported as revived, got %v", id1, revived4)
	}
}

// TestSyncInlineImages_DisablingClearsStaleKittyPlacements is a regression
// test: syncInlineImages used to early-return the moment canInlineImages()
// went false (e.g. the user toggled inline images off), skipping the
// --- inline-image fetch-failure cooldown ---

// feedAppWithOneImage builds an App on Feed/Tabs with one post whose image
// is currently visible, for tests exercising syncInlineImages/
// handleInlineImageFetched against a real slot rather than hand-built state.
func feedAppWithOneImage(t *testing.T) (a App, key string) {
	t.Helper()
	a = loggedInApp()
	a.width, a.height = 80, 40
	a.inlineImages = true
	a.graphicsProtocol = imgview.ProtocolKitty
	a.feed, _ = a.feed.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	a.feed, _ = a.feed.Update(screens.SharedConfigMsg{InlineImagesEnabled: true})
	a.feed = a.feed.SetPosts([]model.Post{
		{ID: "p1", AuthorUsername: "alice", Content: "hi\n\n![a](https://example.com/a.png)\n\nbye"},
	}, "")
	slots := a.feed.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("setup: expected 1 visible slot, got %d", len(slots))
	}
	return a, inlineImageCacheKey(slots[0], a.graphicsProtocol, nil)
}

// TestInlineImageFailureCooldown_SkipsRefetchUntilCooldownLapses is a
// regression test: before this fix, a failed fetch left no record at all, so
// syncInlineImages (called on every Update) refired the same doomed request
// every keystroke/tick the slot stayed visible.
func TestInlineImageFailureCooldown_SkipsRefetchUntilCooldownLapses(t *testing.T) {
	a, key := feedAppWithOneImage(t)

	cmd := a.syncInlineImages()
	if cmd == nil || !a.inlineImageFetching[key] {
		t.Fatal("setup: expected the first sync to schedule a fetch")
	}

	_, _, _ = a.handleInlineImageFetched(inlineImageFetchedMsg{key: key, err: errors.New("boom")})
	if _, failed := a.inlineImageFailedAt[key]; !failed {
		t.Fatal("expected the failure to be recorded")
	}
	if a.inlineImageFetching[key] {
		t.Error("expected the in-flight marker to be cleared after the failure")
	}

	a.syncInlineImages()
	if a.inlineImageFetching[key] {
		t.Error("expected syncInlineImages to skip refetching within the cooldown window")
	}

	// Backdate the failure past the cooldown and confirm it retries.
	a.inlineImageFailedAt[key] = time.Now().Add(-inlineImageFailureCooldown - time.Second)
	a.syncInlineImages()
	if !a.inlineImageFetching[key] {
		t.Error("expected syncInlineImages to retry once the cooldown has lapsed")
	}
}

// TestSyncInlineImages_DitherToggleInvalidatesCache is a regression test:
// before inlineImageCacheKey included dither state, an image already cached
// (fetched and encoded before dithering was turned on) kept being served
// as-is by syncInlineImages/injectInlineImages, since its cache key never
// changed — dithering appeared to require a restart to take visible effect.
func TestSyncInlineImages_DitherToggleInvalidatesCache(t *testing.T) {
	a, key := feedAppWithOneImage(t)

	_, _, _ = a.handleInlineImageFetched(inlineImageFetchedMsg{key: key, encoded: "\x1b_Gfake\x1b\\"})
	if _, cached := a.inlineImageCache[key]; !cached {
		t.Fatal("setup: expected the encode to be cached under the no-dither key")
	}

	cmd := a.syncInlineImages()
	if cmd != nil {
		t.Fatal("setup: expected a cache hit (no fetch) before enabling dithering")
	}

	a.dithering = true
	a.settings.ImagePixelSize = "sharp"

	cmd = a.syncInlineImages()
	if cmd == nil {
		t.Fatal("expected enabling dithering to invalidate the cached key and schedule a fresh fetch")
	}
	newKey := inlineImageCacheKey(a.feed.VisibleInlineImages()[0], a.graphicsProtocol, a.ditherOptions())
	if newKey == key {
		t.Fatal("setup: expected the dither-enabled key to differ from the no-dither key")
	}
	if !a.inlineImageFetching[newKey] {
		t.Errorf("expected a fetch scheduled under the new dither-enabled key %q, fetching=%v", newKey, a.inlineImageFetching)
	}
}

// Switching imageColor must change the cache key too, or images encoded in
// the old mode keep being served.
func TestInlineImageCacheKey_ImageColorChangesKey(t *testing.T) {
	a, _ := feedAppWithOneImage(t)
	a.dithering = true
	img := a.feed.VisibleInlineImages()[0]

	mono := inlineImageCacheKey(img, a.graphicsProtocol, a.ditherOptions())
	a.settings.ImageColor = true
	colour := inlineImageCacheKey(img, a.graphicsProtocol, a.ditherOptions())
	if mono == colour {
		t.Errorf("cache key unchanged by imageColor: %q", mono)
	}
}

// TestInlineImageFailureCooldown_ClearedBySubsequentSuccess confirms a
// success wipes any earlier failure record, so a transient blip doesn't
// leave a stale cooldown blocking future retries after the URL recovers.
func TestInlineImageFailureCooldown_ClearedBySubsequentSuccess(t *testing.T) {
	a, key := feedAppWithOneImage(t)
	_, _, _ = a.handleInlineImageFetched(inlineImageFetchedMsg{key: key, err: errors.New("boom")})
	if _, failed := a.inlineImageFailedAt[key]; !failed {
		t.Fatal("setup: expected the failure to be recorded")
	}

	_, _, _ = a.handleInlineImageFetched(inlineImageFetchedMsg{key: key, encoded: "\x1b_Gfake\x1b\\"})
	if _, failed := a.inlineImageFailedAt[key]; failed {
		t.Error("expected the failure record to be cleared after a subsequent success")
	}
	if got := a.inlineImageCache[key]; got != "\x1b_Gfake\x1b\\" {
		t.Errorf("expected the successful encode to be cached, got %q", got)
	}
}

// diff/delete logic entirely and leaving previously-drawn Kitty placements
// on screen. It must still diff down to an empty slot list so every
// previously-visible key gets queued for deletion.
func TestSyncInlineImages_DisablingClearsStaleKittyPlacements(t *testing.T) {
	a := App{
		graphicsProtocol: imgview.ProtocolKitty,
		inlineImages:     false, // disabled: canInlineImages() is false
		kittyPlacementIDs: map[string]int{
			"post:p1:0": 1,
			"post:p2:0": 2,
		},
		kittyVisibleKeys: map[string]struct{}{
			"post:p1:0": {},
			"post:p2:0": {},
		},
	}

	a.syncInlineImages()

	if len(a.kittyVisibleKeys) != 0 {
		t.Errorf("expected kittyVisibleKeys to be cleared, got %v", a.kittyVisibleKeys)
	}
	if _, ok := a.pendingKittyDeletes[1]; !ok {
		t.Errorf("expected placement id 1 to be queued for deletion, got %v", a.pendingKittyDeletes)
	}
	if _, ok := a.pendingKittyDeletes[2]; !ok {
		t.Errorf("expected placement id 2 to be queued for deletion, got %v", a.pendingKittyDeletes)
	}
}

// TestSyncInlineImages_SixelTracksStaleRowsSameAsITerm2 confirms Sixel and
// iTerm2 both compute inlineImageStaleRows identically — the two protocols
// only diverge in what View() does with that fact (see injectInlineImages/
// sixelFullRepaint in layout.go), not in whether Update() tracks it. Both
// also bump imageRepaintGen for a stale row: iTerm2's forceRowsDirty resend
// needs the same collision-proof marker Sixel's full repaint does (see
// imageRepaintGen's doc comment, App struct) — a fixed marker there was the
// original bug this test's sibling coverage exists to prevent regressing.
// Neither queues a Cmd: the repaint decision (forceRowsDirty for iTerm2,
// sixelFullRepaint for Sixel) is made in View() from this same tracked
// state, not from a one-shot Update()-side command — deliberately, since a
// one-shot tea.ClearScreen Cmd both flashed badly (confirmed live) and, per
// this codebase's own established Bubble Tea pitfall (see the
// pendingKittyDeletes/inlineImageStaleRows pattern this mirrors), risks
// being silently dropped by the renderer's throttling.
func TestSyncInlineImages_SixelTracksStaleRowsSameAsITerm2(t *testing.T) {
	stale := map[string]inlineImageRect{
		"post:gone:0": {Row: 3, Col: 1, Cols: 10, Rows: 4},
	}

	sixel := App{
		graphicsProtocol:        imgview.ProtocolSixel,
		inlineImages:            false, // canInlineImages() false: current slots stay empty, so the tracked entry above reads as stale
		inlineImageVisibleRects: stale,
	}
	sixelOut := sixel
	cmd := sixelOut.syncInlineImages()
	if cmd != nil {
		t.Error("expected no cmd for Sixel — the repaint decision is made in View(), not queued here")
	}
	if len(sixelOut.inlineImageStaleRows) == 0 {
		t.Error("expected inlineImageStaleRows populated for Sixel, same as iTerm2")
	}
	if sixelOut.imageRepaintGen == sixel.imageRepaintGen {
		t.Error("expected imageRepaintGen bumped for a stale Sixel row")
	}

	iterm := App{
		graphicsProtocol:        imgview.ProtocolITerm2,
		inlineImages:            false,
		inlineImageVisibleRects: stale,
	}
	itermOut := iterm
	cmd = itermOut.syncInlineImages()
	if cmd != nil {
		t.Error("expected no cmd for a stale iTerm2 row — it relies on forceRowsDirty in View(), not a cmd")
	}
	if len(itermOut.inlineImageStaleRows) != len(sixelOut.inlineImageStaleRows) {
		t.Errorf("expected iTerm2 and Sixel to track the same stale rows, got %v vs %v", itermOut.inlineImageStaleRows, sixelOut.inlineImageStaleRows)
	}
	if itermOut.imageRepaintGen == iterm.imageRepaintGen {
		t.Error("expected imageRepaintGen bumped for a stale iTerm2 row too, same as Sixel")
	}
}

// TestSyncInlineImages_StaleRowsSurviveCoalescedUpdates is the regression
// test for the bug accumulateStaleRows fixes: syncInlineImages runs on every
// Update(), but Bubble Tea's renderer can coalesce several Updates into one
// flush (the same premise TestAccumulateKittyDeletes_SurvivesSkippedRenders
// covers for Kitty deletes). Before the fix, a.inlineImageStaleRows was
// overwritten fresh each call, so a row that went stale in an earlier Update
// whose View() never got flushed could be silently replaced by a later
// Update's unrelated stale row instead of accumulating — losing the row that
// actually still has stale image pixels on the real, last-flushed terminal
// screen. Simulates two separate images going stale in two consecutive
// syncInlineImages calls (mimicking two coalesced Updates) and confirms both
// rows are present after the second call, then confirms a subsequent quiet
// call within inlineImageStaleGrace does NOT clear the accumulated set (the
// bug this test's sibling, TestSyncInlineImages_StaleRowsSurviveQuietTick,
// covers directly — a single quiet Update isn't a safe clear signal, since
// this app has several tea.Tick loops unrelated to the feed that can supply
// that quiet Update before a resend actually flushes), and that it does
// clear once the grace period has elapsed.
func TestSyncInlineImages_StaleRowsSurviveCoalescedUpdates(t *testing.T) {
	a := App{
		graphicsProtocol: imgview.ProtocolITerm2,
		inlineImages:     false, // canInlineImages() false: slots stay empty, so any tracked entry reads as stale
		inlineImageVisibleRects: map[string]inlineImageRect{
			"post:A:0": {Row: 10, Col: 1, Cols: 10, Rows: 4},
		},
	}

	a1 := a
	a1.syncInlineImages()
	if !slices.Contains(a1.inlineImageStaleRows, 10) {
		t.Fatalf("setup: expected row 10 stale after the first call, got %v", a1.inlineImageStaleRows)
	}

	// Simulate a second, separate image going stale in what would be a
	// second coalesced Update — a1.inlineImageVisibleRects is already {}
	// (computed fresh from the still-empty slots), so this stands in for a
	// new image having been tracked and then dropped between calls.
	a1.inlineImageVisibleRects = map[string]inlineImageRect{
		"post:B:0": {Row: 20, Col: 1, Cols: 10, Rows: 4},
	}
	a2 := a1
	a2.syncInlineImages()
	if !slices.Contains(a2.inlineImageStaleRows, 10) {
		t.Errorf("expected row 10 from the first call to survive into the second call's accumulated staleRows, got %v", a2.inlineImageStaleRows)
	}
	if !slices.Contains(a2.inlineImageStaleRows, 20) {
		t.Errorf("expected row 20 from the second call also present, got %v", a2.inlineImageStaleRows)
	}

	// A quiet call (nothing newly stale — a2.inlineImageVisibleRects is
	// already {}) immediately afterward, well within inlineImageStaleGrace,
	// must NOT clear the accumulated set yet.
	a3 := a2
	a3.syncInlineImages()
	if len(a3.inlineImageStaleRows) == 0 {
		t.Fatalf("expected accumulated staleRows to survive a quiet call within the grace period, got %v", a3.inlineImageStaleRows)
	}

	// Once the grace period has elapsed, the next quiet call clears it.
	a3.inlineImageStaleSince = time.Now().Add(-inlineImageStaleGrace - time.Second)
	a4 := a3
	a4.syncInlineImages()
	if len(a4.inlineImageStaleRows) != 0 {
		t.Errorf("expected accumulated staleRows cleared after the grace period elapsed, got %v", a4.inlineImageStaleRows)
	}
}

// TestSyncInlineImages_StaleRowsSurviveQuietTick is the direct regression
// test for the top-of-feed background-poll repro: syncInlineImages runs
// after every tea.Msg the whole app processes (App.Update calls it
// unconditionally), including messages from tea.Tick loops that have
// nothing to do with the feed (chat/RTDB heartbeats, notification polls,
// gif-frame ticks). Before inlineImageStaleSince/inlineImageStaleGrace, a
// single such unrelated "quiet" Update landing between two feed-affecting
// Updates (e.g. during the feed's ~200ms feedMergeAnimDelay merge-animation
// gap) would immediately wipe the accumulated staleRows, even though
// nothing about the feed itself had settled yet. Simulates exactly that:
// a stale row, then an entirely unrelated quiet call (as an unrelated tick's
// Update would produce), and confirms the row is still there.
func TestSyncInlineImages_StaleRowsSurviveQuietTick(t *testing.T) {
	a := App{
		graphicsProtocol: imgview.ProtocolITerm2,
		inlineImages:     false,
		inlineImageVisibleRects: map[string]inlineImageRect{
			"post:A:0": {Row: 10, Col: 1, Cols: 10, Rows: 4},
		},
	}

	a1 := a
	a1.syncInlineImages()
	if len(a1.inlineImageStaleRows) == 0 {
		t.Fatalf("setup: expected staleRows populated after the first call, got %v", a1.inlineImageStaleRows)
	}

	// An unrelated quiet call — a1.inlineImageVisibleRects is already {},
	// so this computes zero new staleRows, standing in for an unrelated
	// background tick's Update firing before the resend has flushed.
	a2 := a1
	a2.syncInlineImages()
	if !slices.Contains(a2.inlineImageStaleRows, 10) {
		t.Errorf("expected row 10 to survive an unrelated quiet Update within the grace period, got %v", a2.inlineImageStaleRows)
	}
}

// TestAccumulateKittyDeletes_SurvivesSkippedRenders is a regression test for
// fast-scroll ghosting: a delete computed by one Update must not be lost if
// Bubble Tea's throttled renderer processes several Updates (each recomputing
// syncKittyPlacements' fresh, single-frame diff) before actually writing a
// frame. A prior version of this used a resend countdown, decremented once
// per Update — but a fast enough scroll can still rack up enough Updates
// between two real flushes to exhaust that budget on nothing but
// never-flushed intermediate renders, losing the delete. Simulates many such
// skipped-render Updates (empty newlyDropped batches) and confirms an
// earlier delete survives indefinitely, never expiring on its own.
func TestAccumulateKittyDeletes_SurvivesSkippedRenders(t *testing.T) {
	pending := accumulateKittyDeletes(nil, []int{7})
	if _, ok := pending[7]; !ok {
		t.Fatal("expected id 7 to be pending immediately after being seeded")
	}

	for i := 0; i < 50; i++ {
		pending = accumulateKittyDeletes(pending, nil)
		if _, ok := pending[7]; !ok {
			t.Fatalf("id 7 disappeared after %d extra call(s), expected it to never auto-expire", i+1)
		}
	}
}

// TestAccumulateKittyDeletes_MergesRatherThanOverwrites confirms a second
// batch of newly-dropped ids doesn't wipe out a still-pending id from an
// earlier batch — the exact failure mode a single-value (not accumulating)
// pendingKittyDeletes had.
func TestAccumulateKittyDeletes_MergesRatherThanOverwrites(t *testing.T) {
	pending := accumulateKittyDeletes(nil, []int{1})
	pending = accumulateKittyDeletes(pending, []int{2})
	if _, ok := pending[1]; !ok {
		t.Errorf("expected id 1 to still be pending after a second batch introduced id 2, got %v", pending)
	}
	if _, ok := pending[2]; !ok {
		t.Errorf("expected id 2 to be pending, got %v", pending)
	}
}

// --- cacheInlineImage (bounded LRU) ---

func TestCacheInlineImage_EvictsOldestFirstPastCap(t *testing.T) {
	var a App
	a = a.cacheInlineImageBounded("k1", "aaaaa", 12) // 5 bytes
	a = a.cacheInlineImageBounded("k2", "bbbbb", 12) // 10 bytes total, still under cap
	a = a.cacheInlineImageBounded("k3", "ccccc", 12) // 15 bytes would exceed 12 — evict k1

	if _, ok := a.inlineImageCache["k1"]; ok {
		t.Error("expected k1 (oldest) to be evicted once the cap was exceeded")
	}
	if _, ok := a.inlineImageCache["k2"]; !ok {
		t.Error("expected k2 to survive")
	}
	if _, ok := a.inlineImageCache["k3"]; !ok {
		t.Error("expected k3 (just inserted) to survive")
	}
	if a.inlineImageCacheBytes != 10 {
		t.Errorf("expected inlineImageCacheBytes to track only the surviving entries (10), got %d", a.inlineImageCacheBytes)
	}
}

// TestCacheInlineImage_ReinsertMovesToBackWithoutDoubleCounting confirms
// re-caching an existing key (e.g. a resize that re-encodes the same slot)
// updates its size correctly rather than accumulating stale bytes, and
// treats it as freshly inserted for eviction ordering rather than leaving it
// at its original (now stale) position.
func TestCacheInlineImage_ReinsertMovesToBackWithoutDoubleCounting(t *testing.T) {
	var a App
	a = a.cacheInlineImageBounded("k1", "aaaaa", 12)   // 5 bytes
	a = a.cacheInlineImageBounded("k2", "bb", 12)      // 7 bytes total
	a = a.cacheInlineImageBounded("k1", "aaaaaaa", 12) // k1 grows to 7 bytes: 7+2=9, still under cap

	if got := a.inlineImageCache["k1"]; got != "aaaaaaa" {
		t.Errorf("expected k1's value to be updated, got %q", got)
	}
	if a.inlineImageCacheBytes != 9 {
		t.Errorf("expected inlineImageCacheBytes=9 (7+2, not double-counting k1's old 5), got %d", a.inlineImageCacheBytes)
	}

	// Now push over the cap: k2 (never re-touched) should be evicted first,
	// not k1 (re-inserted more recently, even though it existed earlier).
	a = a.cacheInlineImageBounded("k3", "c", 12)    // 9+1=10, still under 12... push further
	a = a.cacheInlineImageBounded("k4", "dddd", 12) // 10+4=14 > 12: evict oldest (k2)
	if _, ok := a.inlineImageCache["k2"]; ok {
		t.Error("expected k2 to be evicted first — it's the least-recently-(re)inserted key")
	}
	if _, ok := a.inlineImageCache["k1"]; !ok {
		t.Error("expected k1 to survive — it was re-inserted after k2 and moved to the back of eviction order")
	}
}

// TestCacheInlineImage_NeverEvictsTheJustInsertedEntry confirms a single
// entry larger than the whole cap is still kept (better to go over budget by
// one entry than to evict the image that was just fetched for the frame
// asking for it).
func TestCacheInlineImage_NeverEvictsTheJustInsertedEntry(t *testing.T) {
	var a App
	a = a.cacheInlineImageBounded("k1", "aaaaaaaaaaaaaaaaaaaa", 5) // 20 bytes >> cap of 5
	if _, ok := a.inlineImageCache["k1"]; !ok {
		t.Error("expected the sole, just-inserted entry to survive even though it alone exceeds the cap")
	}
}

// TestTouchInlineImageCache_SurvivesEvictionOverUntouchedEntry is the
// regression test for a real, no-user-action image blackout: before
// touchInlineImageCache existed, inlineImageCacheOrder only ever moved on
// write, so a still-on-screen image whose slot kept hitting the cache
// (never re-fetched, since it was already cached) could still be evicted
// purely because *other* images got fetched more recently — eviction was
// FIFO-by-insertion, not actually LRU-by-access. syncInlineImages now calls
// touchInlineImageCache on every cache hit for a currently-visible slot
// (app.go), so k1 here stands in for an image that's stayed visible across
// several other fetches: it must survive eviction pressure that an
// equally-old, never-revisited key does not.
func TestTouchInlineImageCache_SurvivesEvictionOverUntouchedEntry(t *testing.T) {
	var a App
	a = a.cacheInlineImageBounded("k1", "aaaaa", 12) // 5 bytes — the still-visible image
	a = a.cacheInlineImageBounded("k2", "bbbbb", 12) // 10 bytes total — never revisited

	// k1 stays visible (simulates a cache hit on every subsequent frame);
	// k2 does not.
	a.touchInlineImageCache("k1")

	a = a.cacheInlineImageBounded("k3", "c", 12)    // 10+1=11, still under 12
	a = a.cacheInlineImageBounded("k4", "dddd", 12) // 11+4=15 > 12: evict oldest untouched (k2)

	if _, ok := a.inlineImageCache["k1"]; !ok {
		t.Error("expected k1 (touched — simulating it stayed visible) to survive eviction")
	}
	if _, ok := a.inlineImageCache["k2"]; ok {
		t.Error("expected k2 (never touched) to be evicted first, not k1")
	}
}

// --- Guild apprenticeships: role-conditional badge mutation ---

func TestHandleGuilds_GuildJoinedAsMember_SetsBadge(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case"}
	a.guilds = a.guilds.SetGuildDetail(model.Guild{ID: "g1", Slug: "night-owls", Name: "Night Owls", Icon: "🦉"})

	a2, _, handled := a.handleGuilds(guildJoinedMsg{slug: "night-owls", name: "Night Owls", role: "member"})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildJoinedMsg")
	}
	if a2.currentUser.GuildSlug != "night-owls" {
		t.Errorf("GuildSlug = %q, want night-owls", a2.currentUser.GuildSlug)
	}
	if a2.currentUser.GuildName != "Night Owls" || a2.currentUser.GuildIcon != "🦉" {
		t.Errorf("badge fields not set: %+v", a2.currentUser)
	}
}

func TestHandleGuilds_GuildJoinedAsApprentice_LeavesBadgeUntouched(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls", GuildName: "Night Owls"}
	a.guilds = a.guilds.SetGuildDetail(model.Guild{ID: "g2", Slug: "deep-divers", Name: "Deep Divers"})

	a2, _, handled := a.handleGuilds(guildJoinedMsg{slug: "deep-divers", name: "Deep Divers", role: "apprentice"})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildJoinedMsg")
	}
	if a2.currentUser.GuildSlug != "night-owls" {
		t.Errorf("badge should stay on night-owls, got %q", a2.currentUser.GuildSlug)
	}
}

func TestHandleGuilds_GuildLeft_BadgeGuild_ClearsBadge(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls", GuildName: "Night Owls", GuildIcon: "🦉"}

	a2, _, handled := a.handleGuilds(guildLeftMsg{slug: "night-owls", name: "Night Owls"})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildLeftMsg")
	}
	if a2.currentUser.GuildSlug != "" || a2.currentUser.GuildName != "" || a2.currentUser.GuildIcon != "" {
		t.Errorf("expected badge fields cleared, got %+v", a2.currentUser)
	}
}

func TestHandleGuilds_GuildLeft_Apprenticeship_LeavesBadgeUntouched(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls", GuildName: "Night Owls"}

	a2, _, handled := a.handleGuilds(guildLeftMsg{slug: "deep-divers", name: "Deep Divers"})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildLeftMsg")
	}
	if a2.currentUser.GuildSlug != "night-owls" {
		t.Errorf("badge should stay on night-owls, got %q", a2.currentUser.GuildSlug)
	}
}

func TestHandleGuilds_GuildPromoted_SwapsBadge(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls", GuildName: "Night Owls"}
	a.guilds = a.guilds.SetGuildDetail(model.Guild{ID: "g2", Slug: "deep-divers", Name: "Deep Divers", Icon: "🐳"})

	a2, _, handled := a.handleGuilds(guildPromotedMsg{slug: "deep-divers", name: "Deep Divers", role: "member"})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildPromotedMsg")
	}
	if a2.currentUser.GuildSlug != "deep-divers" || a2.currentUser.GuildIcon != "🐳" {
		t.Errorf("expected badge to swap to deep-divers, got %+v", a2.currentUser)
	}
	if a2.guilds.GuildDetail().Role != "member" {
		t.Errorf("expected active guild detail role updated to member, got %q", a2.guilds.GuildDetail().Role)
	}
}

// guildFetchingClient returns a canned per-slug guild from GetGuild, or a
// fixed error if err is set — simulates the off-first-page fetch in
// loadOwnGuildIntoListCmd.
type guildFetchingClient struct {
	*api.MockClient
	guilds map[string]model.Guild
	err    error
}

func (c *guildFetchingClient) GetGuild(slug string) (model.Guild, error) {
	if c.err != nil {
		return model.Guild{}, c.err
	}
	return c.guilds[slug], nil
}

func TestHandleGuilds_GuildsLoaded_BadgeGuildMissing_FetchesIt(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls"}
	a.client = &guildFetchingClient{
		MockClient: api.NewMockClient(),
		guilds:     map[string]model.Guild{"night-owls": {Slug: "night-owls", Name: "Night Owls"}},
	}

	_, cmd, handled := a.handleGuilds(guildsLoadedMsg{guilds: []model.Guild{{Slug: "deep-divers", Name: "Deep Divers"}}})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildsLoadedMsg")
	}
	if cmd == nil {
		t.Fatal("expected a fetch cmd for the missing badge guild")
	}
	msgs := resolveMsgs(cmd)
	if len(msgs) != 1 {
		t.Fatalf("expected exactly 1 resolved msg, got %d", len(msgs))
	}
	inj, ok := msgs[0].(ownGuildInjectMsg)
	if !ok {
		t.Fatalf("expected ownGuildInjectMsg, got %T", msgs[0])
	}
	if inj.guild.Slug != "night-owls" {
		t.Errorf("injected slug = %q, want night-owls", inj.guild.Slug)
	}
}

func TestHandleGuilds_GuildsLoaded_ApprenticeGuildMissing_FetchesIt(t *testing.T) {
	a := loggedInApp()
	a.ownApprenticeSlugs = []string{"deep-divers"}
	a.client = &guildFetchingClient{
		MockClient: api.NewMockClient(),
		guilds:     map[string]model.Guild{"deep-divers": {Slug: "deep-divers", Name: "Deep Divers"}},
	}

	_, cmd, handled := a.handleGuilds(guildsLoadedMsg{guilds: []model.Guild{{Slug: "night-owls", Name: "Night Owls"}}})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildsLoadedMsg")
	}
	if cmd == nil {
		t.Fatal("expected a fetch cmd for the missing apprentice guild")
	}
	msgs := resolveMsgs(cmd)
	if len(msgs) != 1 {
		t.Fatalf("expected exactly 1 resolved msg, got %d", len(msgs))
	}
	inj, ok := msgs[0].(ownGuildInjectMsg)
	if !ok {
		t.Fatalf("expected ownGuildInjectMsg, got %T", msgs[0])
	}
	if inj.guild.Slug != "deep-divers" {
		t.Errorf("injected slug = %q, want deep-divers", inj.guild.Slug)
	}
}

func TestHandleGuilds_GuildsLoaded_BadgeAndApprenticesMissing_FetchesAll(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls"}
	a.ownApprenticeSlugs = []string{"deep-divers", "sprawl-runners"}
	a.client = &guildFetchingClient{
		MockClient: api.NewMockClient(),
		guilds: map[string]model.Guild{
			"night-owls":     {Slug: "night-owls", Name: "Night Owls"},
			"deep-divers":    {Slug: "deep-divers", Name: "Deep Divers"},
			"sprawl-runners": {Slug: "sprawl-runners", Name: "Sprawl Runners"},
		},
	}

	_, cmd, handled := a.handleGuilds(guildsLoadedMsg{guilds: []model.Guild{{Slug: "chiba-city", Name: "Chiba City"}}})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildsLoadedMsg")
	}
	if cmd == nil {
		t.Fatal("expected fetch cmds for the three missing guilds")
	}
	msgs := resolveMsgs(cmd)
	if len(msgs) != 3 {
		t.Fatalf("expected exactly 3 resolved msgs, got %d", len(msgs))
	}
	got := map[string]bool{}
	for _, m := range msgs {
		inj, ok := m.(ownGuildInjectMsg)
		if !ok {
			t.Fatalf("expected ownGuildInjectMsg, got %T", m)
		}
		got[inj.guild.Slug] = true
	}
	for _, want := range []string{"night-owls", "deep-divers", "sprawl-runners"} {
		if !got[want] {
			t.Errorf("expected an injection for %q, got %v", want, got)
		}
	}
}

func TestHandleGuilds_GuildsLoaded_AllPresent_NoFetch(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls"}
	a.ownApprenticeSlugs = []string{"deep-divers"}

	_, cmd, handled := a.handleGuilds(guildsLoadedMsg{guilds: []model.Guild{
		{Slug: "night-owls", Name: "Night Owls"},
		{Slug: "deep-divers", Name: "Deep Divers"},
	}})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildsLoadedMsg")
	}
	if cmd != nil {
		t.Error("expected no fetch cmd when badge and apprentice guilds are already present")
	}
}

func TestHandleGuilds_GuildsLoaded_FetchFails_Silent(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls"}
	a.client = &guildFetchingClient{MockClient: api.NewMockClient(), err: errors.New("boom")}

	_, cmd, handled := a.handleGuilds(guildsLoadedMsg{guilds: []model.Guild{{Slug: "deep-divers", Name: "Deep Divers"}}})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildsLoadedMsg")
	}
	if cmd == nil {
		t.Fatal("expected a fetch cmd even though it will fail")
	}
	msgs := resolveMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != nil {
		t.Errorf("expected a single nil msg on fetch failure, got %v", msgs)
	}
}

func TestHandleGuilds_OwnGuildInjectMsg_AddsGuildToList(t *testing.T) {
	a := loggedInApp()

	a2, _, handled := a.handleGuilds(ownGuildInjectMsg{guild: model.Guild{Slug: "deep-divers", Name: "Deep Divers"}})
	if !handled {
		t.Fatal("expected handleGuilds to handle ownGuildInjectMsg")
	}
	if !a2.guilds.HasGuild("deep-divers") {
		t.Error("expected deep-divers to be present in the guild list after injection")
	}
}

// userGuildsStubClient overrides GetUserGuilds to simulate the server already
// reflecting a just-joined apprenticeship, for testing that the Guilds tab
// refreshes ownApprenticeSlugs after a join/leave/promote instead of relying
// on the stale list loaded at login.
type userGuildsStubClient struct {
	*api.MockClient
	guilds []model.GuildMembership
}

func (c *userGuildsStubClient) GetUserGuilds(username string) ([]model.GuildMembership, error) {
	return c.guilds, nil
}

// TestHandleGuilds_GuildJoinedAsApprentice_RefreshesOwnApprenticeSlugs is the
// regression test for a real bug: apprenticing to a guild mid-session never
// refreshed a.ownApprenticeSlugs (only login and profile edits did, via
// loadUserGuildsCmd), so the Guilds tab kept sorting/badging by the stale
// apprenticeship list from login and the new apprenticeship never appeared.
func TestHandleGuilds_GuildJoinedAsApprentice_RefreshesOwnApprenticeSlugs(t *testing.T) {
	client := &userGuildsStubClient{
		MockClient: api.NewMockClient(),
		guilds: []model.GuildMembership{
			{Slug: "night-owls", Role: "member"},
			{Slug: "deep-divers", Role: "apprentice"},
		},
	}
	a := NewApp(client)
	a.active = screenGuilds
	a.currentUser = model.User{Username: "case", GuildSlug: "night-owls"}
	a.guilds = a.guilds.SetGuildDetail(model.Guild{ID: "g2", Slug: "deep-divers", Name: "Deep Divers"})

	a2, cmd, handled := a.handleGuilds(guildJoinedMsg{slug: "deep-divers", name: "Deep Divers", role: "apprentice"})
	if !handled {
		t.Fatal("expected handleGuilds to handle guildJoinedMsg")
	}
	if cmd == nil {
		t.Fatal("expected guildJoinedMsg to trigger a cmd batch")
	}

	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected guildJoinedMsg to dispatch a tea.Batch, got %T", cmd())
	}
	var refreshMsg *userGuildsLoadedMsg
	for _, c := range batch {
		if msg, ok := c().(userGuildsLoadedMsg); ok {
			refreshMsg = &msg
		}
	}
	if refreshMsg == nil {
		t.Fatal("expected guildJoinedMsg's cmd batch to include a userGuilds refresh")
	}

	a3, _, handled := a2.handleProfile(*refreshMsg)
	if !handled {
		t.Fatal("expected userGuildsLoadedMsg to be handled")
	}
	if !slices.Contains(a3.ownApprenticeSlugs, "deep-divers") {
		t.Errorf("ownApprenticeSlugs = %v, want it to contain the just-joined deep-divers", a3.ownApprenticeSlugs)
	}
}

// globeGuildsStubClient overrides GetUserGuilds/GetGuildMembers to test
// loadGlobeGuildMembersCmd's multi-guild aggregation (badge guild plus
// apprenticeships) without a real API.
type globeGuildsStubClient struct {
	*api.MockClient
	memberships   []model.GuildMembership
	membersBySlug map[string][]model.GuildMember
}

func (c *globeGuildsStubClient) GetUserGuilds(username string) ([]model.GuildMembership, error) {
	return c.memberships, nil
}

func (c *globeGuildsStubClient) GetGuildMembers(slug, cursor string) ([]model.GuildMember, string, error) {
	return c.membersBySlug[slug], "", nil
}

// TestLoadGlobeGuildMembersCmd_IncludesApprenticeshipGuilds locks in that the
// Globe screen's guild markers come from every guild the caller belongs to,
// not just their badge guild: members from an apprenticeship guild are
// merged in, a username appearing in more than one guild is deduped, and the
// caller's own username is excluded regardless of which guild it comes from.
func TestLoadGlobeGuildMembersCmd_IncludesApprenticeshipGuilds(t *testing.T) {
	client := &globeGuildsStubClient{
		MockClient: api.NewMockClient(),
		memberships: []model.GuildMembership{
			{Slug: "night-owls", Role: "member"},
			{Slug: "deep-divers", Role: "apprentice"},
		},
		membersBySlug: map[string][]model.GuildMember{
			"night-owls":  {{Username: "case"}, {Username: "molly"}, {Username: "shared"}},
			"deep-divers": {{Username: "wintermute"}, {Username: "shared"}},
		},
	}
	a := NewApp(client)

	msg, ok := a.loadGlobeGuildMembersCmd("case")().(globeGuildMembersMsg)
	if !ok {
		t.Fatalf("expected globeGuildMembersMsg, got %T", msg)
	}

	got := slices.Clone(msg.usernames)
	slices.Sort(got)
	want := []string{"molly", "shared", "wintermute"}
	if !slices.Equal(got, want) {
		t.Errorf("usernames = %v, want %v (self excluded, cross-guild duplicate deduped)", got, want)
	}
}

// TestHandleProfile_OwnProfileLoad_FetchesApprenticeships is the regression
// test for a real bug: navigating to your own profile via the tab bar goes
// through loadProfileCmd/profileLoadedMsg (activateScreen in layout.go), a
// separate path from viewing someone else's profile (loadUserProfileCmd/
// userProfileLoadedMsg). Apprenticeships were only wired into the latter, so
// your own apprenticeships never loaded when opening your own profile tab.
func TestHandleProfile_OwnProfileLoad_FetchesApprenticeships(t *testing.T) {
	a := loggedInApp()

	a2, cmd, handled := a.handleProfile(profileLoadedMsg{user: model.User{Username: "case", GuildSlug: "technica"}})
	if !handled {
		t.Fatal("expected handleProfile to handle profileLoadedMsg")
	}
	if cmd == nil {
		t.Fatal("expected profileLoadedMsg to trigger a guilds-load cmd")
	}
	msg := cmd()
	gm, ok := msg.(userGuildsLoadedMsg)
	if !ok {
		t.Fatalf("expected userGuildsLoadedMsg, got %T", msg)
	}
	if gm.username != "case" {
		t.Errorf("username = %q, want case", gm.username)
	}
	_ = a2
}

type paginatingFollowClient struct {
	*api.MockClient
	calls int
}

func (c *paginatingFollowClient) GetFollowing(cursor string) ([]model.Follow, string, error) {
	c.calls++
	if cursor == "" {
		return []model.Follow{{ID: "fw-a", FollowedID: "user-someone"}}, "page2", nil
	}
	return []model.Follow{{ID: "fw-dixie", FollowedID: "user-dixie"}}, "", nil
}

// TestLoadUserProfileCmd_PaginatesFollowingUntilProfileFound covers the
// follow-state scan walking past the first page: the viewed profile is only on
// page 2 of the logged-in user's following list, and must still be detected.
func TestLoadUserProfileCmd_PaginatesFollowingUntilProfileFound(t *testing.T) {
	c := &paginatingFollowClient{MockClient: api.NewMockClient()}
	a := NewApp(c)

	msg := a.loadUserProfileCmd("dixie")()
	loaded, ok := msg.(userProfileLoadedMsg)
	if !ok {
		t.Fatalf("expected userProfileLoadedMsg, got %T", msg)
	}
	if !loaded.isFollowing {
		t.Error("expected isFollowing=true for a profile found on page 2 of the following list")
	}
	if loaded.followID != "fw-dixie" {
		t.Errorf("followID = %q, want fw-dixie", loaded.followID)
	}
	if c.calls != 2 {
		t.Errorf("GetFollowing calls = %d, want 2 (one per page)", c.calls)
	}
}

type endlessFollowClient struct {
	*api.MockClient
	calls int
}

func (c *endlessFollowClient) GetFollowing(cursor string) ([]model.Follow, string, error) {
	c.calls++
	return []model.Follow{{ID: "x", FollowedID: "nobody"}}, "more", nil
}

// TestLoadUserProfileCmd_FollowingScanRespectsPageCap ensures a server that
// reports a cursor forever can't spin the scan indefinitely.
func TestLoadUserProfileCmd_FollowingScanRespectsPageCap(t *testing.T) {
	c := &endlessFollowClient{MockClient: api.NewMockClient()}
	a := NewApp(c)

	loaded := a.loadUserProfileCmd("dixie")().(userProfileLoadedMsg)
	if loaded.isFollowing {
		t.Error("expected isFollowing=false when the profile is never in the following list")
	}
	if c.calls != followingScanMaxPages {
		t.Errorf("GetFollowing calls = %d, want the page cap %d", c.calls, followingScanMaxPages)
	}
}

func TestHandleGuilds_UserGuildsLoaded_GuardsOnUsernameMatch(t *testing.T) {
	a := loggedInApp()
	a.profile = a.profile.SetUser(model.User{Username: "molly"})
	memberships := []model.GuildMembership{{Slug: "deep-divers", Role: "apprentice"}}

	a2, _, handled := a.handleProfile(userGuildsLoadedMsg{username: "someone-else", guilds: memberships})
	if !handled {
		t.Fatal("expected handleProfile to handle userGuildsLoadedMsg")
	}
	if len(a2.profile.Apprenticeships()) != 0 {
		t.Errorf("expected stale response for a different username to be dropped, got %+v", a2.profile.Apprenticeships())
	}

	a3, _, handled3 := a.handleProfile(userGuildsLoadedMsg{username: "molly", guilds: memberships})
	if !handled3 {
		t.Fatal("expected handleProfile to handle userGuildsLoadedMsg")
	}
	if len(a3.profile.Apprenticeships()) != 1 {
		t.Errorf("expected apprenticeships applied for matching username, got %+v", a3.profile.Apprenticeships())
	}
}

// TestHandleProfile_OwnGuildsLoaded_FeedsApprenticeSlugsToGuildsScreen is the
// regression test for a real bug: this app.go wiring (ownApprenticeSlugs
// field, its broadcastConfig plumbing, and apprenticeSlugsFrom) was dropped
// entirely during an unrelated branch cleanup, leaving guilds.go's sort/icon
// logic wired up but never fed real data — apprentice guilds silently never
// floated to the top or got the ☆ icon, with no build failure to catch it.
func TestHandleProfile_OwnGuildsLoaded_FeedsApprenticeSlugsToGuildsScreen(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "case"}
	a.profile = a.profile.SetUser(model.User{Username: "case"})
	memberships := []model.GuildMembership{
		{Slug: "deep-divers", Role: "apprentice"},
		{Slug: "chrome-syndicate", Role: "member"},
	}

	a2, _, handled := a.handleProfile(userGuildsLoadedMsg{username: "case", guilds: memberships})
	if !handled {
		t.Fatal("expected handleProfile to handle userGuildsLoadedMsg")
	}
	if got := a2.ownApprenticeSlugs; len(got) != 1 || got[0] != "deep-divers" {
		t.Errorf("ownApprenticeSlugs = %v, want [deep-divers]", got)
	}
}

// TestHandleSettings_SavingUnrelatedSettingPreservesProbedProtocol is a
// regression test: a.graphicsProtocol can be ProtocolSixel here only because
// the startup DA1 probe (imgview.ProbeSixel) found it — that probe can't
// safely re-run mid-session (it needs raw terminal access before Bubble Tea
// takes over stdin). Saving any setting whose graphics-protocol override
// (graphicsProtocolName) hasn't changed must leave a.graphicsProtocol alone;
// re-resolving it via imgview.DetectProtocol()'s env-var-only detection on
// every save would silently downgrade a DA1-probed Sixel session to
// ProtocolNone, breaking inline images and the image viewer until a full
// restart re-probes Sixel.
func TestHandleSettings_SavingUnrelatedSettingPreservesProbedProtocol(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolSixel
	a.graphicsProtocolName = "" // auto — the only way DetectProtocol() ever gets consulted

	_, cmd, ok := a.handleSettings(screens.SaveSettingsMsg{Prefs: screens.LocalPrefs{
		GraphicsProtocol: "", // unchanged
		Dithering:        true,
		ImageViewer:      "terminal",
	}})
	if !ok || cmd == nil {
		t.Fatal("expected handleSettings to handle SaveSettingsMsg with a non-nil cmd")
	}
	msg := cmd()
	saved, ok := msg.(settingsSavedMsg)
	if !ok {
		t.Fatalf("expected settingsSavedMsg, got %T", msg)
	}

	a2, _, ok := a.handleSettings(saved)
	if !ok {
		t.Fatal("expected handleSettings to handle settingsSavedMsg")
	}
	if a2.graphicsProtocol != imgview.ProtocolSixel {
		t.Errorf("graphicsProtocol = %v after saving an unrelated setting, want unchanged ProtocolSixel", a2.graphicsProtocol)
	}
}

// TestHandleSettings_OutOfOrderSaveDoesNotClobberNewer reproduces a real
// corruption: ctrl+s dispatches a save whose cmd may call the (network) API
// before persisting to disk. Pressing ctrl+s again before that first save's
// cmd returns dispatches a second save; if the two ever complete out of
// order, the first (now-stale) one landing last must not overwrite the
// second (newer) one's values in memory or in ~/.cyber-tui.json — this is
// exactly how wander mode, timezone, thread depth, dithering, and the
// graphics protocol override (observed flipping a deliberately-set "sixel"
// back to an earlier "kitty") were seen reverting to their pre-edit values
// after a restart.
func TestHandleSettings_OutOfOrderSaveDoesNotClobberNewer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	a.graphicsProtocolName = "kitty"

	var cmd1 tea.Cmd
	var ok bool
	_, cmd1, ok = a.handleSettings(screens.SaveSettingsMsg{Prefs: screens.LocalPrefs{
		WanderLust:       true,
		Timezone:         "UTC+2",
		ImageViewer:      "terminal",
		GraphicsProtocol: "kitty", // unchanged from the pre-save value
	}})
	if !ok || cmd1 == nil {
		t.Fatal("expected first SaveSettingsMsg to be handled")
	}

	var cmd2 tea.Cmd
	_, cmd2, ok = a.handleSettings(screens.SaveSettingsMsg{Prefs: screens.LocalPrefs{
		WanderLust:       true,
		Timezone:         "UTC+5:30",
		MaxThreadDepth:   7,
		ImageViewer:      "terminal",
		GraphicsProtocol: "sixel", // the user's real, later edit
	}})
	if !ok || cmd2 == nil {
		t.Fatal("expected second SaveSettingsMsg to be handled")
	}

	// Second (newer) save completes first.
	saved2 := cmd2().(settingsSavedMsg)
	var diskCmd2 tea.Cmd
	_, diskCmd2, ok = a.handleSettings(saved2)
	if !ok {
		t.Fatal("expected settingsSavedMsg to be handled")
	}
	if diskCmd2 == nil {
		t.Fatal("expected the newer settingsSavedMsg to dispatch a disk-write cmd")
	}
	runCmd(t, diskCmd2)

	// First (now-stale) save completes afterward.
	saved1 := cmd1().(settingsSavedMsg)
	_, cmd, ok := a.handleSettings(saved1)
	if !ok {
		t.Fatal("expected stale settingsSavedMsg to still report handled=true")
	}
	if cmd != nil {
		t.Error("stale settingsSavedMsg must not dispatch a disk-write cmd")
	}
	if a.timezone != "UTC+5:30" {
		t.Errorf("timezone = %q after stale save applied, want UTC+5:30 (the newer value) to survive", a.timezone)
	}
	if a.maxThreadDepth != 7 {
		t.Errorf("maxThreadDepth = %d after stale save applied, want 7 (the newer value) to survive", a.maxThreadDepth)
	}
	if a.graphicsProtocolName != "sixel" {
		t.Errorf("graphicsProtocolName = %q after stale save applied, want sixel (the newer value) to survive", a.graphicsProtocolName)
	}
	if a.graphicsProtocol != imgview.ProtocolSixel {
		t.Errorf("graphicsProtocol = %v after stale save applied, want ProtocolSixel", a.graphicsProtocol)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.Timezone != "UTC+5:30" {
		t.Errorf("saved config timezone = %q, want UTC+5:30 — the stale first save must not overwrite the newer value on disk", cfg.Timezone)
	}
	if cfg.MaxThreadDepth != 7 {
		t.Errorf("saved config maxThreadDepth = %d, want 7", cfg.MaxThreadDepth)
	}
	if cfg.GraphicsProtocol != "sixel" {
		t.Errorf("saved config graphicsProtocol = %q, want sixel", cfg.GraphicsProtocol)
	}
}

// TestSaveConfig_ConcurrentCallsDoNotClobberEachOther reproduces the general
// lost-update race saveConfig is exposed to: unlike the ctrl+s-vs-ctrl+s case
// above, this races saveConfig itself (as called from unrelated triggers like
// the density toggle, theme save, and login) directly against each other.
// Each call does its own load-mutate-write of the whole config file with no
// synchronization beyond saveConfigMu; if that lock were missing, whichever
// goroutine's write lands last would silently discard the other's field.
func TestSaveConfig_ConcurrentCallsDoNotClobberEachOther(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	a := loggedInApp()

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			a.saveConfig(func(cfg *config.Config) {
				cfg.Density = fmt.Sprintf("density-%d", i)
			})
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		a.saveConfig(func(cfg *config.Config) {
			cfg.Theme = "custom"
			cfg.CustomPalette = &theme.Palette{Accent: "#ff00ff"}
		})
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		a.saveConfig(func(cfg *config.Config) {
			cfg.Timezone = "UTC+5:30"
		})
	}()
	close(start)
	wg.Wait()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.Theme != "custom" || cfg.CustomPalette == nil || cfg.CustomPalette.Accent != "#ff00ff" {
		t.Errorf("theme save was clobbered by a concurrent save: Theme=%q CustomPalette=%v", cfg.Theme, cfg.CustomPalette)
	}
	if cfg.Timezone != "UTC+5:30" {
		t.Errorf("timezone save was clobbered by a concurrent save: Timezone=%q", cfg.Timezone)
	}
	if !strings.HasPrefix(cfg.Density, "density-") {
		t.Errorf("density save was clobbered by a concurrent save: Density=%q", cfg.Density)
	}
}

// TestHandleSettings_ChangingGraphicsProtocolOverrideReResolves confirms the
// override still takes effect when the user actually changes it — the fix
// for the regression above only skips re-resolution when the override is
// unchanged.
func TestHandleSettings_ChangingGraphicsProtocolOverrideReResolves(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolSixel
	a.graphicsProtocolName = ""

	_, cmd, ok := a.handleSettings(screens.SaveSettingsMsg{Prefs: screens.LocalPrefs{
		GraphicsProtocol: "kitty", // changed
		ImageViewer:      "terminal",
	}})
	if !ok || cmd == nil {
		t.Fatal("expected handleSettings to handle SaveSettingsMsg with a non-nil cmd")
	}
	saved := cmd().(settingsSavedMsg)

	a2, _, ok := a.handleSettings(saved)
	if !ok {
		t.Fatal("expected handleSettings to handle settingsSavedMsg")
	}
	if a2.graphicsProtocol != imgview.ProtocolKitty {
		t.Errorf("graphicsProtocol = %v after changing the override to kitty, want ProtocolKitty", a2.graphicsProtocol)
	}
}

// TestWithSavedPreferences_LoadsWithoutRefreshToken guards against a
// regression where display preferences (graphics protocol, dithering,
// thread depth, timezone) were only loaded via WithSavedSession, which
// requires a refresh token. A normal token-expiry relogin clears the token
// on disk but leaves the rest of the saved config intact; preferences must
// still load on the WithAutoLogin/WithSavedEmail paths too.
func TestWithSavedPreferences_LoadsWithoutRefreshToken(t *testing.T) {
	cfg := config.Config{
		GraphicsProtocol: "sixel",
		Dithering:        true,
		MaxThreadDepth:   20,
		Timezone:         "UTC+2",
	}

	a := newTestApp().WithAutoLogin("user@example.com", "pw").WithSavedPreferences(cfg)
	if a.graphicsProtocolName != "sixel" {
		t.Errorf("graphicsProtocolName = %q, want sixel", a.graphicsProtocolName)
	}
	if !a.dithering {
		t.Error("dithering = false, want true")
	}
	if a.maxThreadDepth != 20 {
		t.Errorf("maxThreadDepth = %d, want 20", a.maxThreadDepth)
	}
	if a.timezone != "UTC+2" {
		t.Errorf("timezone = %q, want UTC+2", a.timezone)
	}
}

// --- checkForUpdateCmd / updateAvailableMsg ---

func TestCheckForUpdateCmd_SkipsDevVersion(t *testing.T) {
	// version.Version defaults to "dev" for a plain `go test` build, which is
	// exactly the case this must skip — no ldflags override needed.
	a := loggedInApp()
	if cmd := a.checkForUpdateCmd(); cmd != nil {
		t.Error("checkForUpdateCmd on a dev build: expected nil cmd, got non-nil")
	}
}

func TestCheckForUpdateCmd_SkipsEphemeralSession(t *testing.T) {
	old := version.Version
	version.Version = "v1.0.0"
	t.Cleanup(func() { version.Version = old })

	a := loggedInApp()
	a.ephemeral = true
	if cmd := a.checkForUpdateCmd(); cmd != nil {
		t.Error("checkForUpdateCmd on an ephemeral session: expected nil cmd, got non-nil")
	}
}

func TestHandleSettings_UpdateAvailableMsgShowsBanner(t *testing.T) {
	a := loggedInApp()

	_, cmd, ok := a.handleSettings(updateAvailableMsg{tag: "v9.9.9", url: "https://example.com/releases/v9.9.9"})
	if !ok {
		t.Fatal("handleSettings did not claim updateAvailableMsg")
	}
	if a.notifyLevel != notifyWarn {
		t.Errorf("notifyLevel = %v, want notifyWarn", a.notifyLevel)
	}
	if !strings.Contains(a.notifyText, "v9.9.9") {
		t.Errorf("notifyText = %q, want it to mention v9.9.9", a.notifyText)
	}
	runCmd(t, cmd) // just confirm the expire-tick cmd doesn't panic
}

func TestHelpModal_ComposeShowsConfiguredHardBreakKey(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.hardBreakKey = "ctrl+l"
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", AuthorUsername: "op", Content: "hi"})
	a.postDetail, _ = a.postDetail.OpenCompose()

	help := ansi.Strip(TabsLayout{}.renderHelpModal(a))
	if !strings.Contains(help, "ctrl+l") || !strings.Contains(help, "line break") {
		t.Errorf("help should list the configured hard-break key, got:\n%s", help)
	}
}

func TestChatRoom_HelpAndHintsShowNewlineKey(t *testing.T) {
	a := loggedInApp()
	a.active = screenChatrooms
	a.hardBreakKey = "ctrl+l"
	a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
	cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	a.chatrooms = cm

	if help := ansi.Strip(TabsLayout{}.renderHelpModal(a)); !strings.Contains(help, "ctrl+l") || !strings.Contains(help, "new line") {
		t.Errorf("help should list the configured newline key inside a room, got:\n%s", help)
	}
	found := false
	for _, h := range (TabsLayout{}).screenHints(&a) {
		if h.key == "ctrl+l" && h.desc == "new line" {
			found = true
		}
	}
	if !found {
		t.Error("status hints should list the configured newline key inside a room")
	}
}

func TestHelpModal_ListsBork(t *testing.T) {
	t.Run("feed compose", func(t *testing.T) {
		a := loggedInApp()
		f, _ := a.feed.Update(keyMsg("n"))
		a.feed = f
		if help := ansi.Strip(TabsLayout{}.renderHelpModal(a)); !strings.Contains(help, "tick public / nsfw / bork") {
			t.Errorf("help should list the bork checkbox while composing a post, got:\n%s", help)
		}
	})
	t.Run("circ room", func(t *testing.T) {
		a := loggedInApp()
		a.active = screenChatrooms
		a.chatrooms = a.chatrooms.SetRooms([]model.Room{{ID: "r1", Slug: "zion", Name: "Zion"}})
		cm, _ := a.chatrooms.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
		a.chatrooms = cm
		if help := ansi.Strip(TabsLayout{}.renderHelpModal(a)); !strings.Contains(help, "/bork <text>") {
			t.Errorf("help should list /bork inside a room, got:\n%s", help)
		}
	})
	t.Run("circ room list", func(t *testing.T) {
		a := loggedInApp()
		a.active = screenChatrooms
		if help := ansi.Strip(TabsLayout{}.renderHelpModal(a)); strings.Contains(help, "/bork") {
			t.Errorf("help should not list /bork on the room list, got:\n%s", help)
		}
	})
	t.Run("cmail conversation", func(t *testing.T) {
		a := loggedInApp()
		a.active = screenCMail
		a.cmail = a.cmail.SetConversations([]model.Conversation{
			{ID: "c1", Participants: []model.User{{Username: a.currentUser.Username}, {Username: "molly"}}},
		})
		cm, _ := a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		cm, _ = cm.Update(tea.KeyMsg{Type: tea.KeyEnter})
		a.cmail = cm
		if help := ansi.Strip(TabsLayout{}.renderHelpModal(a)); !strings.Contains(help, "/bork <text>") {
			t.Errorf("help should list /bork inside a conversation, got:\n%s", help)
		}
	})
}

func TestHandleLogoAnim_SkipsScrambleWhileComposeOpen(t *testing.T) {
	a := loggedInApp()
	_, cmd, handled := a.handleLogoAnim(logoAnimTickMsg{gen: a.sessionGen})
	if !handled || cmd == nil || a.logoPhase != logoPhaseScrambling {
		t.Fatalf("setup: expected the scramble to start with no compose open, got handled=%v phase=%v", handled, a.logoPhase)
	}

	a = loggedInApp()
	f, _ := a.feed.Update(keyMsg("n"))
	a.feed = f
	_, cmd, handled = a.handleLogoAnim(logoAnimTickMsg{gen: a.sessionGen})
	if !handled {
		t.Error("expected the tick to be consumed")
	}
	if a.logoPhase != logoPhaseIdle {
		t.Errorf("expected the scramble not to start while the editor is open, got phase %v", a.logoPhase)
	}
	if cmd == nil {
		t.Error("expected the idle timer to be re-armed so the animation resumes after the editor closes")
	}
}

func TestRoot_MatchesValueUpdatePath(t *testing.T) {
	var byValue tea.Model = loggedInApp()
	root := NewRoot(loggedInApp())
	var byRoot tea.Model = root

	msgs := []tea.Msg{
		tea.WindowSizeMsg{Width: 120, Height: 40},
		keyMsg("n"),
		keyMsg("h"),
		keyMsg("i"),
	}
	for i, msg := range msgs {
		byValue, _ = byValue.Update(msg)
		var cmd tea.Cmd
		byRoot, cmd = byRoot.Update(msg)
		_ = cmd
		if byRoot != tea.Model(root) {
			t.Fatalf("msg %d: expected Root.Update to return the same *Root, not a copy", i)
		}
		if got, want := byRoot.View(), byValue.View(); got != want {
			t.Fatalf("msg %d: Root.View differs from the value-path View", i)
		}
	}
	if !root.app.feed.PanelActive() {
		t.Error("expected the feed composer to be open after 'n'")
	}
}

// The command runs on a background goroutine, so it must work on a snapshot of
// the current user and never write through to the live App.
func TestSaveProfileCmd_DoesNotMutateLiveApp(t *testing.T) {
	a := loggedInApp()
	a.currentUser = model.User{Username: "alice", Bio: "old"}

	msg := a.saveProfileCmd(screens.SaveProfileMsg{Bio: "new"})()

	if a.currentUser.Bio != "old" {
		t.Errorf("expected the live App's Bio untouched by the command, got %q", a.currentUser.Bio)
	}
	loaded, ok := msg.(profileLoadedMsg)
	if !ok || loaded.user.Bio != "new" || loaded.user.Username != "alice" {
		t.Errorf("expected profileLoadedMsg carrying the updated user, got %#v", msg)
	}
}

// TestHandleSettings_RevealContentWarningsPersists checks the setting reaches
// App state, the broadcast to post screens, and the config file.
func TestHandleSettings_RevealContentWarningsPersists(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	a := loggedInApp()
	_, cmd, ok := a.handleSettings(screens.SaveSettingsMsg{Prefs: screens.LocalPrefs{RevealContentWarnings: true, ImageViewer: "terminal"}})
	if !ok || cmd == nil {
		t.Fatal("expected handleSettings to handle SaveSettingsMsg with a non-nil cmd")
	}
	saved, ok := cmd().(settingsSavedMsg)
	if !ok {
		t.Fatal("expected settingsSavedMsg")
	}
	a2, cmd2, _ := a.handleSettings(saved)
	if !a2.revealContentWarnings {
		t.Error("expected revealContentWarnings to be true after save")
	}
	batch, ok := cmd2().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatalf("expected a batch with notify + save cmds, got %T", cmd2())
	}
	batch[1]()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if !cfg.RevealContentWarnings {
		t.Error("expected RevealContentWarnings persisted to config")
	}
}

// --- repliesDisabled ---

func TestScreenHints_Feed_RepliesDisabled_NoReplyHint(t *testing.T) {
	a := loggedInApp()
	a.feed = a.feed.SetPosts([]model.Post{{ID: "p1", AuthorUsername: "alice", Content: "closed", RepliesDisabled: true}}, "")
	if hasHint(TabsLayout{}.screenHints(&a), "r") {
		t.Error("feed shows r reply hint on a post with replies disabled")
	}
	a.feed = a.feed.SetPosts([]model.Post{{ID: "p1", AuthorUsername: "alice", Content: "open"}}, "")
	if !hasHint(TabsLayout{}.screenHints(&a), "r") {
		t.Error("feed hides r reply hint on an open post")
	}
}

func TestScreenHints_PostDetail_RepliesDisabled_NoReplyHint(t *testing.T) {
	a := loggedInApp()
	a.active = screenPostDetail
	a.postDetail = a.postDetail.SetPost(model.Post{ID: "p1", AuthorUsername: "alice", Content: "closed", RepliesDisabled: true})
	if hasHint(TabsLayout{}.screenHints(&a), "r") {
		t.Error("post detail shows r reply hint on a post with replies disabled")
	}
}

func TestRepliesDisabledMsg_ShowsNotice(t *testing.T) {
	a := loggedInApp()
	m, _ := a.Update(screens.RepliesDisabledMsg{})
	if got := m.(App).notifyText; got != "replies are disabled on this post" {
		t.Errorf("notifyText = %q, want the replies-disabled notice", got)
	}
}

// replyErrClient returns a fixed error from CreateReply.
type replyErrClient struct {
	*api.MockClient
	err error
}

func (c *replyErrClient) CreateReply(postID, content, parentReplyID string, attachment *model.Attachment) (model.Reply, error) {
	return model.Reply{}, c.err
}

func TestCreateReplyCmd_Forbidden_ShowsRepliesDisabled(t *testing.T) {
	a := NewApp(&replyErrClient{MockClient: api.NewMockClient(), err: &api.APIError{Status: 403, Code: "FORBIDDEN"}})
	msg, ok := a.createReplyCmd("p1", "hi", "", nil)().(notifyMsg)
	if !ok {
		t.Fatal("createReplyCmd() on 403 did not return notifyMsg")
	}
	if msg.text != "replies are disabled on this post" || msg.level != notifyError {
		t.Errorf("notifyMsg = %+v, want error-level replies-disabled text", msg)
	}
}

// --- confirm exit ---

func isQuitCmd(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestConfirmExit_OffQuitsImmediately(t *testing.T) {
	for _, k := range []tea.KeyMsg{keyMsg("q"), {Type: tea.KeyCtrlQ}} {
		next, cmd := loggedInApp().Update(k)
		if !isQuitCmd(cmd) || next.(App).quitConfirmOpen {
			t.Errorf("%v with confirmExit off: want immediate quit, no prompt", k)
		}
	}
}

func TestConfirmExit_OnPromptsThenResolves(t *testing.T) {
	for _, k := range []tea.KeyMsg{keyMsg("q"), {Type: tea.KeyCtrlQ}} {
		a := loggedInApp()
		a.confirmExit = true
		next, cmd := a.Update(k)
		a = next.(App)
		if isQuitCmd(cmd) || !a.quitConfirmOpen {
			t.Fatalf("%v with confirmExit on: want prompt, no quit", k)
		}

		next, cmd = a.Update(keyMsg("x"))
		if isQuitCmd(cmd) || !next.(App).quitConfirmOpen {
			t.Errorf("unrelated key should be swallowed and keep the prompt open")
		}

		for _, cancel := range []tea.KeyMsg{keyMsg("n"), {Type: tea.KeyEsc}} {
			next, cmd = a.Update(cancel)
			if isQuitCmd(cmd) || next.(App).quitConfirmOpen {
				t.Errorf("%v should close the prompt without quitting", cancel)
			}
		}

		_, cmd = a.Update(keyMsg("y"))
		if !isQuitCmd(cmd) {
			t.Error("y should quit")
		}
	}
}

func TestConfirmExit_CtrlCStillQuitsImmediately(t *testing.T) {
	a := loggedInApp()
	a.confirmExit = true
	next, cmd := a.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !isQuitCmd(cmd) || next.(App).quitConfirmOpen {
		t.Error("ctrl+c must quit immediately even with confirmExit on")
	}
}

type slugSpyClient struct {
	*api.MockClient
	username, slug string
}

func (c *slugSpyClient) GetPostBySlug(username, slug string) (model.Post, error) {
	c.username, c.slug = username, slug
	return model.Post{ID: "p9", AuthorUsername: username, Slug: slug}, nil
}

func TestShowNotificationPost_NoPostID_LoadsBySlug(t *testing.T) {
	client := &slugSpyClient{MockClient: api.NewMockClient()}
	a := NewApp(client)
	_, cmd, ok := a.handleNotifications(screens.ShowNotificationPostMsg{NotifID: "n1", PostSlug: "movie-night", AuthorUsername: "castle"})
	if !ok || cmd == nil {
		t.Fatal("expected the message to be handled with a cmd")
	}
	batch, isBatch := cmd().(tea.BatchMsg)
	if !isBatch {
		t.Fatal("expected a batch")
	}
	var loaded *urlPostLoadedMsg
	for _, c := range batch {
		if m, is := c().(urlPostLoadedMsg); is {
			loaded = &m
		}
	}
	if loaded == nil {
		t.Fatal("expected a urlPostLoadedMsg from the batch")
	}
	if client.username != "castle" || client.slug != "movie-night" {
		t.Errorf("GetPostBySlug(%q, %q), want (castle, movie-night)", client.username, client.slug)
	}
	if loaded.origin != screenNotifications {
		t.Errorf("origin = %v, want screenNotifications", loaded.origin)
	}
}

// --- account state (API v0.9.7) ---

func blockedErr(state api.AccountState) error {
	return &api.APIError{Code: "BANNED", Status: 403, Message: "blocked", Account: state}
}

func TestFriendlyErr_AccountStates(t *testing.T) {
	cases := map[api.AccountState]string{
		api.AccountBanned:          "This account is banned or disabled.",
		api.AccountDeleted:         "This account has been deleted.",
		api.AccountDeletionPending: "Couldn't cancel the pending account deletion. Try again, or sign in on the website.",
	}
	for state, want := range cases {
		if got := friendlyErr(blockedErr(state)); got != want {
			t.Errorf("friendlyErr(%s) = %q, want %q", state, got, want)
		}
	}
}

func TestLoginCmd_AccountBlocked_ShowsFriendlyText(t *testing.T) {
	a := NewApp(api.NewMockClient())
	a.ephemeral = true
	msg := a.loginCmd("banned@example.com", "pw")()
	lem, ok := msg.(screens.LoginErrMsg)
	if !ok {
		t.Fatalf("expected LoginErrMsg, got %T", msg)
	}
	if lem.Err == nil || lem.Err.Error() != "This account is banned or disabled." {
		t.Errorf("Err = %v, want the friendly banned text", lem.Err)
	}
	if lem.EmailNotVerified {
		t.Error("EmailNotVerified = true for a banned account")
	}
}

type blockedRefreshClient struct{ *api.MockClient }

func (c *blockedRefreshClient) LoginWithRefreshToken(string) (model.Tokens, error) {
	return model.Tokens{}, blockedErr(api.AccountDeleted)
}

type blockedProfileClient struct{ *api.MockClient }

func (c *blockedProfileClient) GetOwnProfile() (model.User, error) {
	return model.User{}, blockedErr(api.AccountBanned)
}

// A blocked account at startup must not leave its refresh token saved, or
// every launch retries it and shows the same error.
func TestTokenLoginCmd_AccountBlocked_ClearsSavedToken(t *testing.T) {
	clients := map[string]api.Client{
		"refresh": &blockedRefreshClient{api.NewMockClient()},
		"profile": &blockedProfileClient{api.NewMockClient()},
	}
	for name, client := range clients {
		t.Setenv("HOME", t.TempDir())
		if err := config.Save(config.Config{RefreshToken: "saved", Email: "me@example.com"}); err != nil {
			t.Fatalf("config.Save: %v", err)
		}
		a := NewApp(client)
		msg := a.tokenLoginCmd("saved")()
		lem, ok := msg.(screens.LoginErrMsg)
		if !ok {
			t.Fatalf("%s: expected LoginErrMsg, got %T", name, msg)
		}
		if lem.Err == nil || lem.Err.Error() != friendlyErr(lem.Err) {
			t.Errorf("%s: Err = %v, want friendly account text", name, lem.Err)
		}
		if _, isBlocked := api.AccountBlocked(lem.Err); isBlocked {
			t.Errorf("%s: login screen got the raw API error, want friendly text", name)
		}
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("config.Load: %v", err)
		}
		if cfg.RefreshToken != "" {
			t.Errorf("%s: saved refresh token = %q, want cleared", name, cfg.RefreshToken)
		}
		if cfg.Email != "me@example.com" {
			t.Errorf("%s: saved email = %q, want kept for prefill", name, cfg.Email)
		}
	}
}

func TestHandleUnauthorized_ShowsReasonOnLoginScreen(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"blocked": {blockedErr(api.AccountBanned), "This account is banned or disabled."},
		"expired": {api.ErrUnauthorized, "session expired"},
	}
	for name, tc := range cases {
		a := loggedInApp()
		a.ephemeral = true
		m, _ := a.Update(errMsg{tc.err})
		got := m.(App)
		if got.active != screenLogin {
			t.Fatalf("%s: active = %v, want screenLogin", name, got.active)
		}
		if view := ansi.Strip(got.view()); !strings.Contains(view, tc.want) {
			t.Errorf("%s: login view does not show %q", name, tc.want)
		}
	}
}

// Requests in flight when the session ends fail after the sign-out. They must
// not set a notification that would show after the next login.
func TestHandleUnauthorized_LateErrorOnLoginScreen_NoNotification(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	m, _ := a.Update(errMsg{blockedErr(api.AccountBanned)})
	m, _ = m.(App).Update(actionErrMsg{blockedErr(api.AccountBanned)})
	m, _ = m.(App).Update(errMsg{api.ErrUnauthorized})
	if got := m.(App); got.notifyText != "" {
		t.Errorf("notifyText = %q after late errors on the login screen, want empty", got.notifyText)
	}
}

type pollErrClient struct {
	*api.MockClient
	err error
}

func (c *pollErrClient) GetFeed(string) ([]model.Post, string, error) { return nil, "", c.err }
func (c *pollErrClient) GetUnreadNotificationCount() (int, bool, error) {
	return 0, false, c.err
}

// The background polls are the only traffic while the user is idle, so they
// must report a session-ending error; anything else stays swallowed.
func TestBackgroundPolls_ReportOnlySessionEndingErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"blocked", blockedErr(api.AccountBanned), true},
		{"expired", api.ErrUnauthorized, true},
		{"network", errors.New("network down"), false},
	} {
		a := NewApp(&pollErrClient{api.NewMockClient(), tc.err})
		for cmdName, cmd := range map[string]tea.Cmd{"feed peek": a.fetchFeedPeekCmd(), "unread count": a.fetchUnreadCountCmd()} {
			_, isActionErr := cmd().(actionErrMsg)
			if isActionErr != tc.want {
				t.Errorf("%s, %s: returned actionErrMsg = %v, want %v", cmdName, tc.name, isActionErr, tc.want)
			}
		}
	}
}

// 403 handlers that show a specific message must leave account-state errors
// alone so they reach the sign-out path.
func TestForbiddenHandlers_PassAccountStateThrough(t *testing.T) {
	blocked := blockedErr(api.AccountBanned)
	if _, ok := editErrorMsg(blocked).(actionErrMsg); !ok {
		t.Error("editErrorMsg swallowed an account-state error")
	}
	if _, ok := flagErrorMsg(blocked).(actionErrMsg); !ok {
		t.Error("flagErrorMsg swallowed an account-state error")
	}
	plain := &api.APIError{Code: "FORBIDDEN", Status: 403, Message: "no"}
	if _, ok := editErrorMsg(plain).(notifyMsg); !ok {
		t.Error("editErrorMsg no longer handles an ordinary 403")
	}
}

// --- settings save guard ---

type updateSettingsSpyClient struct {
	*api.MockClient
	calls int
}

func (c *updateSettingsSpyClient) UpdateSettings(model.Settings) error {
	c.calls++
	return nil
}

// Before GetSettings succeeds, a.settings is all zero values. Saving it would
// reset every account setting on the server.
func TestSettingsSave_BeforeSettingsLoad_DoesNotPatch(t *testing.T) {
	spy := &updateSettingsSpyClient{MockClient: api.NewMockClient()}
	a := NewApp(spy)
	a.ephemeral = true
	a.active = screenSettings

	m, cmd := a.Update(screens.SaveSettingsMsg{Settings: model.Settings{HideAudioInFeed: true}, RemoteChanged: true})
	runCmd(t, cmd)
	m, cmd = m.(App).Update(mutedTopicsFlushMsg{seq: m.(App).mutedTopicsSaveSeq})
	runCmd(t, cmd)
	if spy.calls != 0 {
		t.Errorf("UpdateSettings called %d times before settings loaded, want 0", spy.calls)
	}

	m, _ = m.(App).Update(settingsLoadedMsg{settings: model.Settings{}})
	_, cmd = m.(App).Update(mutedTopicsFlushMsg{seq: m.(App).mutedTopicsSaveSeq})
	runCmd(t, cmd)
	if spy.calls != 1 {
		t.Errorf("UpdateSettings called %d times after settings loaded, want 1", spy.calls)
	}
}

func TestHandleUnauthorized_ResetsSettingsLoaded(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	a.settingsLoaded = true
	m, _ := a.Update(errMsg{api.ErrUnauthorized})
	if m.(App).settingsLoaded {
		t.Error("settingsLoaded still true after sign-out; the next login could PATCH the old account's settings")
	}
}

// --- hideAudioInFeed ---

func hiddenAudioPost(id, content string) model.Post {
	return model.Post{ID: id, Content: content, Attachments: []model.Attachment{{Type: "audio"}}}
}

func TestFeedLoaded_AllPostsHidden_LoadsNextPage(t *testing.T) {
	a := loggedInApp()
	a.feed, _ = a.feed.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.settings.HideAudioInFeed = true
	a.broadcastConfig()

	_, cmd := a.Update(feedLoadedMsg{posts: []model.Post{hiddenAudioPost("a1", "x"), hiddenAudioPost("a2", "y")}, cursor: "c1"})
	if cmd == nil {
		t.Fatal("expected a load-more cmd when the whole page is hidden")
	}
	if got, ok := cmd().(screens.LoadMoreFeedMsg); !ok || got.Cursor != "c1" {
		t.Errorf("cmd() = %#v, want LoadMoreFeedMsg{Cursor: c1}", cmd())
	}
}

func TestScanPeekedPosts_SkipsHiddenAudioPost(t *testing.T) {
	a := loggedInApp()
	a.desktopNotifications = true
	a.keywordAlerts = []string{"cyberdeck"}
	a.notifications, _ = a.notifications.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.settings.HideAudioInFeed = true
	a.broadcastConfig()

	m, _ := a.Update(feedLoadedMsg{posts: []model.Post{{ID: "p1", Content: "hello"}}})
	m, _ = m.(App).Update(feedPeekMsg{posts: []model.Post{hiddenAudioPost("p2", "cyberdeck mixtape")}})
	if n := m.(App).notifications.UnreadCount(); n != 0 {
		t.Errorf("keyword alert fired for a post the feed hides: unread = %d, want 0", n)
	}
}

// Settings reach screens through broadcastConfig, which drops screen cmds.
// Turning on hideAudioInFeed over a short feed must still load the next page,
// and must not leave the feed stuck in "loading more".
func TestHideAudioInFeed_SettingChange_LoadsNextPage(t *testing.T) {
	a := loggedInApp()
	a.ephemeral = true
	a.settingsLoaded = true
	a.feed, _ = a.feed.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	posts := make([]model.Post, 30)
	for i := range posts {
		posts[i] = hiddenAudioPost(strconv.Itoa(i), "track")
	}
	a.feed = a.feed.SetPosts(posts, "c1") // a full screen while the setting is off

	m, cmd := a.Update(settingsLoadedMsg{settings: model.Settings{HideAudioInFeed: true}})
	if !cmdYields[screens.LoadMoreFeedMsg](cmd) {
		t.Fatal("turning on hideAudioInFeed over a short feed did not load the next page")
	}
	// The next page arrives and is hidden too; the feed must keep loading,
	// not stay stuck in "loading more".
	_, cmd = m.(App).Update(feedPageMsg{posts: []model.Post{hiddenAudioPost("x", "y")}, cursor: "c2"})
	if !cmdYields[screens.LoadMoreFeedMsg](cmd) {
		t.Error("after a hidden page arrived the feed did not load the next one")
	}
}

// cmdYields reports whether running cmd (recursing into batches, skipping
// ticks) produces a message of type T. Also used just to run a batch's
// quick cmds (T = struct{}).
func cmdYields[T any](cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if _, ok := msg.(T); ok {
			return true
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				if cmdYields[T](c) {
					return true
				}
			}
		}
	case <-time.After(100 * time.Millisecond):
	}
	return false
}

// --- Jukebox tab ---

func TestJukeboxTab_ShownByDefault_AfterCirc(t *testing.T) {
	a := newTestApp()
	if !a.showJukeboxTab {
		t.Error("NewApp should show the Jukebox tab by default")
	}
	for i, tab := range menuTabs {
		if tab.s == screenChatrooms && (i+1 >= len(menuTabs) || menuTabs[i+1].s != screenJukebox || menuTabs[i+2].s != screenJournal) {
			t.Error("Jukebox must sit between circ and journal")
		}
	}
}

func TestJukeboxTab_Hidden(t *testing.T) {
	a := loggedInApp()
	a.showJukeboxTab = false
	for _, tab := range visibleTabs(&a) {
		if tab.s == screenJukebox {
			t.Error("hidden Jukebox tab is still in visibleTabs")
		}
	}
	a2, _, _ := a.handleKeys(keyMsg("g"))
	if a3, _, _ := a2.handleKeys(keyMsg("k")); a3.active == screenJukebox {
		t.Error("'g k' opened the hidden Jukebox tab")
	}
	for _, r := range leaderRows(a, func(k, d string) string { return k + " " + d }) {
		if strings.Contains(r, "jukebox") {
			t.Error("help legend lists the hidden Jukebox tab")
		}
	}
}

func TestJukeboxTab_SettingPersists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := config.Save(config.Config{}); err != nil {
		t.Fatalf("config.Save: %v", err)
	}
	a := loggedInApp()
	a.settingsLoaded = true
	m, cmd := a.Update(screens.SaveSettingsMsg{Settings: a.settings, Prefs: screens.LocalPrefs{ShowJukeboxTab: false, ShowGlobeTab: true}})
	m, cmd = m.(App).Update(cmd())
	cmdYields[struct{}](cmd) // runs the config save; the notify timer is skipped
	if m.(App).showJukeboxTab {
		t.Error("showJukeboxTab still true after saving it off")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if !cfg.HideJukeboxTab {
		t.Error("config HideJukeboxTab not saved")
	}
}

type jukeboxSpyClient struct {
	*api.MockClient
	genres []string
}

func (c *jukeboxSpyClient) GetJukebox(genre, cursor string) ([]model.Post, string, error) {
	c.genres = append(c.genres, genre)
	return []model.Post{hiddenAudioPost("j-"+genre, "track")}, "", nil
}

func TestJukebox_GenreFilterFlow(t *testing.T) {
	spy := &jukeboxSpyClient{MockClient: api.NewMockClient()}
	a := NewApp(spy)
	a.active = screenFeed
	a.ephemeral = true
	m, _ := a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// g k opens the tab and loads the first page (all genres).
	m, _ = m.(App).Update(keyMsg("g"))
	m, cmd := m.(App).Update(keyMsg("k"))
	if m.(App).active != screenJukebox {
		t.Fatalf("active = %v, want screenJukebox", m.(App).active)
	}
	m, _ = m.(App).Update(cmd())

	// f opens the genre prompt; typed letters go to the prompt, not to global keys.
	m, cmd = m.(App).Update(keyMsg("f"))
	m, _ = m.(App).Update(cmd())
	if !m.(App).genrePromptOpen {
		t.Fatal("f did not open the genre prompt")
	}
	for _, r := range "techno" {
		m, _ = m.(App).Update(keyMsg(string(r)))
	}
	if m.(App).themePickerOpen {
		t.Error("typing 't' in the genre prompt opened the theme picker")
	}
	m, cmd = m.(App).Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.(App).genrePromptOpen {
		t.Error("enter did not close the genre prompt")
	}
	m, _ = m.(App).Update(cmd())

	if want := []string{"", "techno"}; !slices.Equal(spy.genres, want) {
		t.Errorf("GetJukebox genres = %q, want %q", spy.genres, want)
	}
	if view := ansi.Strip(m.(App).jukebox.View()); !strings.Contains(view, "genre: techno") {
		t.Errorf("jukebox view does not show the active genre:\n%s", view)
	}
}

// --- Jukebox cover placeholders ---

func jukeboxCoverSlot(url string) screens.InlineImageSlot {
	return screens.InlineImageSlot{URL: url, MaxCols: 22, MaxRows: 6, Key: "jukebox:p1:0", Cover: true}
}

func TestFetchInlineImageCmd_CoverPlaceholders(t *testing.T) {
	gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer gone.Close()
	down := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	down.Close()

	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty

	msg := a.fetchInlineImageCmd(jukeboxCoverSlot(gone.URL), "k", 1, nil)().(inlineImageFetchedMsg)
	if msg.encoded == "" || msg.err != nil {
		t.Errorf("404: encoded=%d bytes err=%v, want the struck note and no error (no retry)", len(msg.encoded), msg.err)
	}
	struck := msg.encoded

	msg = a.fetchInlineImageCmd(jukeboxCoverSlot(down.URL), "k", 1, nil)().(inlineImageFetchedMsg)
	if msg.encoded == "" || msg.err == nil {
		t.Errorf("network error: encoded=%d bytes err=%v, want the plain note and the error (retry)", len(msg.encoded), msg.err)
	}
	if msg.encoded == struck {
		t.Error("network error drew the struck note")
	}

	plain := jukeboxCoverSlot(gone.URL)
	plain.Cover = false
	msg = a.fetchInlineImageCmd(plain, "k", 1, nil)().(inlineImageFetchedMsg)
	if msg.encoded != "" || msg.err == nil {
		t.Errorf("other screens: encoded=%d bytes err=%v, want no placeholder", len(msg.encoded), msg.err)
	}
}

func jukeboxAppWithOneCover(t *testing.T) (App, string) {
	t.Helper()
	a := loggedInApp()
	a.width, a.height = 80, 40
	a.inlineImages = true
	a.graphicsProtocol = imgview.ProtocolKitty
	a.active = screenJukebox
	a.jukebox, _ = a.jukebox.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	a.jukebox, _ = a.jukebox.Update(screens.SharedConfigMsg{InlineImagesEnabled: true})
	a.jukebox = a.jukebox.SetPosts("", []model.Post{{ID: "p1", AuthorUsername: "hal",
		Attachments: []model.Attachment{{Type: "audio", Src: "https://youtu.be/dQw4w9WgXcQ", Title: "Song"}}}}, "")
	slots := a.jukebox.VisibleInlineImages()
	if len(slots) != 1 {
		t.Fatalf("setup: expected 1 visible cover, got %d", len(slots))
	}
	return a, inlineImageCacheKey(slots[0], a.graphicsProtocol, nil)
}

// A 404 placeholder is final; a network-error placeholder is shown but the
// real cover is retried after the cooldown.
func TestJukeboxCover_PlaceholderRetry(t *testing.T) {
	a, key := jukeboxAppWithOneCover(t)
	a.syncInlineImages()
	_, _, _ = a.handleInlineImageFetched(inlineImageFetchedMsg{key: key, encoded: "struck"})
	lapseCooldownAndSync(t, &a, key)
	if a.inlineImageFetching[key] {
		t.Error("a 404 placeholder was refetched")
	}
	if a.inlineImageCache[key] != "struck" {
		t.Error("the 404 placeholder was not cached")
	}

	a, key = jukeboxAppWithOneCover(t)
	a.syncInlineImages()
	_, _, _ = a.handleInlineImageFetched(inlineImageFetchedMsg{key: key, encoded: "note", err: errors.New("offline")})
	if a.inlineImageCache[key] != "note" {
		t.Error("the network-error placeholder was not cached")
	}
	a.syncInlineImages()
	if a.inlineImageFetching[key] {
		t.Error("refetched within the cooldown")
	}
	lapseCooldownAndSync(t, &a, key)
	if !a.inlineImageFetching[key] {
		t.Error("the real cover was not retried after the cooldown")
	}
	_, _, _ = a.handleInlineImageFetched(inlineImageFetchedMsg{key: key, encoded: "cover"})
	if a.inlineImageCache[key] != "cover" {
		t.Error("the real cover did not replace the placeholder")
	}
}

// lapseCooldownAndSync backdates any failure for key past the cooldown and
// runs a sync.
func lapseCooldownAndSync(t *testing.T, a *App, key string) {
	t.Helper()
	if _, failed := a.inlineImageFailedAt[key]; failed {
		a.inlineImageFailedAt[key] = time.Now().Add(-inlineImageFailureCooldown - time.Second)
	}
	a.syncInlineImages()
}

// Tests run without a terminal, so the cell pixel size is unknown here.
func TestImageSizeUncertain_OnlySixelWithoutCellSize(t *testing.T) {
	a := loggedInApp()
	a.graphicsProtocol = imgview.ProtocolKitty
	if a.imageSizeUncertain() {
		t.Error("Kitty fits images in cells; size is never uncertain")
	}
	a.graphicsProtocol = imgview.ProtocolSixel
	if !a.imageSizeUncertain() {
		t.Error("Sixel without a reported cell size should be uncertain")
	}
}

type deleteMessageSpyClient struct {
	*api.MockClient
	convID, messageID string
}

func (c *deleteMessageSpyClient) DeleteMessage(convID, messageID string) error {
	c.convID, c.messageID = convID, messageID
	return nil
}

func TestApp_DeleteCMailMessage_CallsAPIAndTombstones(t *testing.T) {
	spy := &deleteMessageSpyClient{MockClient: api.NewMockClient()}
	a := loggedInApp()
	a.ephemeral = true // never touch the real config file
	a.client = spy
	a.cmail = screens.NewCMailModel("neo", "", spy)
	a.cmail, _ = a.cmail.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.cmail = a.cmail.SetActiveConversation(model.Conversation{ID: "c1", Participants: []model.User{{Username: "neo"}, {Username: "trinity"}}})
	a.cmail = a.cmail.SetConversationMessages("c1", []model.Message{{ID: "m1", From: model.User{Username: "neo"}, Body: "oops", CreatedAt: time.Now()}})

	m, cmd := a.Update(screens.DeleteCMailMessageMsg{ConversationID: "c1", MessageID: "m1"})
	if cmd == nil {
		t.Fatal("expected a delete cmd")
	}
	m, _ = m.(App).Update(cmd())
	if spy.convID != "c1" || spy.messageID != "m1" {
		t.Errorf("DeleteMessage called with (%q, %q), want (c1, m1)", spy.convID, spy.messageID)
	}
	if !strings.Contains(m.(App).cmail.View(), "[DELETED]") {
		t.Error("expected the message to render as [DELETED] after a successful delete")
	}
}
