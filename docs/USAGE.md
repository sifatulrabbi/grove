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

### `grove worktree --new <title> [--tmux]`

Create (or reuse) a git worktree for a task branch. Must be run from anywhere inside a git repository.

- `<title>` must be a slug: letters, digits, `-`, `_`, `.` only (no spaces or `/`), must not start with `-` or `.`, and must not contain `..`.
- The worktree is created at `<repo-root>/.worktrees/<title>` — inside the repository. grove ensures `.worktrees/` is ignored via the repo's local, untracked `.git/info/exclude` (resolved with `git rev-parse --git-common-dir`, so this works correctly even when invoked from inside another worktree), never the tracked `.gitignore`, so a new worktree never shows up as untracked in `git status`.
- The branch is `<branch_prefix><title>` (default prefix `sifatul/`, e.g. `sifatul/fix-auth`). If that branch already exists it is checked out into the worktree; otherwise it is created from the current `HEAD`.
- Local files matching `copy_patterns` (default `.env`, `.env.*`, `CLAUDE.local.md`) are copied from the source repo into the worktree, scanned recursively (skipping `.git`, `node_modules`, `.worktrees`, and the `create_dirs`) with relative paths preserved. Existing files in the worktree are never overwritten — useful because git-ignored files like `.env` don't come across with the worktree checkout. Skipping `.worktrees` keeps files from previously created worktrees (e.g. their copied `.env`) from being re-scanned and copied into a new one.
- The `create_dirs` scaffold (default `.planning/`, `.tmp/`) is created inside the worktree.
- The command is idempotent: re-running it reuses an existing worktree and re-copies only missing files.

The worktree path is printed to stdout.

#### `--tmux`

With `--tmux`, grove creates a detached tmux session named `<session_prefix><repo-name>-<title>` (default prefix `proj-`, e.g. `proj-myrepo-fix-auth`) with one window per entry in `tmux_windows` (default `edit`, `shell`, `server`, `claude`). Every window is a plain shell whose working directory is the worktree. If the session already exists it is reused rather than recreated, and no duplicate windows are created.

grove never attaches or switch-clients you into the session — it only prepares it, then prints a ready message on stderr with the command to attach yourself, e.g.:

```
tmux session ready: proj-myrepo-fix-auth (tmux attach -t proj-myrepo-fix-auth)
```

grove then exits normally; the worktree path remains the only thing printed to stdout.

If `tmux` is not found on `PATH`, the session step is skipped entirely with a one-line stderr notice ("tmux not found; skipping session setup"), and the command still exits `0` — the worktree itself is created either way.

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
