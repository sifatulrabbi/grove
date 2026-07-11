# grove

A personal dev-workflow CLI that scaffolds new projects, prepares git worktrees, and (optionally) spins up a tmux session for each worktree.

grove shells out to your `git` and `tmux` binaries, so its behaviour always matches your local git configuration. It works with zero configuration; a config file is optional.

## Requirements

- Go 1.26+ toolchain, to build or install grove.
- `git` on your `PATH` at runtime — grove shells out to it for every git operation (repo init, worktree management, branch lookups).
- `tmux` on your `PATH` at runtime — only needed if you use `--tmux` or `--open-claude` (which implies `--tmux`) on `grove worktree --new`, or want the tmux session/claude columns in `grove worktree --list`. If it's absent, those features are skipped gracefully rather than erroring.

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

### Agent skill

grove ships its own Claude Code / agent skill (the SKILL.md is embedded in the binary, so this works even with a `go install`-only checkout). Install it with:

```sh
grove skill install
```

This writes the skill to both `~/.claude/skills/grove/SKILL.md` (Claude Code) and `~/.agents/skills/grove/SKILL.md` (other agents); see [docs/USAGE.md](docs/USAGE.md) for details.

## Caveats

- grove never bundles its own git implementation — it wraps the `git` binary on your `PATH` via subprocess calls, so behaviour (and any quirks) follows your installed git version and configuration exactly.
- New worktrees live inside the repository, at `<repo-root>/.worktrees/<repo>-<title>`, where `<repo>` is the repository's directory name. grove auto-ignores `.worktrees/` for you via the repo's local `.git/info/exclude`, so it never dirties `git status`. This is a local-only ignore (like a personal exclude rule), not the tracked `.gitignore` — grove never edits that file.
- Files copied into a new worktree (e.g. `.env`, `CLAUDE.local.md`) are point-in-time copies, not a live sync: once copied they no longer track changes to the source repo's files, and an existing file already present in the worktree is never overwritten on a later re-run.
- Exotic file permission bits (e.g. 0666 or 0777) on a copied file are subject to your umask at copy time, so the copy's permissions can end up more restrictive than the source's.
- `--tmux` only prepares a detached tmux session for the worktree — grove never attaches or switches you into it. It prints a ready message with the `tmux attach` command to run yourself, then exits normally. If `tmux` isn't on your `PATH`, the session step is skipped with a notice instead of failing the command.
- `--open-claude` launches Claude by literally typing a shell command into the session's `claude` window with `tmux send-keys` and submitting it with Enter — it does not start a new process out-of-band. If you happen to be attached to that window at the time, you'll see the line appear and run as if you'd typed it yourself; a double-launch guard keeps it from typing over a pane that's already busy.
- `--open-claude` also auto-accepts Claude Code's folder-trust prompt for the worktree it just created (safe because that directory came from your own repo). Detection matches Claude Code's current on-screen text; disable it with `trust_prompt_wait = 0` in your config.
- Worktrees created by `grove worktree --new` almost always need `grove worktree --rm <title> --force` to remove, not plain `--rm`: they carry untracked copied files (`.env`, `CLAUDE.local.md`, and `.planning/HANDOFF.md` if you used `--goal`), and `git worktree remove` refuses a worktree with untracked files exactly as it refuses one with uncommitted changes. `--force` also force-deletes the branch if it isn't fully merged — confirm the work is merged or disposable first.

## Documentation

Full command reference (`grove new`, `grove worktree`) and configuration options: [docs/USAGE.md](docs/USAGE.md).
