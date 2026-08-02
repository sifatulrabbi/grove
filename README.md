# grove

Grove is a small, personal dev-workflow CLI for creating projects, preparing task worktrees, and organizing them in tmux.

Its command language is intentionally compact:

```sh
grove new ledger at personal with go
grove work on fix-auth to "fix the redirect loop"
grove launch opencode with "opencode run" on fix-auth
grove list --current
grove finish fix-auth
```

`new` and `work` prepare workspaces. They **never launch an agent**. Agent choice is always explicit with `grove launch`, is never stored in a profile, and can vary from one launch to the next.

## Install

Grove requires Go 1.26+ and `git`. Tmux is needed for workspace sessions and agent launches; GitHub CLI (`gh`) is needed only for publishing.

```sh
go install github.com/sifatulrabbi/grove@latest
grove skill install
```

The second command installs Grove's bundled agent skill for Claude Code and other compatible agents.

## Everyday commands

```text
grove new NAME at PROFILE [with TEMPLATE] [to GOAL]
grove work [on] TASK [to GOAL] [at PROFILE] [--branch BRANCH] [--dry-run]
grove launch AGENT [with COMMAND] [on TARGET] [at PROFILE] [to MESSAGE]
grove list [--current]
grove open NAME [at PROFILE]
grove finish TASK [--force]
grove publish [--public | --private]
grove doctor
grove config show [at PROFILE]
grove usage
```

Examples:

```sh
# A new Bun/TypeScript project under the work profile
grove new dashboard at work with ts

# A task worktree and handoff, without starting an agent
grove work on fix-auth to "fix the expired-token redirect loop"

# Fetch and adopt a teammate's exact branch, without silently forking it
grove work on review-auth --branch nahiyan/fix-auth

# Preview the resolved branch, files, directories, session, and windows
grove work on review-auth --branch nahiyan/fix-auth --dry-run

# Different agents in separate windows of the same workspace
grove launch codex on fix-auth
grove launch opencode with "opencode --resume" on fix-auth
grove launch codex on fix-auth to "implement the fix"
grove launch opencode with "opencode run" on fix-auth to "triage the PRs"
grove launch claude-fable on fix-auth to "review the implementation"

# From inside a known Grove project/worktree, the target is inferred
grove launch codex to "run the tests and explain any failures"
```

Each selected agent identity gets a dedicated `agent-<name>` tmux window. The command defaults to that identity and is resolved directly by the tmux window's interactive shell, including aliases and custom shell command resolvers; `with COMMAND` supplies an arbitrary shell command. `to MESSAGE` is optional, and when present Grove safely appends the message as one argument. Grove refuses to type into a busy agent window.

`grove list` shows the global project fleet in narrow, vertical item blocks. Use `grove list --current` inside a Git checkout, subdirectory, or linked worktree to show only that repository and its managed worktrees. `--json` preserves the structured fleet output.

`grove work --branch` fetches the exact upstream branch before preparing the worktree. It creates a tracking local branch when needed, safely fast-forwards a behind local branch, and refuses missing, ahead, diverged, or already-checked-out branches. Without `--branch`, Grove warns about same-leaf branches under other namespaces instead of silently creating a plausible but unrelated fork; `--force-new-branch` is the explicit override.

## Profiles and templates

Profiles describe **where and how a workspace is prepared**: root directory, branch prefix, copied local files, tmux windows, and GitHub publishing defaults. Templates describe **what a new project contains** through direct argv steps and optional tmux-window commands.

Built-in profiles are `personal` and `work`. Built-in templates are:

- `go` — `go mod init {name}`
- `ts` — `bun init -y`
- `py` — `uv init --name {name} .`

`grove new` deliberately requires `at PROFILE`; `default_profile` is used only when another command must resolve an existing repository. Agent names and launch messages do not belong in configuration.

Run `grove usage` to read the complete guide with terminal-friendly Markdown
formatting, or see [docs/USAGE.md](docs/USAGE.md) for the same documentation.
Use `grove config show` to inspect the fully resolved profile before preparing work.
For opt-in real Git, worktree, tmux, and GitHub integration tests, see
[docs/REAL_SANDBOX.md](docs/REAL_SANDBOX.md).

## Safety

- `grove finish TASK` removes only a registered Grove worktree and its exact owned tmux session. It deletes a branch only when repository-local provenance proves Grove created that exact branch; adopted, unknown, detached, and re-branched workspaces keep their branches. Without `--force`, dirty worktrees, unmerged Grove-created branches, and busy `agent-*` windows are protected.
- `grove publish` can create an initial commit, create a GitHub repository, add `origin`, and push. Check the selected profile's owner and visibility before running it.
- Grove must never kill the tmux server. Session cleanup is limited to the exact session owned by the selected project/task—never a prefix, wildcard, or broad cleanup.
- Copied files such as `.env` and `.env.local` (matched by `.env.*`) are point-in-time copies. Existing destination files are not overwritten.
- `.worktrees/` is ignored through the repository-local `.git/info/exclude`; Grove does not edit the tracked `.gitignore`.

## Legacy compatibility

The original `grove worktree --new/--list/--rm` interface and its Claude-specific flags remain available for existing scripts. `grove new NAME --work[=company]` also remains as a scaffold-only compatibility form. New usage should prefer the intent-oriented commands above.
