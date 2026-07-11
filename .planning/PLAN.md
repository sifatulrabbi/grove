# grove — dev workflow CLI

A personal Go CLI that scaffolds projects, prepares git worktrees, and spins up tmux sessions.

## Decisions (confirmed with user)

- Name: `grove`. Go module renamed to `github.com/sifatulrabbi/grove`.
- Worktree location: inside the repo — `<main-repo-root>/.worktrees/<repo>-<title>`, where `<repo>` is the basename of the main repo root. The main repo root is resolved via `git rev-parse --git-common-dir` (its parent), not `--show-toplevel`, so placement/naming/`--list` are stable whether grove runs in the main checkout, a subdirectory, or inside a linked worktree (`--show-toplevel` would return the linked worktree's own toplevel there). Since this lives inside the repo, grove ensures `.worktrees/` is ignored via the repo's local `.git/info/exclude` (never the tracked `.gitignore`) before creating a worktree, resolving the exclude file's location with the same `--git-common-dir` (which is a file, not a directory, inside a worktree checkout).
- Tmux: 4 named windows, all plain shells cwd'd to the worktree: `edit` (for nvim), `shell`, `server` (for dev server), `claude` (for claude code).
- Config: `~/.config/grove/config.toml` overrides built-in defaults; tool must work with no config file present.
- Agent launch: `--open-claude` types the Claude CLI invocation into the `claude` window's own interactive shell (`tmux send-keys -l` + a separate `Enter`), rather than starting it as a program argument to `tmux new-window`/`new-session`, because `claude_command` is commonly a shell alias invisible to `exec.LookPath` — only a real interactive shell can resolve it via `command -v`. A double-launch guard (probe `#{pane_current_command}`, only launch when it's a plain shell) makes repeated `--open-claude` runs safe.
- Cleanup: `grove worktree --rm <title> [--force]` tears down a worktree, its tmux session, and its branch, in that order, treating only the worktree removal itself as fatal to the command.

## Commands

### `grove new <name> [--work[=<company-slug>]]`

- Default: create `~/projects/<name>`.
- With `--work sequesto`: create `~/work/sequesto/repos/<name>`. `--work` with no value falls back to `default_company` from config; error with a clear message if neither is set.
- Creates the directory (error if it already exists and is non-empty), runs `git init`, creates an empty `README.md`.
- Prints the created path so it can be composed with `cd "$(grove new x)"`-style usage later; human-friendly log lines go to stderr, the final path to stdout.

### `grove worktree --new <title> [--tmux] [--open-claude] [--goal <text>] [--json]`

