# YouTube Audio Playback in cyber-tui

Done. Tracks play through a background `mpv` in local mode since PR #242
(2026-12-15), with follow-ups in PR #243.

- How it works for users: `docs/63-jukebox.md`, "Playback".
- Plan, spike results and design decisions: `docs/plan-mpv-player.md`.

This note first proposed the idea. Its design was replaced: it used a fixed
`/tmp` socket (any local user could have sent mpv commands) and the `p` and
space keys, which other screens already use.
