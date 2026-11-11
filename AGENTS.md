# MyGit — agent notes

MyGit is a **worktree-centered Git client** built with **MyGo native UI**: Go
draws every window itself with `github.com/egoist/mygo/ui`. There is no HTML,
JavaScript, WebView or frontend build. This is the MyGo rewrite of the earlier
`mygit-wails3` (Wails v3 + React) project.

- Language/module: Go 1.27, `module mygit`
- UI: **only** the official `github.com/egoist/mygo/ui` package. No third-party
  UI dependency. Shared higher-level controls used by the pages live in the
  internal `mygit/kit` package, itself built on `mygo/ui`.
- Git: shells out to `git` on `PATH` through `mygit/gitview.Git`.
- Data dir: `~/.mygit` (`config.yaml`, `state.yaml`); override with
  `MYGIT_DATA_DIR`.

## Commands

| Goal | Command |
| --- | --- |
| Dev (rebuild + restart on .go change) | `go tool mygo dev` (`task dev`) |
| Package to `dist/` | `go tool mygo build` (`task build`) |
| Tests | `go test ./...` (`task test`) |
| Format / vet | `go fmt ./...` · `go vet ./...` |
| Everything | `task check` |

Tests use real temporary Git repositories; they need a Git identity
(`git config --global user.name/email`) or a `USERPROFILE`/`HOME` pointing at a
`.gitconfig` with one, because `gitview` strips `GIT_*` overrides from the child
environment.

## Layout

- `main.go` — startup, data dir, the sidebar shell window, menu, teardown.
- `settings*.go` — preferences (`config.yaml`), theme, language, Settings dialog.
- `localization.go` — UI strings keyed by their Chinese text, English map.
- `projects*.go`, `state.go`, `groups.go` — folder scan, sidebar tree, pinning,
  groups, removal, persisted sidebar state (`state.yaml`).
- `worktrees*.go` — worktree listing and the shown worktree.
- `repository_ui.go`, `launchers_ui.go`, `terminal_ui.go` — repository page,
  title bar, open-with launchers, and the built-in PTY terminal page. The title
  bar's segmented control switches Git / 终端 / 工作流 pages.
- `ai.go` — OpenAI-compatible client: model catalogue and commit-message writing.
- `workflows_ui.go` — the Workflows page (GitHub Actions) on the native UI.
- `workflows/` — the Actions client: workflows, runs, jobs, step logs, manual
  dispatch inputs, token storage in the OS keyring (Gitee/GitCode read-only).
- `gitview/` — the reusable Git view: refs pane, changes/staging/diff, commit
  graph, details, dialogs, and the Git CLI layer. Mostly the upstream OneGit
  implementation, extended with `Options.AICommit`.
- `mygit/kit` (`kit/`) — product-neutral controls (text, buttons, select, tabs,
  split, list/tree, settings, dialog, toast, sidebar shell, lucide icons) built
  only on `mygo/ui`. Adapted from Onevra (MIT); the module depends on nothing
  but MyGo and the standard library for UI.
- `launchers/` — external terminals/editors catalog and detection.

## Conventions / gotchas

- Views are functions of state: `func (s *settings) view(c *ui.Context)`. Reads
  and writes of app state happen on the UI thread; background work returns via
  `mygo.RunOnMain` (or `Options.Dispatch`) and then `window.Invalidate()`.
- Mutating Git work runs off the UI thread with a clean environment
  (`GIT_TERMINAL_PROMPT=0`, `GIT_PAGER=cat`, `GIT_EDITOR=true`); failures surface
  as toasts, never a blocked prompt.
- Selecting a worktree changes what is read; it never runs `git checkout`.
- Every Git write runs only from an explicit user action.
- Error messages go to users through toasts (`ui.Toast` with
  `components.ToastError`); wrap failures with context.
- The kit's element handles are valid only for the current build pass; key a
  parent container for stable identity, not the element itself.
- Change log: `CHANGELOG.md` (Keep a Changelog). Register every feature, fix,
  refactor or breaking change under the top «未发布» section.

## Migrating from the Wails build

`internal/wails3import` converts `~/.mygit-wails3/workspace.json` +
`terminal-commands.json` (and the keyring token) into this app's
`config.yaml`/`state.yaml`. It runs automatically on a fresh data directory, or
when `MYGIT_IMPORT_WAILS3=1` is set, and is also a CLI:

```sh
go run ./cmd/importwails            # defaults: ~/.mygit-wails3 → ~/.mygit
```

`Import` backs up existing target files before replacing them with `-force`.
