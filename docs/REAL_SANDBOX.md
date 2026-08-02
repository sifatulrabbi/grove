# Real-system integration sandbox

The real sandbox suite runs Grove against the real filesystem, Git, Git
worktree, tmux, and (when explicitly enabled) GitHub CLI. It does not replace
these dependencies with fakes or mocks.

## Git, filesystem, and tmux

Run the local real-system lifecycle test with:

```sh
GROVE_REAL_SANDBOX=1 GOCACHE=/tmp/grove-go-cache \
  go test ./cmd -run '^TestRealSandboxWorktreeAndTmuxLifecycle$' -v
```

The test creates a repository under `t.TempDir`, uses the real `git` binary,
creates a real linked worktree, and starts a real tmux server on a unique
temporary socket. Grove receives that socket through `GROVE_TMUX_SOCKET`.

The test cleanup kills only that exact socket's server. It never uses the
default tmux socket or a broad `tmux kill-server` operation.

Git configuration is isolated with a temporary `HOME`, `XDG_CONFIG_HOME`,
`GIT_CONFIG_NOSYSTEM=1`, and `GIT_CONFIG_GLOBAL=/dev/null`.

## GitHub

GitHub coverage uses the real `gh` binary and creates a real private repository
with a generated `grove-real-sbx-*` name. It is deliberately opt-in:

```sh
GROVE_REAL_GITHUB=1 \
GROVE_GITHUB_SANDBOX_OWNER=my-dedicated-test-org \
GROVE_GITHUB_SANDBOX_OWNER_ALLOWLIST=my-dedicated-test-org \
GH_TOKEN="$GH_TOKEN" \
GOCACHE=/tmp/grove-go-cache \
  go test ./cmd -run '^TestRealGitHubPublish$' -v
```

Use a dedicated GitHub organization or account as the owner. The test refuses
to run without an explicit owner, matching owner allowlist, and token. It
proves ownership with a unique README marker before deleting the exact
generated repository. If the process is interrupted, use the durable manifest
path reported by cleanup failures.

Real GitHub tests should not run as part of the default unit-test command or
ordinary CI jobs.

## Isolation and interruption safety

`RealSandbox` keeps its paths private, rejects subprocess working directories
outside its temporary root, sanitizes Git redirection and shell-startup
variables, uses a controlled binary `PATH`, and sets `GH_CONFIG_DIR` inside the
sandbox. Production workflow, agent, fleet, doctor, and command composition
roots receive one explicit real `tmuxx.Client`; package-level tmux helpers are
compatibility defaults only.

The helper registers best-effort SIGINT/SIGTERM cleanup for the isolated tmux
server. The GitHub test writes a durable cleanup manifest before attempting the
remote mutation and verifies the real repository metadata and deletion. If a
machine is hard-killed, remove the exact generated repository with the guarded
manifest-based command:

```sh
GH_TOKEN="$GH_TOKEN" \
GROVE_GITHUB_SANDBOX_OWNER_ALLOWLIST=my-dedicated-test-org \
GH_BIN=/opt/homebrew/bin/gh \
  ./scripts/cleanup-real-github-sandbox.sh \
  /tmp/grove-real-github-cleanup/OWNER--grove-real-sbx-NAME.txt
```

An orphaned isolated tmux socket can be removed with:

```sh
TMUX_BIN=/opt/homebrew/bin/tmux \
  ./scripts/cleanup-real-tmux-sandbox.sh /private/tmp/grove-tmux-XXXXXX/s
```

Never substitute the default tmux socket or a repository other than the exact
generated test target in either cleanup command.