- Must run inside a git repo (any subdirectory, or inside a linked worktree). Resolve the MAIN repo root (and repo name) via `git rev-parse --git-common-dir` (its parent); the copy source is the CURRENT worktree's toplevel via `git rev-parse --show-toplevel` — these differ when run from inside a linked worktree.
- Title must be a valid slug (no spaces; validate and error otherwise).
- Worktree dir: `<main-repo-root>/.worktrees/<repo>-<title>` (where `<repo>` is the basename of the main repo root). If the worktree already exists, skip creation and reuse it (idempotent).
- Branch: `<branch_prefix><title>` → `sifatul/fix-auth`. If the branch already exists, `git worktree add <dir> <branch>`; otherwise `git worktree add <dir> -b <branch>` from current HEAD (the add runs from the current worktree's toplevel, so a new branch is based on the current HEAD).
- After creation, into the new worktree:
  - Copy files matching `copy_patterns` (default `.env`, `.env.*`, `CLAUDE.local.md`) from the CURRENT worktree's toplevel (not necessarily the main checkout — the freshest local files live where you ran the command, and the branch is created from the current HEAD anyway), scanning recursively but skipping `.git`, `node_modules`, `.worktrees`, and the `create_dirs` entries; preserve relative paths. Never overwrite files that already exist in the worktree. `.worktrees` is skipped so files copied into a previously created worktree (e.g. its own `.env`) are never re-scanned and copied into a new one; `.git` is skipped as a directory in the main checkout and is harmlessly ignored as a file when copying from a linked worktree.
  - Create dirs from `create_dirs` (default `.planning/`, `.tmp/`).
- `--tmux`: prepare (but never attach to) session `proj-<repo-name>-<title>` (prefix from config) with the 4 windows above, all starting in the worktree dir. If the session already exists, don't recreate — reuse it, no duplicate windows. grove never attaches or switch-clients; it prints a ready message on stderr with the `tmux attach` command and exits normally. If tmux isn't on `PATH`, skip the session step with a stderr notice and still exit 0 (the worktree itself is still created).
- `--goal "<text>"` (requires `--new`; independent of `--open-claude`): after the worktree exists, seed `<worktree>/.planning/HANDOFF.md` from an embedded template (`internal/templates`, `go:embed`, mirroring the skill precedent) with the `## Goal` section filled with the text and `## Current state`/`## Next steps`/`## Gotchas` left as placeholder prompts. The `.planning/` dir is created if absent. Never overwrites an existing `HANDOFF.md` — a pre-existing note is left untouched and reported on stderr. Seeding happens before tmux/launch so the note exists even if a later step fails.
- `--open-claude` (requires `--new`; implies `--tmux`): after the session is prepared, resolve the configured `claude_window` (default `claude`; falls back to the session's last window with a stderr notice if absent, or skips if the session has no windows), then guard against a double launch by probing `#{pane_current_command}` on that window — only proceed when the pane is sitting at a plain shell (`zsh`/`bash`/`sh`/`fish`/`dash`/`ksh`, login-dash prefix tolerated); otherwise log "claude already running in `<target>`" and skip (exit 0). When clear to launch, build the kickoff message from `kickoff_message` with `{title}`/`{branch}`/`{path}` substituted, single-quote-escape it (`'\''` idiom), and type one line via `tmux send-keys -l` (`if command -v <claude_command> >/dev/null 2>&1; then <claude_command> '<msg>'; else <claude_fallback> '<msg>'; fi`) followed by a separate `send-keys ... Enter`. The availability check runs inside the window's own interactive shell (not `exec.LookPath` in the grove process) specifically so `claude_command` can be a shell alias. If tmux is absent, the session step (and therefore the launch) is skipped exactly as with plain `--tmux`. After sending the launch line, a folder-trust watcher polls the window's pane with `tmux capture-pane` for up to `trust_prompt_wait` seconds (default 15; `0` disables it): if it sees Claude Code's exact folder-trust marker (`Yes, I trust this folder`) it presses Enter once to accept (logging `accepted claude folder-trust prompt`), if it sees Claude already running it exits immediately, and on timeout it sends nothing. It never sends a key without the exact marker match — auto-trust is safe only because the target is a worktree grove created from the user's own repo, and must never generalize to other prompts. Reported as `trust_prompt_accepted` in `--json`.
- Default stdout is exactly the worktree path (unchanged). With `--json`, stdout is a single JSON object instead, and nothing else touches stdout: `{"path": "...", "branch": "...", "created": true|false, "session": "proj-<repo>-<title>"|null, "session_created": true|false, "handoff_seeded": true|false, "claude_launched": true|false, "trust_prompt_accepted": true|false}`. `created` is `false` when the worktree already existed and was reused. `session` is `null` when neither `--tmux` nor `--open-claude` was passed, or tmux is absent from `PATH` (session step skipped); `session_created` is `false` whenever the session was reused or there is no session at all. `handoff_seeded` is `true` only when `--goal` was passed and a fresh note was written (not when one already existed). `claude_launched` is `true` only when `--open-claude` was passed, a session exists, and the double-launch guard let the send-keys through. `trust_prompt_accepted` is `true` only when the folder-trust watcher saw Claude Code's trust prompt and auto-accepted it. Stderr logging is unchanged either way.

### `grove worktree --list [--json]`

- Lists the current repo's grove-managed worktrees: those registered under `<main-repo-root>/.worktrees/` (resolved via `--git-common-dir`, so the same set is returned from the main checkout, a subdirectory, or inside a linked worktree), sourced from `git worktree list --porcelain` via a `gitx` helper (`ListManagedWorktrees`) that filters to that path prefix and strips the `refs/heads/` prefix from each branch. A worktree registered outside `.worktrees/` (e.g. via raw `git worktree add` elsewhere) is never listed even though it's a valid git worktree.
- `--list` is mutually exclusive with `--new` and `--rm` (clear one-line error if combined); `--tmux`/`--open-claude`/`--goal` apply only to `--new`, so combining any of them with `--list` is rejected with a clear one-line error rather than silently ignored; `worktree` with none of `--new`/`--list`/`--rm` errors, since there is nothing to do.
- Fleet-aware: for each worktree, probe tmux once per invocation (`tmuxx.Available()`) and, per worktree, whether session `<session_prefix><repo>-<title>` is live and (if so) whether its `claude_window` pane is running a non-shell command. When tmux is absent, every worktree's session/claude info is the empty case and the command still succeeds.
- Default output: one worktree per line on stdout, tab-separated `<title>\t<branch>\t<path>\t<session>\t<claude>`, sorted by title. `<session>` is the session name or `-`; `<claude>` is `busy` (non-shell pane command), `idle` (shell), or `-` (no session/tmux absent). An empty list prints nothing to stdout (an optional "no worktrees" notice may go to stderr) and exits `0`.
- With `--json`: stdout is a JSON array of `{"title": "...", "branch": "...", "path": "...", "session": "..."|null, "session_active": true|false, "claude_running": true|false}`; an empty list prints `[]` rather than nothing, so the output is always valid JSON.

### `grove worktree --rm <title> [--force] [--json]`

- Mutually exclusive with `--new` and `--list`; `--tmux`/`--open-claude`/`--goal` do not apply (error if combined). `--force` is only valid with `--rm`.
- Resolves `<title>` to the exact same worktree dir/branch/session names `--new` uses. The dir must already be a registered git worktree (`IsRegisteredWorktree`, same check `--new` uses to detect reuse) — otherwise a clean error ("no grove-managed worktree registered at ..."), never an arbitrary-path removal.
- Order of operations, only step 1 fatal to the command:
  1. `git worktree remove` (mapped to `--force` under `--force`). Without `--force`, git itself refuses a dirty (uncommitted or untracked) worktree and that refusal is surfaced unchanged.
  2. Kill tmux session `<session_prefix><repo>-<title>` by exact name, only if live; a no-op (logged) if tmux is absent or no such session exists.
  3. Delete branch `<branch_prefix><title>` — `git branch -d` (merged-only) by default, `-D` (unconditional) under `--force`. A surviving branch (unmerged, or checked out elsewhere) is reported on stderr but does not fail the command — the worktree and session are already gone.
- Because every grove-created worktree carries untracked copied files (`.env`, `.env.*`, `CLAUDE.local.md` from `copy_patterns`, plus `.planning/HANDOFF.md` if `--goal` was used), plain `git worktree remove` almost always refuses without `--force` — `--rm --force` is the realistic everyday form of this command, not an edge case.
- stdout: the removed worktree path, unchanged from `--new`. With `--json`: `{"path": "...", "removed": true, "session_killed": true|false, "branch_deleted": true|false}` — `removed` is always `true` when emitted (a step-1 failure exits with an error instead). Every action logged to stderr regardless of `--json`.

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
claude_command  = "claude-fable"
claude_fallback = "claude"
claude_window   = "claude"
kickoff_message = "/goal achieve the goal(s) in @.planning/HANDOFF.md"
```

`~` in paths is expanded. Unknown keys are ignored. `kickoff_message` supports the `{title}`, `{branch}`, and `{path}` placeholders, substituted with the worktree's title, branch, and absolute path at launch time.

## Stack & layout

- Go 1.26, cobra for the command tree, BurntSushi/toml for config. Shell out to `git` and `tmux` binaries (no libgit2/go-git — behavior must match the user's git exactly).

```
main.go
cmd/              root.go, new.go, worktree.go, skill.go
internal/config/  load + defaults + tilde expansion (incl. claude_*/kickoff_message keys)
internal/gitx/    repo detection, branch checks, worktree add/remove, branch delete, local exclude (.git/info/exclude) handling
internal/tmuxx/   session/window creation, pane inspection, send-keys (no attach; grove never connects the user)
internal/fsx/     pattern-based copy
internal/templates/  handoff.md (go:embed) + RenderHandoff, seeded by --goal
skills/            skills.go (go:embed of grove/SKILL.md), grove/SKILL.md (the shipped skill itself)
```

## Verification

- Unit tests for config loading/defaults, slug validation, copy-pattern matching.
- End-to-end: build the binary, create a scratch git repo with `.env`, `.env.local`, `CLAUDE.local.md` and a nested `.env`, run `grove worktree --new test-title`, assert dir/branch/copied files/created dirs; re-run to confirm idempotency. Tmux path verified with `tmux ls` in a detached session.
- `.git/info/exclude` handling: line added when missing, not duplicated across repeated runs, file (and its `info/` parent) created when absent, and `git status --porcelain` in the source repo shows nothing for `.worktrees/` after a run. Also verified: a pre-existing `.worktrees/<other>/.env` from an earlier worktree is never copied into a newly created one.
- `--list`: empty repo produces empty stdout; after creating worktrees both are listed with correct title/branch/path, sorted by title; a worktree registered via raw `git worktree add` outside `.worktrees/` is never listed; `--json` output is a valid JSON array (`[]` when empty).
- `--new --json`: fresh create (`created: true`) vs. reuse (`created: false`); with `--tmux` and a fake tmux stub (`session` set, `session_created: true`) vs. `--tmux` with tmux absent from `PATH` (`session: null`, `session_created: false`, still exits `0`); stdout is exactly one line of valid JSON with no other output.
- `--new`/`--list`/`--rm` mutual exclusion and the no-flag case all produce a clear one-line error; `--tmux`/`--open-claude`/`--goal` combined with `--list`, and `--force` without `--rm`, are each rejected too.
- `grove skill install`: a fresh fake `$HOME` gets both targets created with content exactly matching the embedded skill, parent dirs created (including `~/.agents/skills`), stdout is the two paths; a second run reports both up to date and leaves the files unchanged; tampering with one target gets it "updated" (content restored) while the other stays "up to date"; a pre-existing `~/.agents/skills` that is a plain file (not a directory) produces a clean one-line error with no partial write, while the already-installed `~/.claude` target is unaffected. Bare `grove skill` (no subcommand) errors.
- `--open-claude`: fake-tmux-backed tests assert the exact literal send-keys line (command/fallback, single-quote escaping of a message containing an embedded quote, `{title}`/`{branch}`/`{path}` substitution with a title containing a dot) plus a separate Enter; a busy pane (fake tmux `pane_current_command` set to e.g. `node`) is skipped with `claude_launched: false` and no send-keys at all; re-running against an idle-then-busy pane launches exactly once across both runs; tmux absent skips gracefully with `claude_launched: false`; `--open-claude`/`--goal` without `--new` each error.
- `--goal`: fresh seed writes `HANDOFF.md` containing the goal text and the `## Goal`/`## Current state`/`## Next steps`/`## Gotchas` headings with `handoff_seeded: true`; a second run with a different goal against an already-seeded (even hand-edited) note leaves it byte-for-byte untouched with `handoff_seeded: false`.
- `--rm`: clean teardown (worktree gone, exact tmux session killed via fake tmux, merged branch deleted, all three JSON fields `true`); a dirty (uncommitted tracked-file change) worktree is refused without `--force` and succeeds with it; an unmerged branch survives plain `--rm` (`branch_deleted: false`, worktree/session still removed) and is force-deleted under `--force`; an unregistered title errors cleanly without touching git; tmux absent still removes the worktree/branch (`session_killed: false`).
- Fleet-aware `--list`: a live session with an idle claude pane reports `idle`/`claude_running: false`; a busy pane (fake tmux `pane_current_command` set to a non-shell) reports `busy`/`claude_running: true`; tmux entirely absent reports `-`/`null`/`false` for every worktree and the command still succeeds.
