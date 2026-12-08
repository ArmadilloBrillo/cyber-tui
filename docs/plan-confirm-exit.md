# Plan: confirm exit

Branch: `feature/confirm-exit`

## Goal

Some users find that `q` / `ctrl+q` quitting instantly is too easy to hit by
accident. Add a local setting, off by default, that makes those keys open a
y/n confirmation before quitting.

## Non-goals

- `ctrl+c` stays an immediate quit (hard escape hatch, works inside focused
  inputs).
- `esc` on the login screen stays an immediate quit.
- No change to behaviour when the setting is off.

## Steps

1. Setting plumbing
   - `config.Config.ConfirmExit bool` (`json:"confirmExit,omitempty"`).
   - `LocalPrefs.ConfirmExit`, seeded from `SharedConfigMsg.ConfirmExit`.
   - Settings row "confirm before quitting" (bool, next to "always reveal
     content warnings").
   - App field `confirmExit`: loaded from config at startup, applied and
     persisted in the `SaveSettingsMsg` handler, broadcast in
     `SharedConfigMsg`.
   - Test: settings row toggles and marks the screen dirty.
2. Confirmation overlay
   - App field `quitConfirmOpen`. `q` / `ctrl+q` with `confirmExit` on set it
     instead of returning `tea.Quit`.
   - Key handler placed with the other modal handlers: `y` quits, `n` / `esc`
     closes, all other keys are swallowed.
   - Rendered via `compositeOverlays` like the help modal: "Quit cyber-tui?
     [y]es [n]o / esc".
   - Tests: off quits immediately; on opens prompt; `y` quits; `n` and `esc`
     close; `ctrl+c` still quits immediately with the setting on.

## Review notes (folded in)

- Split the shared `case "ctrl+c", "ctrl+q"` so the guard only touches
  `ctrl+q`.
- Load `confirmExit` in `WithSavedPreferences`, not elsewhere, so it survives
  a token-expiry relogin.
- Add `ConfirmExit` to the `broadcastConfig` literal; the settings screen
  seeds once from the first broadcast.
- Add `renderQuitConfirm` to the `modalRenderer` interface, `TabsLayout`, and
  the test fake.
- Row lives in the "advanced" group, not "feed & posts".
- `ctrl+q` during settings key capture reaches the global switch, so it opens
  the prompt; that is the intended outcome.

## Edge cases to check

- `ctrl+q` while a compose input is focused: falls through to the global
  switch today, so it must open the prompt there too.
- Prompt open while another modal is open: not reachable, since open modals
  consume keys before the global switch.
- Login screen: `q` is not a quit key there, `ctrl+q` is. Keep the prompt for
  `ctrl+q` on login too, for consistency with the setting.
