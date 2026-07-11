---
name: grove
description: Prepare a new git worktree (and optional tmux session) for the current repo using the grove CLI, optionally writing a handoff note and auto-launching a Claude session inside the tmux session to do the work. Also handles cleanup of finished worktrees via grove worktree --rm. Use when the user asks to prepare/create a new worktree, spin up a workspace for a task or branch, hand off current work to a new worktree, launch an agent on a task in a worktree, or remove/clean up a grove worktree. Always requires the user's explicit confirmation before creating or removing anything.
---

# grove — prepare a worktree, hand off, launch

Prepare an isolated worktree + tmux session for a task using the `grove` CLI, optionally write a handoff, and optionally have grove launch a fresh Claude session inside the tmux session that starts the work on its own.

**Cardinal rule: this session NEVER moves into the new worktree.** Do not `cd` into it, do not start working there, do not send tmux commands yourself — grove owns the launching. Your job ends at: worktree prepared, handoff written (if wanted), Claude launched (if wanted), attach instructions reported.

## Steps

1. **Preflight**: confirm `grove` is installed (`command -v grove`; if missing: `go install github.com/sifatulrabbi/grove@latest`) and you are inside a git repo. Run `grove worktree --list` — it shows existing worktrees plus their tmux session and whether a Claude is `busy`/`idle` in each, so you can avoid title collisions and see what's already running.

2. **Confirm before creating** (AskUserQuestion or direct question — never skip this gate): the title (slug: letters, digits, `-`, `_`, `.`; no spaces or `/`; not starting with `-` or `.`), whether to prepare the tmux session, whether a handoff note is wanted, and whether grove should auto-launch Claude in the session (`--open-claude`). Suggest a title derived from the task.

3. **Prepare**: run `grove worktree --new <title> --tmux --json` from anywhere in the repo and parse the JSON (`path`, `branch`, `created`, `session`, `session_created`, `handoff_seeded`, `claude_launched`). If no conversational handoff is needed but the user wants Claude launched, prefer the one-shot form instead: `grove worktree --new <title> --open-claude --goal "<one-sentence goal>" --json` — grove seeds `.planning/HANDOFF.md` from its template with that goal and launches Claude immediately; skip steps 4–5.

4. **Handoff (optional)**: write `<path>/.planning/HANDOFF.md` using the template below when the conversation carries meaningful in-flight state. Skip it without fuss when there is nothing worth transferring. Write for a reader with zero context, complete sentences, no hardwrapped lines. Never overwrite a handoff you didn't write this session.

5. **Launch (optional)**: after the handoff exists, re-run `grove worktree --new <title> --open-claude --json`. This is idempotent — worktree and session are reused — and grove launches the configured Claude command in the session's `claude` window with the kickoff message (default: `/goal achieve the goal(s) in @.planning/HANDOFF.md`). grove refuses to type into a window that is already running something, so re-runs are safe. grove also auto-accepts Claude Code's folder-trust prompt for the new worktree so no manual attach is needed (disable with `trust_prompt_wait = 0`). `claude_launched` and `trust_prompt_accepted` in the JSON tell you whether it launched and whether it accepted the trust prompt.

6. **Report and stop**: worktree path, branch, whether a handoff was written/seeded, whether Claude launched, and how to watch: `tmux attach -t <session>` (window `claude`). If Claude was not auto-launched, mention the manual path (open `claude` there; first message: "read .planning/HANDOFF.md and continue"). Then stay in the current directory and resume what you were doing.

## Cleanup (`--rm`)

When the user asks to clean up a finished worktree (typically after its PR merged): confirm which worktree (show `grove worktree --list`), then run `grove worktree --rm <title>`. It removes the worktree, kills its tmux session, and deletes the branch only if merged. Expect to need `--force` for grove-created worktrees — they carry untracked copies (`.env`, `CLAUDE.local.md`, `HANDOFF.md`), and plain `--rm` refuses to delete untracked files. **`--force` destroys uncommitted work and force-deletes an unmerged branch, so before using it: check the worktree has nothing valuable (`git -C <path> status`), state what will be lost, and get the user's explicit confirmation.**

## Handoff template (`<worktree>/.planning/HANDOFF.md`)

```markdown
# Handoff: <title>

## Goal
What this worktree is for, in one or two sentences, and what "done" looks like.

## Current state
What has already been done or decided (in the source worktree/branch or in conversation), and what is verified working vs. merely drafted.

## Next steps
Ordered, concrete steps to continue. Start with the first thing the next session should actually do.

## Key files & areas
Files/dirs that matter for this task, with a phrase on why each matters.

## Gotchas & constraints
Decisions already made (don't relitigate), known pitfalls, things that look wrong but are intentional, commands for verification (test/build/run).
```

Omit sections that would be empty rather than padding them.

## Receiving side

If you are a Claude session starting work inside a worktree that contains `.planning/HANDOFF.md`, read it before doing anything else and treat it as the primary source of in-flight context. Confirm the plan in it with the user, then delete or archive stale handoffs once their content is absorbed into actual work.
