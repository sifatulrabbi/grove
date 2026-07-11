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

### `grove worktree --new <title> [--tmux] [--open-claude] [--goal <text>] [--json]`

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

#### `--open-claude`

`--open-claude` implies `--tmux`: grove prepares the session as above, then launches the configured Claude CLI in the session's `claude` window (the last entry of `tmux_windows` by default) and submits a kickoff message to it.

- The Claude CLI is resolved and invoked **inside the target window's own interactive shell**, not via `exec.LookPath` in the grove process. This matters because `claude_command` (default `claude-fable`) is commonly a shell alias, which is invisible to a subprocess but perfectly resolvable once a real login/interactive shell is running. Concretely, grove types one line into the window with `tmux send-keys -l` followed by a separate `Enter` keypress:

  ```sh
  if command -v claude-fable >/dev/null 2>&1; then claude-fable '<kickoff message>'; else claude '<kickoff message>'; fi
  ```

  If `claude_command` isn't resolvable in that shell, `claude_fallback` (default `claude`) is used instead. The kickoff message is always passed as a single, fully single-quote-escaped shell argument, so spaces, quotes, `$`, and `;` inside it are inert.
- The kickoff message comes from `kickoff_message` (default `/goal achieve the goal(s) in @.planning/HANDOFF.md`), with the placeholders `{title}`, `{branch}`, and `{path}` substituted with the worktree's actual title, branch, and absolute path before it is sent.
- **Double-launch guard**: before typing anything, grove checks what the claude window's pane is currently running (`tmux display-message -p '#{pane_current_command}'`). It only launches when the pane is sitting at a plain shell (`zsh`, `bash`, `sh`, `fish`, `dash`, `ksh`, with or without the login-shell `-` prefix); if anything else is running there (most likely an already-running Claude), grove logs `claude already running in <session>:<window>; not relaunching` on stderr and skips — it never types over a live session. This is what makes re-running `--new --open-claude` on an existing worktree safe: the first run launches Claude, every later run is a no-op until that pane goes idle again.
- **Window fallback**: if the configured `claude_window` isn't one of the session's windows (e.g. a custom `tmux_windows` list without a `claude` entry), grove uses the session's last window instead and logs a notice (`claude window "claude" not found in <session>; using last window "<name>"`). If the session has no windows at all, the launch is skipped with a notice.
- **Folder-trust prompt**: when Claude Code boots in a directory it has never trusted, it stops at a "Do you trust the files in this folder?" prompt before processing the kickoff. After sending the launch line, grove watches the claude window's pane (via `tmux capture-pane`) for up to `trust_prompt_wait` seconds (default `15`) and, if it sees the exact prompt text, presses Enter once to accept it, logging `accepted claude folder-trust prompt`. It never sends a key without matching that exact marker; if Claude is already past the prompt it stops watching immediately, and on timeout it sends nothing and logs a one-line notice (the kickoff still submits on its own once trust is accepted). This is safe only because the worktree is one grove itself created from your repo — grove does not auto-accept any other prompt. Detection matches Claude Code's current on-screen text; set `trust_prompt_wait = 0` to disable the watcher entirely.
- **tmux absent**: exactly as with plain `--tmux`, if `tmux` isn't on `PATH` the session step (and therefore the launch) is skipped with a notice; the worktree is still created and the command still exits `0`.
- `--open-claude` requires `--new`; combining it with `--list` is a one-line error.

#### `--goal "<text>"`

`--goal "<text>"` seeds `<worktree>/.planning/HANDOFF.md` from an embedded template, with the goal text filling the `## Goal` section and the `## Current state`, `## Next steps`, and `## Gotchas` sections left as placeholder prompts for a human (or agent) to fill in later.

- It never overwrites an existing `HANDOFF.md` — if one is already there (e.g. from a previous `--goal` run, or written by hand), grove leaves it untouched and logs `handoff note already exists at <path> (leaving it untouched)` on stderr.
- The `.planning/` directory is created if it doesn't already exist, so `--goal` works even if `create_dirs` has been reconfigured without it.
- `--goal` does not require `--open-claude` — it can be used on its own to stub out a handoff note for a worktree you plan to work in yourself.
- `--goal` requires `--new`; combining it with `--list` is a one-line error.

Example — a one-shot handoff to an agent:

```sh
grove worktree --new fix-auth --open-claude --goal "fix the expired-token redirect loop in the auth middleware" --json
```

This creates the worktree and session, seeds `.planning/HANDOFF.md` with that goal, and launches Claude in the `claude` window with the default kickoff message (which points it at `@.planning/HANDOFF.md`).

#### `--json`

With `--json`, `--new` prints a single JSON object to stdout instead of the plain path, and no other text touches stdout (human-readable logging still goes to stderr as usual):

