# Grove usage

Grove separates workspace preparation from agent launching:

```sh
grove work on fix-auth
grove launch opencode with "opencode run" on fix-auth
```

`new` and `work` never start an agent. Profiles and templates never select one. This makes it natural to prepare a workspace without an agent, or use several agents on the same work under separate `agent-*` tmux windows.

## Commands

### `grove new NAME at PROFILE [with TEMPLATE] [to GOAL] [--json]`

Create a new repository at `<profile-root>/<name>` and prepare its detached tmux workspace. The profile is mandatory: project creation never silently falls back to `default_profile`.

```sh
grove new notes at personal
grove new api at work with go
grove new dashboard at work with ts to "build the first dashboard view"
```

The preparation pipeline is:

1. Create the directory, initialize Git, and create `README.md`.
2. Run the selected template's setup steps, if `with TEMPLATE` was given.
3. Create the profile's scaffold directories.
4. Seed `.planning/HANDOFF.md` when `to GOAL` is present, without overwriting an existing handoff.
5. Create or reuse the project's detached tmux session and start configured template window commands when their panes are idle.

Template setup commands are argv arrays executed directly—never shell strings. A required step stops preparation; an optional step logs its failure and continues. If tmux is unavailable, project creation still succeeds and session preparation is skipped.

Plain stdout is the created path. `--json` reports the path, profile, template, steps, handoff, session, and started windows. Human-readable progress goes to stderr.

This command does **not** launch an agent. Use `grove launch` afterward when wanted.

### `grove work [on] TASK [to GOAL] [at PROFILE] [--branch BRANCH] [--dry-run] [--json]`

Create or reuse a task worktree in the current Git repository and prepare its detached tmux session.

```sh
grove work fix-auth
grove work on fix-auth
grove work on fix-auth to "fix the redirect loop"
grove work on fix-auth at work
grove work on review-auth --branch nahiyan/project-context-for-nova
grove work on review-auth --branch origin/nahiyan/project-context-for-nova --dry-run
```

Without `--branch`, the worktree lives at `<main-repo>/.worktrees/<repo>-<task>` on branch `<branch-prefix><task>`. Before creating it, Grove checks local and known remote-tracking branches for the same leaf name under a different namespace. A match fails with candidates and suggested commands instead of silently creating a plausible but unrelated fork. Use `--force-new-branch` only when that conventional branch is genuinely intended.

With `--branch`, Grove adopts the exact branch instead of applying the profile prefix:

1. Resolve the remote from an explicit `REMOTE/BRANCH`, the local branch's upstream, `origin`, or the repository's sole remote.
2. Fetch only that exact upstream ref without tags.
3. Create a tracking local branch when the upstream exists and the local branch does not.
4. Fast-forward a safely behind local branch to the fetched commit.
5. Refuse when the branch is missing both locally and upstream, checked out elsewhere, ahead, diverged, or resolves to a different upstream commit.

Explicit adoption never creates a missing branch. If the branch exists only locally, Grove may adopt it and reports that no upstream was found. Under `--json`, branch failures include a stable code, candidate refs, and suggested commands.

Grove copies configured local files without overwriting existing ones, creates configured directories, and locally excludes `.worktrees/` through `.git/info/exclude`. A default pattern such as `.env.*` includes `.env.local`.

The profile is inferred from the current repository; `at PROFILE` overrides it. `to GOAL` seeds the same non-overwriting handoff used by `new`. Re-running the command safely reuses the worktree/session and adds any missing configured tmux windows without disturbing existing panes or extra windows.

`--dry-run` resolves the same branch policy and reports the path, branch disposition, source ref, commit, fetch/fast-forward intent, copied files, directories, handoff, session, and windows. It does not fetch, create refs or worktrees, edit excludes, copy files, seed a handoff, or touch tmux.

This command also never launches an agent.

### `grove launch AGENT [with COMMAND] [on TARGET] [at PROFILE] [to MESSAGE] [--json]`

