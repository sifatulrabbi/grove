# grove — dev workflow CLI

A personal Go CLI that scaffolds projects, prepares git worktrees, and spins up tmux sessions.

## Decisions (confirmed with user)

- Name: `grove`. Go module renamed to `github.com/sifatulrabbi/grove`.
- Worktree location: inside the repo — `<main-repo-root>/.worktrees/<repo>-<title>`, where `<repo>` is the basename of the main repo root. The main repo root is resolved via `git rev-parse --git-common-dir` (its parent), not `--show-toplevel`, so placement/naming/`--list` are stable whether grove runs in the main checkout, a subdirectory, or inside a linked worktree (`--show-toplevel` would return the linked worktree's own toplevel there). Since this lives inside the repo, grove ensures `.worktrees/` is ignored via the repo's local `.git/info/exclude` (never the tracked `.gitignore`) before creating a worktree, resolving the exclude file's location with the same `--git-common-dir` (which is a file, not a directory, inside a worktree checkout).
- Tmux: 4 named windows, all plain shells cwd'd to the worktree: `edit` (for nvim), `shell`, `server` (for dev server), `claude` (for claude code).
- Config: `~/.config/grove/config.toml` overrides built-in defaults; tool must work with no config file present.

## Commands

### `grove new <name> [--work[=<company-slug>]]`

- Default: create `~/projects/<name>`.
- With `--work sequesto`: create `~/work/sequesto/repos/<name>`. `--work` with no value falls back to `default_company` from config; error with a clear message if neither is set.
- Creates the directory (error if it already exists and is non-empty), runs `git init`, creates an empty `README.md`.
- Prints the created path so it can be composed with `cd "$(grove new x)"`-style usage later; human-friendly log lines go to stderr, the final path to stdout.

### `grove worktree --new <title> [--tmux] [--json]`

- Must run inside a git repo (any subdirectory, or inside a linked worktree). Resolve the MAIN repo root (and repo name) via `git rev-parse --git-common-dir` (its parent); the copy source is the CURRENT worktree's toplevel via `git rev-parse --show-toplevel` — these differ when run from inside a linked worktree.
- Title must be a valid slug (no spaces; validate and error otherwise).
- Worktree dir: `<main-repo-root>/.worktrees/<repo>-<title>` (where `<repo>` is the basename of the main repo root). If the worktree already exists, skip creation and reuse it (idempotent).
- Branch: `<branch_prefix><title>` → `sifatul/fix-auth`. If the branch already exists, `git worktree add <dir> <branch>`; otherwise `git worktree add <dir> -b <branch>` from current HEAD (the add runs from the current worktree's toplevel, so a new branch is based on the current HEAD).
- After creation, into the new worktree:
  - Copy files matching `copy_patterns` (default `.env`, `.env.*`, `CLAUDE.local.md`) from the CURRENT worktree's toplevel (not necessarily the main checkout — the freshest local files live where you ran the command, and the branch is created from the current HEAD anyway), scanning recursively but skipping `.git`, `node_modules`, `.worktrees`, and the `create_dirs` entries; preserve relative paths. Never overwrite files that already exist in the worktree. `.worktrees` is skipped so files copied into a previously created worktree (e.g. its own `.env`) are never re-scanned and copied into a new one; `.git` is skipped as a directory in the main checkout and is harmlessly ignored as a file when copying from a linked worktree.
  - Create dirs from `create_dirs` (default `.planning/`, `.tmp/`).
- `--tmux`: prepare (but never attach to) session `proj-<repo-name>-<title>` (prefix from config) with the 4 windows above, all starting in the worktree dir. If the session already exists, don't recreate — reuse it, no duplicate windows. grove never attaches or switch-clients; it prints a ready message on stderr with the `tmux attach` command and exits normally. If tmux isn't on `PATH`, skip the session step with a stderr notice and still exit 0 (the worktree itself is still created).
- Default stdout is exactly the worktree path (unchanged). With `--json`, stdout is a single JSON object instead, and nothing else touches stdout: `{"path": "...", "branch": "...", "created": true|false, "session": "proj-<repo>-<title>"|null, "session_created": true|false}`. `created` is `false` when the worktree already existed and was reused. `session` is `null` when `--tmux` wasn't passed, or `--tmux` was passed but tmux is absent from `PATH` (session step skipped); `session_created` is `false` whenever the session was reused or there is no session at all. Stderr logging is unchanged either way.

### `grove worktree --list [--json]`

- Lists the current repo's grove-managed worktrees: those registered under `<main-repo-root>/.worktrees/` (resolved via `--git-common-dir`, so the same set is returned from the main checkout, a subdirectory, or inside a linked worktree), sourced from `git worktree list --porcelain` via a `gitx` helper (`ListManagedWorktrees`) that filters to that path prefix and strips the `refs/heads/` prefix from each branch. A worktree registered outside `.worktrees/` (e.g. via raw `git worktree add` elsewhere) is never listed even though it's a valid git worktree.
- `--list` and `--new` are mutually exclusive (clear one-line error if both are passed); `--tmux` applies only to `--new`, so `--list --tmux` is rejected with a clear one-line error rather than silently ignored; `worktree` with neither `--new` nor `--list` errors, since there is nothing to do.
- Default output: one worktree per line on stdout, tab-separated `<title>\t<branch>\t<path>`, sorted by title. An empty list prints nothing to stdout (an optional "no worktrees" notice may go to stderr) and exits `0`.
- With `--json`: stdout is a JSON array of `{"title": "...", "branch": "...", "path": "..."}`; an empty list prints `[]` rather than nothing, so the output is always valid JSON.

### `grove skill install`

- grove ships its own Claude Code / agent skill at `skills/grove/SKILL.md` in the repo, embedded into the `grove` binary via `go:embed` (in a small `skills` package, since `go:embed` cannot reference a parent directory from `cmd`) so `go install` users get it without a repo checkout.
- `skill` is a parent command (room for future `grove skill` verbs); `install` is its subcommand. Bare `grove skill` errors with a message pointing at `install`.
- On install, the embedded content is written to both well-known skill directories, in this order: `~/.claude/skills/grove/SKILL.md` (Claude Code), then `~/.agents/skills/grove/SKILL.md` (other agents). Missing parent directories (including `~/.agents/skills/` itself) are created with `0755`; the file mode is `0644`. `~` is resolved via `os.UserHomeDir`, independent of the `internal/config` tilde expansion (no config keys needed for this command).
- Overwrite semantics: the embedded content is always the source of truth. Before writing, grove compares against the existing file (if any); an identical file is left untouched and reported "up to date". Otherwise the embedded content is written (fresh install or overwrite), reported as "installed" or "updated" respectively. This is how skill updates propagate across grove versions — re-running `install` is always safe and idempotent.
- Stderr gets one log line per target (`installed skill: <path>` / `updated skill: <path>` / `skill up to date: <path>`); stdout is exactly the two target paths, one per line, so the command composes in scripts. If a later target fails (e.g. its parent path exists as a non-directory file), the error is a clean one-liner and that target gets no partial write; an earlier target that already succeeded stays installed.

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
cmd/            root.go, new.go, worktree.go, skill.go
internal/config/  load + defaults + tilde expansion
internal/gitx/    repo detection, branch checks, worktree add, local exclude (.git/info/exclude) handling
internal/tmuxx/   session/window creation (no attach; grove never connects the user)
internal/fsx/     pattern-based copy
skills/          skills.go (go:embed of grove/SKILL.md), grove/SKILL.md (the shipped skill itself)
```

## Verification

- Unit tests for config loading/defaults, slug validation, copy-pattern matching.
- End-to-end: build the binary, create a scratch git repo with `.env`, `.env.local`, `CLAUDE.local.md` and a nested `.env`, run `grove worktree --new test-title`, assert dir/branch/copied files/created dirs; re-run to confirm idempotency. Tmux path verified with `tmux ls` in a detached session.
- `.git/info/exclude` handling: line added when missing, not duplicated across repeated runs, file (and its `info/` parent) created when absent, and `git status --porcelain` in the source repo shows nothing for `.worktrees/` after a run. Also verified: a pre-existing `.worktrees/<other>/.env` from an earlier worktree is never copied into a newly created one.
- `--list`: empty repo produces empty stdout; after creating worktrees both are listed with correct title/branch/path, sorted by title; a worktree registered via raw `git worktree add` outside `.worktrees/` is never listed; `--json` output is a valid JSON array (`[]` when empty).
- `--new --json`: fresh create (`created: true`) vs. reuse (`created: false`); with `--tmux` and a fake tmux stub (`session` set, `session_created: true`) vs. `--tmux` with tmux absent from `PATH` (`session: null`, `session_created: false`, still exits `0`); stdout is exactly one line of valid JSON with no other output.
- `--new`/`--list` mutual exclusion and the neither-flag case both produce a clear one-line error.
- `grove skill install`: a fresh fake `$HOME` gets both targets created with content exactly matching the embedded skill, parent dirs created (including `~/.agents/skills`), stdout is the two paths; a second run reports both up to date and leaves the files unchanged; tampering with one target gets it "updated" (content restored) while the other stays "up to date"; a pre-existing `~/.agents/skills` that is a plain file (not a directory) produces a clean one-line error with no partial write, while the already-installed `~/.claude` target is unaffected. Bare `grove skill` (no subcommand) errors.