```json
{"path": "/home/you/myrepo/.worktrees/myrepo-fix-auth", "branch": "sifatul/fix-auth", "created": true, "session": null, "session_created": false, "handoff_seeded": false, "claude_launched": false, "trust_prompt_accepted": false}
```

- `created` is `false` when the worktree already existed and was reused (idempotent re-run) rather than freshly created.
- `session` is the tmux session name when `--tmux` (or `--open-claude`) was passed and a session applies; it is `null` when neither was passed, or when tmux was requested but not on `PATH` (the session step is skipped).
- `session_created` is `true` only when a new tmux session was created; it is `false` when the session was reused, or when there is no session at all (`session` is `null`).
- `handoff_seeded` is `true` only when `--goal` was passed and a fresh `HANDOFF.md` was actually written; it is `false` when `--goal` was not passed, or when a handoff note already existed and was left untouched.
- `claude_launched` is `true` only when `--open-claude` was passed and grove actually typed the kickoff into the claude window; it is `false` when `--open-claude` was not passed, when tmux was unavailable, or when the double-launch guard found the pane already busy.
- `trust_prompt_accepted` is `true` only when the folder-trust watcher saw Claude Code's trust prompt and accepted it; it is `false` when no prompt appeared, when Claude was already past it, on timeout, or when the watcher was disabled (`trust_prompt_wait = 0`).

Example, e.g. with `--tmux` and a fresh session:

```json
{"path": "/home/you/myrepo/.worktrees/myrepo-fix-auth", "branch": "sifatul/fix-auth", "created": true, "session": "proj-myrepo-fix-auth", "session_created": true, "handoff_seeded": false, "claude_launched": false, "trust_prompt_accepted": false}
```

Example, e.g. the one-shot form above (`--open-claude --goal "..."`, fresh worktree and session):

```json
{"path": "/home/you/myrepo/.worktrees/myrepo-fix-auth", "branch": "sifatul/fix-auth", "created": true, "session": "proj-myrepo-fix-auth", "session_created": true, "handoff_seeded": true, "claude_launched": true, "trust_prompt_accepted": true}
```

### `grove worktree --list [--json]`

List the grove-managed worktrees for the current repo — those registered under `<main-repo-root>/.worktrees/`, read via `git worktree list --porcelain`. Because the root is resolved via `git rev-parse --git-common-dir`, `--list` returns the same set from the main checkout, any subdirectory, or inside a linked worktree. `--list` is mutually exclusive with `--new` and `--rm`; `--tmux`, `--open-claude`, and `--goal` apply only to `--new` (combining any of them with `--list` is a clear one-line error); running `grove worktree` with none of `--new`, `--list`, or `--rm` is an error.

`--list` is fleet-aware: for each worktree it also reports its tmux session (if any) and whether a Claude process looks busy in that session's `claude` window, so you can see at a glance what's already running before starting more work. Plain output is one worktree per line, tab-separated `<title>\t<branch>\t<path>\t<session>\t<claude>` (the branch is printed without its `refs/heads/` prefix), sorted by title:

```
add-tests	sifatul/add-tests	/home/you/myrepo/.worktrees/myrepo-add-tests	proj-myrepo-add-tests	idle
fix-auth	sifatul/fix-auth	/home/you/myrepo/.worktrees/myrepo-fix-auth	proj-myrepo-fix-auth	busy
old-spike	sifatul/old-spike	/home/you/myrepo/.worktrees/myrepo-old-spike	-	-
```

- The `session` column is the tmux session name when it is currently live, `-` otherwise.
- The `claude` column is `busy` when the claude window's pane is running a non-shell command (i.e. something — presumably Claude — is actively running), `idle` when that pane is sitting at a shell prompt, and `-` when there is no live session to check (or `tmux` itself is not on `PATH`).

If there are no grove-managed worktrees, stdout is empty (nothing is printed) and grove exits `0`, with an optional "no worktrees" notice on stderr. A worktree that was registered outside `.worktrees/` (e.g. via raw `git worktree add` elsewhere) is never listed, even though it's a perfectly valid git worktree.

With `--json`, stdout is a JSON array instead, with `session`/`session_active`/`claude_running` alongside each worktree's title, branch, and path:

```json
[
  {"title": "add-tests", "branch": "sifatul/add-tests", "path": "/home/you/myrepo/.worktrees/myrepo-add-tests", "session": "proj-myrepo-add-tests", "session_active": true, "claude_running": false},
  {"title": "fix-auth", "branch": "sifatul/fix-auth", "path": "/home/you/myrepo/.worktrees/myrepo-fix-auth", "session": "proj-myrepo-fix-auth", "session_active": true, "claude_running": true},
  {"title": "old-spike", "branch": "sifatul/old-spike", "path": "/home/you/myrepo/.worktrees/myrepo-old-spike", "session": null, "session_active": false, "claude_running": false}
]
```