Explicitly launch the chosen agent in an existing Grove project or task workspace.

```sh
grove launch codex on fix-auth
grove launch opencode with "opencode --resume" on fix-auth
grove launch codex on fix-auth to "implement the redirect fix"
grove launch opencode with "opencode run" on fix-auth to "triage the PRs"
grove launch claude-fable on fix-auth to "review the change"
grove launch codex on dashboard at work to "add authentication"
```

When run from inside a discovered project/worktree, `on TARGET` may be omitted:

```sh
grove launch codex to "inspect this project"
```

`on TARGET` first resolves a task in the current repository, then a project in the profile fleet. Use `at PROFILE` to disambiguate same-named projects. `at` requires an explicit `on` target.

The agent name is a validated, stable identity for the `agent-<agent-name>` window and list reporting. By default it is also the command resolved directly by the target tmux window's interactive shell, so aliases and custom shell command resolvers work without a separate executable lookup. Use `with COMMAND` to provide any shell command, including flags. `to MESSAGE` is optional; when present, Grove appends it as one safely single-quoted argument. With no message, Grove launches only the default agent command or the exact command supplied with `with`. Grove checks that the pane is idle and refuses to type over a busy process. Different agent names therefore use different windows:

```text
agent-codex
agent-claude-fable
```

There is no default agent and no agent setting in profiles or templates.

### `grove list [--current] [--json]`

Show projects and managed worktrees, including live sessions and discovered `agent-*` windows. The plain format uses vertical item blocks with labeled details so it remains readable in narrow terminals. `--json` returns structured fleet rows with the same fields.

By default, scanning is global and bounded to direct repository children of profile roots plus the current repository. Use `--current` to include only the enclosing Git repository and its managed worktrees. Current-repository detection works from the main checkout, its subdirectories, and linked worktrees; outside a Git repository, `--current` returns an error. Grove does not use a daemon or state database.

### `grove open NAME [at PROFILE]`

Resolve a project or current-repository task, reconcile any missing configured windows in its tmux session, then switch the current tmux client or attach from outside tmux. Existing panes and extra windows are preserved. Use `at PROFILE` when project names are ambiguous. `grove launch` performs the same reconciliation before preparing its agent window.

### `grove finish TASK [--force] [--json]`

Remove a registered task worktree and its exact Grove-owned tmux session. Grove deletes the branch only when repository-local provenance proves that Grove created that exact branch for this worktree. Adopted branches, missing or corrupt provenance, detached worktrees, and worktrees switched to another branch are removed without deleting the branch.

Without `--force`, Git protects dirty/untracked worktrees and unmerged branches, and Grove refuses while an `agent-*` window is busy. Because Grove worktrees commonly contain copied untracked files, force may eventually be needed—but inspect first:

```sh
git -C /path/to/worktree status
grove finish fix-auth --force
```

`--force` may destroy uncommitted work and delete an unmerged Grove-created branch. It does not turn an adopted or unknown branch into a deletable branch. Get explicit confirmation before using it.

Grove targets only the exact session derived for this task. It must never run `tmux kill-server`, kill by prefix, or perform wildcard tmux cleanup.

### `grove publish [--public | --private] [--json]`

Publish the current local repository through authenticated GitHub CLI. Grove refuses when `origin` already exists. If the repository has no commits, it stages the current files and creates an `Initial commit`, then creates the GitHub repository, sets `origin`, and pushes.

Visibility and owner come from the resolved profile. `--public` or `--private` overrides visibility for one invocation. An empty owner means the account authenticated in `gh`.

This changes local history and external GitHub state. Confirm the intended owner, visibility, and files before running it.

### `grove doctor [--json]`

Run read-only checks for required tools, configuration, profile roots, template executables, installed Grove skills, stale registered worktrees, and orphan Grove session names. Doctor reports pass/warn/fail and never fixes, prunes, installs, or kills anything.

### `grove config show [at PROFILE] [--json]`

