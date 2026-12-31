# cyber-tui repository instructions

cyber-tui is a Go and Bubble Tea TUI client for cyberspace.online.

## Branch and pull request workflow

- Create a feature branch from the latest `dev` before editing. Use `feature/` for new functionality, `fix/` for bug fixes, `chore/` for tooling, and `hotfix/` for critical fixes against `main`.
- Never push directly to `dev` or `main`. Open a PR targeting `dev` for normal work. Hotfixes against `main` must also be merged back to `dev`.
- Keep branches short-lived and rebase onto the latest `dev` before opening a PR.
- Use Conventional Commits with `feat`, `fix`, `docs`, `test`, `chore`, or `refactor`.
- Get explicit user confirmation before committing, pushing, or merging.

## Required checks

- Run `go test ./...`, `go vet ./...`, and `staticcheck ./...` and keep them clean before merge.
- CI also runs `govulncheck ./...`.
- At the end of a development phase, run `go test ./... -v` and present all test results in a `Group | Tests | Result` summary table before requesting merge approval.
- Build with `make build` for the current platform or `make build-all` for all platforms.

## Documentation and definition of done

- Document new behavior in `docs/XX-feature-name.md`.
- Update `docs/00-project-reference.md` when adding screens, types, shortcuts, or API methods.
- Update `docs/00-api-backlog.md` when finding API issues or landing a previously tracked feature.
- Complete the PR checklist and obtain maintainer approval.
- Never commit secrets, tokens, credentials, `.env` files, or SSH keys. Use `.env.example` with placeholders for templates.

## Feature planning and validation

- For non-trivial features, write `docs/plan-<feature>.md` and, after explicit confirmation, make it the first commit on the feature branch. Before writing code, have a read-only review agent verify every file and line claim and enumerate edge cases. Fold the findings into the plan, then implement one small step at a time.
- For features involving live API data shapes or terminal rendering, sample real data and obtain a real visual test early. Treat hands-on feedback as legitimate scope-changing feedback.
- For UI tests that can reach `App.saveConfig`, set both `HOME` and `XDG_CONFIG_HOME` to a `t.TempDir()` using `t.Setenv`. When touching auth or settings code, check the real config file's modification time before and after the test run.
- When using worktree agents, state the exact base commit in every prompt and tell the agent to branch from it if HEAD differs. Before merging, verify the base with `git merge-base --is-ancestor <base> <branch>`. Compare leftover branches against `origin/main`, not a stale local `main`.

## Terminal and rendering pitfalls

- Bubble Tea can throttle or batch terminal writes. One-shot escape or cleanup state must not be cleared based only on `Update()` count or a resend countdown; keep resending until a definite next event supersedes it, provided resending is a harmless no-op.
- Kitty graphics acknowledgments can return over the input stream and look like keystrokes unless the quiet flag `q=2` is set. Check `q=` on every `EncodeKitty`-style call when debugging unexpected input or self-closing UI.
