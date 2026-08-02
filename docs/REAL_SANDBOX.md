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
GH_TOKEN="$GH_TOKEN" \
GOCACHE=/tmp/grove-go-cache \
  go test ./cmd -run '^TestRealGitHubPublish$' -v
```

Use a dedicated GitHub organization or account as the owner. The test refuses
to run without an explicit owner and token, and deletes only the exact
generated repository during cleanup. If the process is interrupted, inspect
the generated repository name from the test output before removing it.

Real GitHub tests should not run as part of the default unit-test command or
ordinary CI jobs.
