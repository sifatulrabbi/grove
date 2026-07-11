# Usage

This document covers grove's commands and configuration. For what grove is and how to install it, see the [README](../README.md).

## Commands

### `grove new <name> [--work[=<company>]]`

Create a new project directory, run `git init`, and add an empty `README.md`.

- By default the project is created under `projects_dir` (default `~/projects`), i.e. `~/projects/<name>`.
- `--work=<company>` creates it under `work_dir/<company>/repos`, i.e. `~/work/<company>/repos/<name>`.
- `--work` with no value falls back to `default_company` from config. If no company can be resolved, grove exits with an error.
- It errors if the target directory already exists and is non-empty.

The created path is printed to stdout (log lines go to stderr), so it composes cleanly:

```sh
cd "$(grove new my-app)"
cd "$(grove new my-app --work=acme)"
```

### `grove worktree --new <title> [--tmux] [--json]`

Create (or reuse) a git worktree for a task branch. Must be run from anywhere inside a git repository — a subdirectory, or even inside another linked worktree.

- `<title>` must be a slug: letters, digits, `-`, `_`, `.` only (no spaces or `/`), must not start with `-` or `.`, and must not contain `..`.
- The worktree is created at `<main-repo-root>/.worktrees/<repo>-<title>` — inside the repository, where `<repo>` is the main repository's directory name (the same name used in the tmux session below). The main repository root is resolved via `git rev-parse --git-common-dir` (not `--show-toplevel`), so placement, the tmux session name, and `--list` are identical whether grove runs in the main checkout, a subdirectory, or inside another linked worktree; running from inside a worktree never nests a second `.worktrees/`. grove ensures `.worktrees/` is ignored via the repo's local, untracked `.git/info/exclude`, never the tracked `.gitignore`, so a new worktree never shows up as untracked in `git status`.
- The branch is `<branch_prefix><title>` (default prefix `sifatul/`, e.g. `sifatul/fix-auth`). If that branch already exists it is checked out into the worktree; otherwise it is created from the current `HEAD`.
- Local files matching `copy_patterns` (default `.env`, `.env.*`, `CLAUDE.local.md`) are copied into the worktree, scanned recursively (skipping `.git`, `node_modules`, `.worktrees`, and the `create_dirs`) with relative paths preserved. The copy source is the *current* worktree's toplevel (`git rev-parse --show-toplevel`, i.e. wherever you ran the command), not necessarily the main checkout: when you hand off from an active linked worktree the freshest local files live there, and the new branch is created from the current `HEAD` anyway. Existing files in the worktree are never overwritten — useful because git-ignored files like `.env` don't come across with the worktree checkout. Skipping `.worktrees` keeps files from previously created worktrees (e.g. their copied `.env`) from being re-scanned and copied into a new one.
- The `create_dirs` scaffold (default `.planning/`, `.tmp/`) is created inside the worktree.
- The command is idempotent: re-running it reuses an existing worktree and re-copies only missing files.
- Worktrees created before the `<repo>-` prefix existed keep their old, un-prefixed directory names; grove never renames or migrates them. Since reuse keys off the new prefixed path, re-running `--new` with such a title creates a fresh (prefixed) worktree rather than reusing the old one — and if that title's branch is still checked out in the old worktree, git refuses the add and grove reports the error. Remove the old worktree or pick a new title.

The worktree path is printed to stdout.

#### `--tmux`