Show the fully resolved profile used for the current repository, or the explicitly selected profile. The output includes inherited root, branch prefix, copy patterns, created directories, session prefix, tmux windows, and publish settings. This is read-only and is useful before `work`, `new`, or `publish` when effective defaults are unclear.

```sh
grove config show
grove config show at work --json
```

### `grove usage`

Show this complete guide with terminal-friendly Markdown formatting. The guide is embedded in the Grove binary, so the command works from any directory without needing a source checkout. Redirected output is the original Markdown, which makes commands such as `grove usage | less` and `grove usage > grove-usage.md` work cleanly.

### `grove skill install`

Install the embedded Grove skill into:

```text
~/.claude/skills/grove/SKILL.md
~/.agents/skills/grove/SKILL.md
```

Existing current copies are left unchanged; missing or outdated copies are written.

## Configuration

Grove reads `~/.config/grove/config.toml`, or `$XDG_CONFIG_HOME/grove/config.toml`. The file is optional.

Profiles describe workspace policy; templates describe project scaffolding. Keep them independent so `work`/`personal` and `go`/`ts`/`py` compose freely.

```toml
default_profile = "personal"

[defaults]
branch_prefix = "sifatul/"
copy_patterns = [".env", ".env.*", "CLAUDE.local.md"]
create_dirs = [".planning", ".tmp"]
session_prefix = "proj-"
tmux_windows = ["edit", "shell", "server"]

[defaults.publish]
visibility = "private"

[profiles.personal]
root = "~/projects"

[profiles.work]
root = "~/work/acme/repos"
branch_prefix = "sifatul/"

[profiles.work.publish]
owner = "acme-inc"

[templates.web]
steps = [
  { argv = ["bun", "init", "-y"] },
  { argv = ["bun", "add", "typescript"], optional = true },
]

[templates.web.windows]
server = ["bun", "run", "dev"]
```

### Profiles

Every profile requires a `root`. Other fields inherit from `[defaults]`:

| Key                  | Purpose                                                                                                          |
| -------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `branch_prefix`      | Prefix for branches created by `grove work`.                                                                     |
| `copy_patterns`      | Filename globs copied into new task worktrees.                                                                   |
| `create_dirs`        | Directories created in projects/worktrees.                                                                       |
| `session_prefix`     | Prefix for exact Grove tmux session names. Give profiles distinct prefixes if same-named projects could collide. |
| `tmux_windows`       | Base non-agent windows prepared for each workspace.                                                              |
| `publish.owner`      | GitHub account/organization; empty uses authenticated `gh` account.                                              |
| `publish.visibility` | `private` or `public`; defaults to `private`.                                                                    |

`default_profile` helps commands resolve an existing repository outside all configured roots. It does not remove the explicit `at PROFILE` requirement from `grove new`.

Agent choice is intentionally absent. Do not put `agent`, `claude`, `codex`, or launch-message settings in profiles.

### Templates

Grove includes `go`, `ts` (Bun), and `py` (uv). A custom template of the same name replaces the built-in one.

- `steps` run once while creating a new project.
- `optional = true` makes a failed step log and continue.
- `windows` maps an existing profile tmux window to a command started after the session is ready.
- Every command is an argv array. Shell command strings, pipes, redirects, and interpolation are not supported.
- `{name}` and `{path}` are replaced independently inside each argv token.

## Legacy compatibility

Existing scripts may continue using:

```text
grove new NAME --work[=company]
grove worktree --new/--list/--rm ...
```

The `new --work` form remains scaffold-only. The old worktree command keeps its flag-based tmux, goal, JSON, and Claude-launch behavior and its legacy output contracts.

Legacy flat configuration keys still fill v2 defaults where applicable. Claude-specific keys (`claude_command`, `claude_fallback`, `claude_window`, `kickoff_message`, and `trust_prompt_wait`) affect only the legacy `--open-claude` path; they never select an agent for `grove launch`. `grove doctor` reports legacy and unknown keys to help migration.