- `session` is the tmux session name when it is live, `null` otherwise.
- `session_active` mirrors that as a boolean (`true` iff `session` is non-null).
- `claude_running` is `true` when the claude window's pane is running a non-shell command, `false` otherwise (including when there is no live session, or when the claude window itself can't be found — an unprobeable pane is treated as idle, not busy).

An empty list is printed as `[]` rather than nothing, so the output is always valid JSON.

When `tmux` is not on `PATH` at all, every worktree's `session`/`claude` columns are `-`/`-` (`null`/`false`/`false` in JSON) and `--list` still succeeds — the fleet-aware columns degrade gracefully rather than failing the command.

### `grove worktree --rm <title> [--force] [--json]`

Remove a grove-managed worktree, its tmux session, and its branch. `--rm` is mutually exclusive with `--new` and `--list`; `--tmux`, `--open-claude`, and `--goal` do not apply to `--rm` (passing any of them alongside it is a one-line error).

`<title>` is resolved to the same worktree dir, branch, and session names `--new` uses (`<main-repo-root>/.worktrees/<repo>-<title>`, `<branch_prefix><title>`, `<session_prefix><repo>-<title>`), and it must already be a registered git worktree there — `--rm` never removes an arbitrary path, so passing a title that was never created with `grove worktree --new` fails cleanly with "no grove-managed worktree registered at ...".

Removal happens in a fixed order, and only the first step can fail the whole command:

1. **Remove the worktree** (`git worktree remove`, mapped to `git worktree remove --force` under `--force`). Without `--force`, git itself refuses to remove a worktree with uncommitted or untracked changes, and that refusal is surfaced as-is — this is the only step whose failure exits the command non-zero.
2. **Kill the tmux session** `<session_prefix><repo>-<title>`, by exact name, only if it is currently live (never a pattern match). If `tmux` isn't on `PATH`, or no such session exists, this step is a no-op logged on stderr.
3. **Delete the branch** `<branch_prefix><title>` — merged-only (`git branch -d`) by default, or unconditionally (`git branch -D`) under `--force`. If the branch survives (not fully merged, or checked out elsewhere) or the delete otherwise fails, grove reports it on stderr but does **not** fail the command — the worktree and session are already gone by this point, so partial completion is reported honestly rather than rolled back or hidden.

> **IMPORTANT:** worktrees created by `grove worktree --new` almost always need `--rm --force`. Every worktree grove creates carries copied files that are untracked in that worktree by design — `.env`, `.env.*`, `CLAUDE.local.md` (from `copy_patterns`), and `.planning/HANDOFF.md` if you used `--goal` — and plain `git worktree remove` refuses to remove a worktree with untracked files, exactly like it refuses one with uncommitted changes. So the everyday cleanup command is:
>
> ```sh
> grove worktree --rm fix-auth --force
> ```
>
> `--force` also force-deletes the branch if it isn't fully merged (`git branch -D` instead of `-d`), so make sure the work is actually merged (or disposable) before reaching for it.

Plain stdout is exactly the removed worktree's path, same as `--new`:

```
/home/you/myrepo/.worktrees/myrepo-fix-auth
```

With `--json`:

```json
{"path": "/home/you/myrepo/.worktrees/myrepo-fix-auth", "removed": true, "session_killed": true, "branch_deleted": true}
```

- `removed` is always `true` when this object is emitted at all — a failure in step 1 exits the command with an error instead of printing JSON.
- `session_killed` is `true` only when a live session was found and killed; `false` when there was no session, or `tmux` isn't on `PATH`.
- `branch_deleted` is `true` only when the branch was actually deleted; `false` when it survived (unmerged without `--force`, or checked out elsewhere) — check stderr for why.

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
claude_command  = "claude-fable"
claude_fallback = "claude"
claude_window   = "claude"
kickoff_message = "/goal achieve the goal(s) in @.planning/HANDOFF.md"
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
| `claude_command` | Claude CLI `--open-claude` tries first. Resolved inside the tmux window's own interactive shell (via `command -v`), so this may be a shell alias — it does not need to be on grove's own `PATH`. Because it is interpolated **unquoted** into the launch line, it must be a single safe token (`[A-Za-z0-9._/-]+`); grove rejects any other value at config load, and an empty value falls back to the built-in default. |
| `claude_fallback` | Claude CLI used when `claude_command` doesn't resolve in that shell. Same single-token restriction and empty-value fallback as `claude_command`. |
| `claude_window` | Name of the tmux window `--open-claude` launches into. If a session doesn't have a window by this name, grove falls back to the session's last window and logs a notice. |
| `kickoff_message` | First message submitted to the Claude CLI on launch. Supports the placeholders `{title}`, `{branch}`, and `{path}`, substituted with the worktree's title, branch, and absolute path. |
| `trust_prompt_wait` | Seconds `--open-claude` watches the claude window for Claude Code's folder-trust prompt and auto-accepts it (default `15`). `0` disables the watcher. |
