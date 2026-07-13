# Grove v2 — Human Plan

## The goal

Make Grove feel like a small assistant for starting and managing development work—not a collection of flags you have to remember.

Most normal workflows should read naturally. Creating a project always names
its profile explicitly, so Grove never guesses where it belongs:

```sh
grove new api at work with go
grove new experiment at personal with py
grove work on fix-auth
grove launch codex on fix-auth to "fix the redirect loop"
grove status
grove open fix-auth
grove finish fix-auth
```

Your preferences live in the config file. Commands mostly describe what you want to do right now. `new` has no default profile; `at personal` or `at work` is required.

## Profiles and templates

Profiles answer: **where and how do I work?**

A `personal` or `work` profile can choose:

- Where projects are created
- Which tmux windows to prepare
- Branch and session naming
- Which GitHub user or organization receives published projects
- Whether repositories are private or public by default

Templates answer: **what kind of project is this?**

Grove will include simple templates for:

- `go` using the Go toolchain
- `ts` using Bun
- `py` using uv

Templates use safe command arrays rather than arbitrary shell scripts. Your own templates can also start known commands in named tmux windows—for example, a dev server—when you know that command exists in your project setup.

Profiles and templates remain separate, so we do not need combinations such as `work-go`, `work-ts`, `personal-go`, and so on.

## What the new commands do

### `grove new`

Creates a new project from beginning to end:

1. Creates the directory in the selected profile's location.
2. Initializes Git.
3. Runs the selected Go, Bun, uv, or custom template.
4. Creates the configured tmux session and windows.
5. Optionally creates a goal/handoff note.
6. Runs any explicitly configured window commands.

It never launches an agent automatically.

### `grove work on`

Starts a task in the current repository. It creates or reopens the worktree, prepares tmux, copies local environment files, and writes an optional goal.

Running the same command again safely reuses what already exists.

It never launches an agent automatically.

### `grove launch`

Explicitly launches the agent you choose in an existing project or worktree:

```sh
grove launch codex on fix-auth to "fix the redirect loop"
grove launch claude-fable on fix-auth to "review the implementation"
```

Agent choice is made on every launch. It is not stored in a profile or selected from the config file. Grove resolves the given agent name as an executable or shell alias inside tmux.

Different agents can run in separate windows in the same workspace. Grove refuses to type into an already-busy window for the same agent.

When already inside the target project or worktree, Grove can infer it:

```sh
grove launch codex to "continue the implementation"
```

Launching does not silently create a missing project or worktree; prepare it first with `new` or `work on`.

### `grove status`

Shows one fleet-wide view across personal and work project directories:

- Every discovered project
- Active worktrees and branches
- Tmux session state
- Whether an agent appears active

It performs a bounded scan of the immediate project directories. There is no daemon, database, or background indexing.

### `grove open`

Opens the tmux session for a project or task. Inside tmux it switches clients; outside tmux it attaches normally.

If two profiles contain a project with the same name, Grove asks for the profile explicitly:

```sh
grove open api at work
```

### `grove finish`

Safely cleans up a completed worktree, its tmux session, and its task branch. It refuses dangerous cleanup when work is uncommitted or an agent is still running unless force is explicitly requested.

It never deletes an entire project.

### `grove publish`

Publishes a newly created local project to GitHub:

- Selects the correct user or organization from the profile
- Uses private visibility by default unless configured otherwise
- Creates an initial commit when the repository has no commits
- Creates the GitHub repository, adds `origin`, and pushes

It refuses to operate when `origin` already exists. It does not create PRs or guess how an existing remote should be updated.

### `grove doctor`

Checks Grove's environment and explains problems without changing anything:

- Missing Git, tmux, GitHub CLI, or template tools
- Invalid or outdated config
- Unknown config keys and likely typos
- Missing profile directories
- Stale worktrees or orphaned sessions
- Missing or outdated agent skills

## How it will be built

### 1. Build the foundation

- Add profiles and templates to the configuration model.
- Extract the current worktree and tmux behavior into shared internal code.
- Isolate legacy Claude launching behind compatibility code and build the new explicit, agent-neutral launcher.
- Add the small parser for words such as `at`, `with`, `on`, and `to`.
- Lock existing command output and JSON behavior with compatibility tests.

### 2. Add the new experience

- Add `work`, `launch`, `finish`, `new`, `status`, `open`, `publish`, and `doctor`.
- Reuse the shared engine instead of maintaining old and new implementations separately.
- Test project creation, worktree lifecycle, tmux safety, templates, fleet scanning, and GitHub command construction without touching real GitHub repositories in tests.

### 3. Finish the release

- Update Grove's bundled agent skill and user documentation.
- Keep existing commands working as compatibility aliases.
- Add gentle deprecation notices without breaking scripts or JSON consumers.
- Run the full existing test suite plus an end-to-end test of the new workflow.

## Defaults for this release

- Grove never launches an agent as a side effect of `new` or `work`.
- Agents are always selected explicitly with `grove launch`.
- Agent selection and commands are not stored in profiles or new configuration.
- Existing Claude settings remain supported only by the legacy `--open-claude` command.
- GitHub repositories are private by default.
- A missing GitHub owner means the currently authenticated GitHub account.
- Built-in templates perform reliable initialization only.
- Built-in templates do not start speculative dev-server commands that may immediately fail.
- Custom templates may define tmux window commands, and Grove submits them automatically.
- `open` reports an unknown target rather than silently creating a new project or worktree.

## What is deliberately not included

- No giant collection of flags
- No TUI, daemon, database, or background watcher
- No arbitrary shell-script strings in templates
- No automatic PR creation, merging, force-pushing, or release automation
- No automatic deletion of complete project repositories
- No server-wide tmux cleanup; Grove only removes an exact session it owns
- No removal of existing Grove commands in this release

## Definition of done

The update is done when the natural commands work as described—including explicit multi-agent launching—old workflows remain compatible, the bundled skill understands the new interface, and the entire test suite passes.
