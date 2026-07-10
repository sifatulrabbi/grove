# grove — dev workflow CLI

A personal Go CLI that scaffolds projects, prepares git worktrees, and spins up tmux sessions.

## Decisions (confirmed with user)

- Name: `grove`. Go module renamed to `github.com/sifatulrabbi/grove`.
- Worktree location: inside the repo — `<repo-root>/.worktrees/<title>`. Since this lives inside the repo, grove ensures `.worktrees/` is ignored via the repo's local `.git/info/exclude` (never the tracked `.gitignore`) before creating a worktree, resolving the exclude file's location with `git rev-parse --git-common-dir` rather than assuming `<root>/.git` is a directory (it is a file inside a worktree checkout).
- Tmux: 4 named windows, all plain shells cwd'd to the worktree: `edit` (for nvim), `shell`, `server` (for dev server), `claude` (for claude code).
- Config: `~/.config/grove/config.toml` overrides built-in defaults; tool must work with no config file present.

## Commands

### `grove new <name> [--work[=<company-slug>]]`

- Default: create `~/projects/<name>`.
- With `--work sequesto`: create `~/work/sequesto/repos/<name>`. `--work` with no value falls back to `default_company` from config; error with a clear message if neither is set.
- Creates the directory (error if it already exists and is non-empty), runs `git init`, creates an empty `README.md`.
- Prints the created path so it can be composed with `cd "$(grove new x)"`-style usage later; human-friendly log lines go to stderr, the final path to stdout.

### `grove worktree --new <title> [--tmux]`

- Must run inside a git repo (any subdirectory); resolve repo root and repo name via `git rev-parse`.
- Title must be a valid slug (no spaces; validate and error otherwise).
- Worktree dir: `<repo-root>/.worktrees/<title>`. If the worktree already exists, skip creation and reuse it (idempotent).
- Branch: `<branch_prefix><title>` → `sifatul/fix-auth`. If the branch already exists, `git worktree add <dir> <branch>`; otherwise `git worktree add <dir> -b <branch>` from current HEAD.
- After creation, into the new worktree:
  - Copy files matching `copy_patterns` (default `.env`, `.env.*`, `CLAUDE.local.md`) from the source repo, scanning recursively but skipping `.git`, `node_modules`, `.worktrees`, and the `create_dirs` entries; preserve relative paths. Never overwrite files that already exist in the worktree. `.worktrees` is skipped so files copied into a previously created worktree (e.g. its own `.env`) are never re-scanned and copied into a new one.
  - Create dirs from `create_dirs` (default `.planning/`, `.tmp/`).
- `--tmux`: prepare (but never attach to) session `proj-<repo-name>-<title>` (prefix from config) with the 4 windows above, all starting in the worktree dir. If the session already exists, don't recreate — reuse it, no duplicate windows. grove never attaches or switch-clients; it prints a ready message on stderr with the `tmux attach` command and exits normally. If tmux isn't on `PATH`, skip the session step with a stderr notice and still exit 0 (the worktree itself is still created).

## Config (`~/.config/grove/config.toml`, all keys optional)

```toml
projects_dir    = "~/projects"
work_dir        = "~/work"
default_company = "sequesto"
branch_prefix   = "sifatul/"
copy_patterns   = [".env", ".env.*", "CLAUDE.local.md"]
create_dirs     = [".planning", ".tmp"]
session_prefix  = "proj-"
tmux_windows    = ["edit", "shell", "server", "claude"]
```

`~` in paths is expanded. Unknown keys are ignored.

## Stack & layout

- Go 1.26, cobra for the command tree, BurntSushi/toml for config. Shell out to `git` and `tmux` binaries (no libgit2/go-git — behavior must match the user's git exactly).

```
main.go
cmd/            root.go, new.go, worktree.go
internal/config/  load + defaults + tilde expansion
internal/gitx/    repo detection, branch checks, worktree add, local exclude (.git/info/exclude) handling
internal/tmuxx/   session/window creation (no attach; grove never connects the user)
internal/fsx/     pattern-based copy
```

## Verification

- Unit tests for config loading/defaults, slug validation, copy-pattern matching.
- End-to-end: build the binary, create a scratch git repo with `.env`, `.env.local`, `CLAUDE.local.md` and a nested `.env`, run `grove worktree --new test-title`, assert dir/branch/copied files/created dirs; re-run to confirm idempotency. Tmux path verified with `tmux ls` in a detached session.
- `.git/info/exclude` handling: line added when missing, not duplicated across repeated runs, file (and its `info/` parent) created when absent, and `git status --porcelain` in the source repo shows nothing for `.worktrees/` after a run. Also verified: a pre-existing `.worktrees/<other>/.env` from an earlier worktree is never copied into a newly created one.
