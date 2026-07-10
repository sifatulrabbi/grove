# grove

A personal dev-workflow CLI that scaffolds new projects, prepares git worktrees, and (optionally) spins up a tmux session for each worktree.

grove shells out to your `git` and `tmux` binaries, so its behaviour always matches your local git configuration. It works with zero configuration; a config file is optional.

## Requirements

- Go 1.26+ toolchain, to build or install grove.
- `git` on your `PATH` at runtime — grove shells out to it for every git operation (repo init, worktree management, branch lookups).
- `tmux` on your `PATH` at runtime — only needed if you use the `--tmux` flag on `grove worktree`.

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

## Caveats

- grove never bundles its own git implementation — it wraps the `git` binary on your `PATH` via subprocess calls, so behaviour (and any quirks) follows your installed git version and configuration exactly.
- New worktrees live inside the repository, at `<repo-root>/.worktrees/<title>`. grove auto-ignores `.worktrees/` for you via the repo's local `.git/info/exclude`, so it never dirties `git status`. This is a local-only ignore (like a personal exclude rule), not the tracked `.gitignore` — grove never edits that file.
- Files copied into a new worktree (e.g. `.env`, `CLAUDE.local.md`) are point-in-time copies, not a live sync: once copied they no longer track changes to the source repo's files, and an existing file already present in the worktree is never overwritten on a later re-run.
- Exotic file permission bits (e.g. 0666 or 0777) on a copied file are subject to your umask at copy time, so the copy's permissions can end up more restrictive than the source's.
- With `--tmux`, when you are not already inside tmux (`$TMUX` unset), the final attach step replaces the grove process with `tmux attach-session` (an `exec`), so grove itself stops running once you're attached — this is intentional, not a hang or a crash.

## Documentation

Full command reference (`grove new`, `grove worktree`) and configuration options: [docs/USAGE.md](docs/USAGE.md).
