---
name: grove
description: Prepare a new git worktree (and optional tmux session) for the current repo using the grove CLI, optionally writing a handoff note so a fresh Claude session in the new worktree can continue the work. Use when the user asks to prepare/create a new worktree, spin up a workspace for a task or branch, or hand off current work to a new worktree. Always requires the user's explicit confirmation before creating anything.
---

# grove — prepare a worktree and hand off

Prepare an isolated worktree + tmux session for a task in the current repo using the `grove` CLI. The user then attaches to the tmux session themselves and opens a fresh Claude session there.

**Cardinal rule: this session NEVER moves into the new worktree.** Do not `cd` into it, do not start working there, do not launch anything inside the new tmux session. The user's other tools (nvim, terminals) share this session's location; moving would strand them. Your job ends at: worktree prepared, handoff written (if wanted), attach instructions reported.

## Steps

1. **Preflight**: confirm `grove` is installed (`command -v grove`; if missing, tell the user: `go install github.com/sifatulrabbi/grove@latest`) and that you are inside a git repo. Check existing worktrees with `grove worktree --list` to avoid title collisions (re-running an existing title is safe/idempotent, but the user should know they'd be reusing it).

2. **Confirm before creating** (AskUserQuestion or direct question — never skip this gate): the title (must be a slug: letters, digits, `-`, `_`, `.`; no spaces or `/`; not starting with `-` or `.`), whether to prepare the tmux session (`--tmux`), and whether a handoff note is wanted. Suggest a title derived from the task if the user hasn't given one.

3. **Prepare**: run `grove worktree --new <title> --tmux --json` (drop `--tmux` if declined) from anywhere inside the repo. Parse the JSON on stdout: `path`, `branch`, `created`, `session`, `session_created`. Logs appear on stderr; only the JSON is on stdout. grove never attaches to tmux, so this is safe to run non-interactively.

4. **Handoff (optional)**: if the user wanted one, or the current conversation carries meaningful in-flight state, write it to `<path>/.planning/HANDOFF.md` in the NEW worktree (grove already created `.planning/` there). Skip it without fuss when there is nothing worth transferring — an empty ritual handoff is noise. Use the template below; write for a reader with zero context from this conversation, in complete sentences, no hardwrapped lines.

5. **Report and stop**: tell the user the worktree path, the branch, whether a handoff was written, and how to continue: `tmux attach -t <session>` (or the session name to switch to if already inside tmux), then open `claude` in the `claude` window of that session. If a handoff was written, suggest their first message there be: "read .planning/HANDOFF.md and continue". Then stay in the current directory and resume whatever you were doing here.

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