With `--tmux`, grove creates a detached tmux session named `<session_prefix><repo-name>-<title>` (default prefix `proj-`, e.g. `proj-myrepo-fix-auth`; `<repo-name>` is the main repository's directory name, so it is stable even when run from inside a linked worktree) with one window per entry in `tmux_windows` (default `edit`, `shell`, `server`, `claude`). Every window is a plain shell whose working directory is the worktree. If the session already exists it is reused rather than recreated, and no duplicate windows are created.

grove never attaches or switch-clients you into the session — it only prepares it, then prints a ready message on stderr with the command to attach yourself, e.g.:

```
tmux session ready: proj-myrepo-fix-auth (tmux attach -t proj-myrepo-fix-auth)
```

grove then exits normally; the worktree path remains the only thing printed to stdout.

If `tmux` is not found on `PATH`, the session step is skipped entirely with a one-line stderr notice ("tmux not found; skipping session setup"), and the command still exits `0` — the worktree itself is created either way.

#### `--json`

With `--json`, `--new` prints a single JSON object to stdout instead of the plain path, and no other text touches stdout (human-readable logging still goes to stderr as usual):

```json
{"path": "/home/you/myrepo/.worktrees/myrepo-fix-auth", "branch": "sifatul/fix-auth", "created": true, "session": null, "session_created": false}
```

- `created` is `false` when the worktree already existed and was reused (idempotent re-run) rather than freshly created.
- `session` is the tmux session name when `--tmux` was passed and a session applies; it is `null` when `--tmux` was not passed, or when `--tmux` was passed but tmux is not on `PATH` (the session step is skipped).
- `session_created` is `true` only when a new tmux session was created; it is `false` when the session was reused, or when there is no session at all (`session` is `null`).

Example, e.g. with `--tmux` and a fresh session:

```json
{"path": "/home/you/myrepo/.worktrees/myrepo-fix-auth", "branch": "sifatul/fix-auth", "created": true, "session": "proj-myrepo-fix-auth", "session_created": true}
```

### `grove worktree --list [--json]`

List the grove-managed worktrees for the current repo — those registered under `<main-repo-root>/.worktrees/`, read via `git worktree list --porcelain`. Because the root is resolved via `git rev-parse --git-common-dir`, `--list` returns the same set from the main checkout, any subdirectory, or inside a linked worktree. `--list` and `--new` are mutually exclusive, and `--tmux` applies only to `--new` (combining it with `--list` is a clear one-line error); running `grove worktree` with neither `--new` nor `--list` is an error.

Plain output is one worktree per line, tab-separated `<title>\t<branch>\t<path>` (the branch is printed without its `refs/heads/` prefix), sorted by title:

```
add-tests	sifatul/add-tests	/home/you/myrepo/.worktrees/myrepo-add-tests
fix-auth	sifatul/fix-auth	/home/you/myrepo/.worktrees/myrepo-fix-auth
```

If there are no grove-managed worktrees, stdout is empty (nothing is printed) and grove exits `0`, with an optional "no worktrees" notice on stderr. A worktree that was registered outside `.worktrees/` (e.g. via raw `git worktree add` elsewhere) is never listed, even though it's a perfectly valid git worktree.

With `--json`, stdout is a JSON array instead:

```json
[{"title": "add-tests", "branch": "sifatul/add-tests", "path": "/home/you/myrepo/.worktrees/myrepo-add-tests"}, {"title": "fix-auth", "branch": "sifatul/fix-auth", "path": "/home/you/myrepo/.worktrees/myrepo-fix-auth"}]
```

An empty list is printed as `[]` rather than nothing, so the output is always valid JSON.

### `grove skill install`

Install grove's bundled Claude Code / agent skill so agents can discover it, even for a `go install`-only checkout (the skill's `SKILL.md` is embedded into the `grove` binary at build time — no repo checkout is needed to run this).

It writes the same embedded content to both well-known skill directories:

```
~/.claude/skills/grove/SKILL.md   (Claude Code)
~/.agents/skills/grove/SKILL.md   (other agents)
```

Missing parent directories (including `~/.agents/skills/` itself) are created as needed. The Claude Code target is installed first, then the other-agents target.

The embedded content is always the source of truth: if a target's existing file already matches it exactly, that target is left untouched and reported as up to date; otherwise it is written (or overwritten) with the embedded content. This is how skill updates propagate to both locations when you upgrade grove — just re-run `grove skill install`.

Per-target progress is logged to stderr, one of:

```
installed skill: /home/you/.claude/skills/grove/SKILL.md
updated skill: /home/you/.claude/skills/grove/SKILL.md
skill up to date: /home/you/.claude/skills/grove/SKILL.md
```

Stdout is the two target paths, one per line, so it composes in scripts:

```
/home/you/.claude/skills/grove/SKILL.md
/home/you/.agents/skills/grove/SKILL.md
```

Running `grove skill` with no subcommand is an error.

## Configuration

grove reads `~/.config/grove/config.toml` (or `$XDG_CONFIG_HOME/grove/config.toml`) if it exists. The file is optional and grove never writes to it. Every key is optional; any omitted key uses its built-in default, and unknown keys are ignored. `~` at the start of a path is expanded to your home directory.

The defaults are equivalent to:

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

| Key | Meaning |
| --- | --- |
| `projects_dir` | Base directory for `grove new` without `--work`. |
| `work_dir` | Base directory for `grove new --work`; the project goes under `<work_dir>/<company>/repos`. |
| `default_company` | Company used when `--work` is passed without a value. |
| `branch_prefix` | Prefix prepended to the worktree title to form the branch name. |
| `copy_patterns` | Filename globs copied from the source repo into a new worktree. |
| `create_dirs` | Directories created inside a new worktree. |
| `session_prefix` | Prefix for the tmux session name. |
| `tmux_windows` | Window names created in the tmux session, in order. |
