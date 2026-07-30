---
name: grove
description: Create Grove projects, prepare task worktrees and tmux sessions, explicitly launch selected agents, inspect workspace inventory, publish projects, and safely finish work. Use when the user asks to scaffold a project, prepare or reopen a task workspace, launch an agent in one, inspect Grove-managed work, or clean it up. Require explicit confirmation before creating, force-removing, or publishing.
---

# Grove workspace workflow

Grove separates preparation from execution:

```sh
grove work on fix-auth to "fix the redirect loop"
grove launch opencode with "opencode run" on fix-auth
```

`grove new` and `grove work` **never launch agents**. Agent choice is always explicit with `grove launch`; it is never read from a profile or config default.

Stay in the current working directory unless the user asks otherwise. Let Grove create and resolve workspaces rather than manually recreating its Git/tmux operations.

## Core commands

```text
grove new NAME at PROFILE [with TEMPLATE] [to GOAL] [--json]
grove work [on] TASK [to GOAL] [at PROFILE] [--branch BRANCH] [--dry-run] [--json]
grove launch AGENT [with COMMAND] [on TARGET] [at PROFILE] [to MESSAGE] [--json]
grove list [--current] [--json]
grove open NAME [at PROFILE]
grove finish TASK [--force] [--json]
grove publish [--public | --private] [--json]
grove doctor [--json]
grove config show [at PROFILE] [--json]
grove usage
grove skill install
```

## Prepare a new project

Ask for and confirm the project name, profile, optional template, and optional goal. The profile is mandatory; do not omit `at PROFILE` or infer it from `default_profile`.

```sh
grove new api at work with go
grove new dashboard at personal with ts to "build the first view"
```

Built-in templates are `go`, `ts` (Bun), and `py` (uv). Creation initializes Git, applies the template's direct argv setup steps, prepares configured directories and a detached tmux session, and optionally seeds `.planning/HANDOFF.md`. Configured template window commands start only in idle panes; missing tmux does not prevent project creation. It stops before agent launch. Add `--json` when a structured result is needed.

## Prepare or reopen task work

Preflight with `grove list --current`, choose a slug-like task title, and get confirmation before creating a new worktree.

```sh
grove work on fix-auth to "fix the expired-token redirect loop"
```

The `on` word is optional, but prefer it in human-facing instructions. `at PROFILE` is optional because an existing repository normally resolves its profile. The command is idempotent and returns the prepared path.

The task worktree is created under `<main-repo>/.worktrees/`, on the configured branch prefix. Configured local files are copied without overwriting existing destination files, configured directories are created, and `.worktrees/` is added to the repository-local Git exclude. Add `--json` for structured output.

For an existing teammate or review branch, pass the exact branch instead of letting Grove mint a prefixed branch:

```sh
grove work on review-auth --branch nahiyan/fix-auth --dry-run
grove work on review-auth --branch nahiyan/fix-auth
```

Grove fetches the exact upstream ref, creates a tracking local branch when needed, and safely fast-forwards a behind local branch. It refuses missing, ahead, diverged, or already-checked-out explicit branches. Never replace a failed explicit adoption with a conventional task branch: that can silently omit the teammate's commits. Conventional creation also fails when same-leaf branches exist under other namespaces; inspect the candidates before considering `--force-new-branch`.

Use `--dry-run` to inspect branch resolution, copied files, directories, handoff, session, and windows without changing Git, files, or tmux. Use `grove config show [at PROFILE]` when effective inherited configuration is unclear.

## Launch an agent explicitly

After preparation, launch exactly the agent requested by the user:

```sh
grove launch codex on fix-auth
grove launch opencode with "opencode --resume" on fix-auth
grove launch codex on fix-auth to "implement the redirect fix"
grove launch opencode with "opencode run" on fix-auth to "triage the PRs"
grove launch claude-fable on fix-auth to "review the implementation"
```

Each agent name is a validated identity that maps to a separate `agent-<name>` window, so several different agents can work in the same project/task. The launch command defaults to the agent name and lets the target tmux window's interactive shell resolve it directly, including aliases and custom shell command resolvers. Use `with COMMAND` for an arbitrary shell command such as `opencode --resume`. `to MESSAGE` is optional; Grove appends it as one safely quoted argument only when supplied. Grove refuses to type into a busy window. Do not add or suggest agent settings in profiles.

When already inside a discovered Grove workspace, the target may be inferred:

```sh
grove launch codex to "inspect the current project"
```

Use `on TARGET at PROFILE` to disambiguate same-named projects. Never type launch commands with raw tmux when `grove launch` can target the workspace safely.

`grove launch` also accepts `--json`. The target is resolved from a current-repository task first, then a project in the configured profile fleet; `at PROFILE` applies to project matching and requires an explicit `on TARGET`.

## Inspect and open

Use `grove list` to see projects, worktrees, sessions, and `agent-*` state across the fleet. Use `grove list --current` to limit the result to the enclosing Git repository; it errors outside Git. Use `grove open NAME [at PROFILE]` to attach/switch to the resolved exact session. `work`, `open`, and `launch` add missing configured base windows while preserving existing panes and extra windows. Report the path/session and what Grove did. `grove list` accepts `--json`; `grove open` does not.

`grove usage` prints the embedded complete guide from any directory. `grove skill install` installs that same embedded skill to `~/.claude/skills/grove/SKILL.md` and `~/.agents/skills/grove/SKILL.md`; matching files are left untouched and outdated files are updated.

## Finish safely

Start without force:

```sh
grove finish fix-auth
```

If it refuses, inspect the exact worktree with `git -C <path> status`. Before `grove finish fix-auth --force`, explain that uncommitted files and an unmerged branch may be destroyed, then obtain explicit user confirmation. Never infer consent from a general cleanup request.

Grove deletes a branch only when repository-local provenance proves Grove created that exact branch. Adopted, unknown, detached, and re-branched workspaces keep their branches even under `--force`; do not bypass that ownership boundary with manual Git deletion unless the user separately and explicitly requests it.

Grove cleanup is limited to the exact owned task session. **Never run `tmux kill-server`. Never kill sessions by wildcard, prefix, loop, or broad/pattern cleanup.** If exact ownership cannot be established, stop and ask.

## Publish safely

`grove publish` may create an initial commit, create a GitHub repository, set `origin`, and push. Before running it:

1. Confirm the user wants the external GitHub change.
2. Confirm the resolved owner and `private`/`public` visibility.
3. Check what would enter an automatic initial commit when the repo has no commits.

Then run `grove publish`, optionally with the explicitly approved `--public` or `--private` override. Do not publish when `origin` already exists; Grove intentionally refuses that case.

## Doctor and compatibility

`grove doctor` is read-only. It may identify missing tools, config problems, stale worktree registrations, orphan exact session names, and installed-skill issues, but it never fixes, prunes, installs, or kills anything. Use `--json` for a structured report.

Prefer the v2 commands above. `grove worktree --new/--list/--rm`, `grove new NAME --work[=company]`, and legacy Claude configuration remain only for compatibility. Legacy `--open-claude` behavior must not be treated as a default-agent mechanism for v2.

## Handoff guidance

Use `to GOAL` for a concise new handoff. If richer context is genuinely needed, write `<workspace>/.planning/HANDOFF.md` without overwriting an existing handoff, covering:

- the goal and definition of done;
- verified current state;
- ordered next steps;
- relevant files and constraints;
- validation commands and known pitfalls.

An agent starting in a workspace with `.planning/HANDOFF.md` should read it before changing code.
