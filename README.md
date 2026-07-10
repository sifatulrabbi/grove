# grove

A personal dev-workflow CLI that scaffolds new projects, prepares git worktrees, and (optionally) spins up a tmux session for each worktree.

grove shells out to your `git` and `tmux` binaries, so its behaviour always matches your local git configuration. It works with zero configuration; a config file is optional.

## Install

With the Go toolchain (Go 1.26+):

```sh
go install github.com/sifatulrabbi/grove@latest
```

Or build from a checkout:

```sh
go build -o grove .
# then move ./grove somewhere on your PATH
```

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

- `<title>` must be a slug: letters, digits, `-`, `_`, `.` only (no spaces or `/`).
- The worktree is created at `<repo-parent>/<repo-name>.worktrees/<title>` — a sibling of the repository.
- The branch is `<branch_prefix><title>` (default prefix `sifatul/`, e.g. `sifatul/fix-auth`). If that branch already exists it is checked out into the worktree; otherwise it is created from the current `HEAD`.
- Local files matching `copy_patterns` (default `.env`, `.env.*`, `CLAUDE.local.md`) are copied from the source repo into the worktree, scanned recursively (skipping `.git`, `node_modules`, and the `create_dirs`) with relative paths preserved. Existing files in the worktree are never overwritten — useful because git-ignored files like `.env` don't come across with the worktree checkout.
- The `create_dirs` scaffold (default `.planning/`, `.tmp/`) is created inside the worktree.
- The command is idempotent: re-running it reuses an existing worktree and re-copies only missing files.

The worktree path is printed to stdout.

#### `--tmux`

With `--tmux`, grove creates a detached tmux session named `<session_prefix><repo-name>-<title>` (default prefix `proj-`, e.g. `proj-myrepo-fix-auth`) with one window per entry in `tmux_windows` (default `edit`, `shell`, `server`, `claude`). Every window is a plain shell whose working directory is the worktree.

grove then connects you to the session: `switch-client` when you are already inside tmux (`$TMUX` set), otherwise `attach-session`. If the session already exists it is reused rather than recreated.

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
