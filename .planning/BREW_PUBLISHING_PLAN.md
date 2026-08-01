# grove — Homebrew publishing plan

Goal: publish `grove` so it installs on macOS with `brew install sifatulrabbi/tap/grove`, and automate keeping the Homebrew formula in sync whenever a new release is cut.

## Decisions (confirmed with user)

- **Tap repo**: `sifatulrabbi/homebrew-tap` (a separate GitHub repo that hosts the formula). Install command becomes `brew install sifatulrabbi/tap/grove`.
- **License**: MIT.
- **Release trigger**: tag-triggered. You run `git tag vX.Y.Z && git push origin vX.Y.Z` when you want to ship; CI does the rest (build cross-platform binaries → GitHub Release → auto-update the brew formula in the tap). You keep control of *when*; everything downstream is automated.

## Approach

Standard Go-CLI path: **GoReleaser** (build + release) + a **Homebrew tap repo** (hosts the formula) + a **GitHub Actions workflow** (runs GoReleaser on tag push). GoReleaser cross-compiles, attaches archives + checksums to a GitHub Release, then generates `Formula/grove.rb` and commits it into the tap repo. Homebrew resolves `sifatulrabbi/tap` to `github.com/sifatulrabbi/homebrew-tap`, so the formula is immediately installable.

Homebrew *core* (`brew install grove` with no tap) is intentionally out of scope: it requires notability thresholds a personal tool won't meet, and it forbids the auto-bump automation we want. A tap gives us full control and full automation.

## Current state (from exploration)

- Go 1.26 CLI, module `github.com/sifatulrabbi/grove`, GitHub repo `sifatulrabbi/grove` (local remote uses SSH host alias `personal.github.com`; irrelevant to CI, which uses tokens).
- `gh` authenticated as `sifatulrabbi` with `repo` scope → can create the tap repo and set secrets.
- Gaps to close: no git tags/releases yet, no version wiring in the cobra root, **no LICENSE file**, no `.github/` CI.
- `grove skill install` embeds `SKILL.md` via `go:embed`, so it keeps working from a `brew`-installed binary with no repo checkout — no special handling needed.

## Deliverables

### 1. Version wiring (code) — `main.go`, `cmd/root.go`

- Add build-time vars to `main` package: `version = "dev"`, `commit = "none"`, `date = "unknown"` (these are the symbols GoReleaser injects via ldflags by default).
- `main.go` passes them into `cmd` (e.g. `cmd.SetVersionInfo(version, commit, date)`) before `Execute()`.
- `cmd` sets `rootCmd.Version` (enables `grove --version`) and adds a `grove version` subcommand that prints `version (commit <c>, built <d>)`.
- Keep the existing test suite green; add a small unit test for the version string.

**⚠ Ordering trap (from review — F1, confirmed).** `rootCmd` is a package-level var built by `newRootCmd()` at package-init time (`cmd/root.go:11`), which runs *before* `main()` can call any setter. Two hard requirements so this actually works:
  1. Add the `version` subcommand **and** set `c.Version` **inside `newRootCmd()`** — so both the production `rootCmd` *and* the fresh trees the tests build via `newRootCmd()` (`cmd/cmd_test.go:52`, `runCLI`) carry them. If the subcommand is added only to the package `rootCmd`, the `version` unit test (routed through `newRootCmd()`) fails with "unknown command".
  2. `SetVersionInfo` must update the package vars **and directly reassign `rootCmd.Version = v`** on the already-built package instance — not merely write a var `newRootCmd()` read once at init, or `--version` prints `dev` even in a tagged release.
  - Acceptance proof: `go build -ldflags "-X main.version=9.9.9" -o /tmp/grove . && /tmp/grove --version && /tmp/grove version` both print `9.9.9`; a plain `go build` prints `dev`; `go test ./cmd/...` stays green.

### 2. LICENSE — new `LICENSE` file

- MIT, copyright `2026 Sifatul Rabbi`. Referenced by the formula's `license "MIT"` field.

### 3. `.goreleaser.yaml` (repo root)

- `version: 2`.
- `before.hooks`: `go mod tidy` — **conditional (from review — F4)**. This hook can rewrite `go.mod`/`go.sum` mid-pipeline; if the result differs from what's committed, the tree goes dirty and `goreleaser release --clean` aborts. Only keep the hook if `ci.yml` (§5) gates tidiness (`go mod tidy && git diff --exit-code`); otherwise drop it, since a tag-triggered release should already ship a tidy module.
- `builds`: `CGO_ENABLED=0`; `goos: [linux, darwin]`; `goarch: [amd64, arm64]`; `binary: grove`; `main: .`; ldflags `-s -w -X main.version={{.Version}} -X main.commit={{.Commit}} -X main.date={{.Date}}`.
- `archives`: tar.gz.
- `checksum` + `changelog` (grouped, drop docs/test/chore noise).
- Formula-publish block (the `brews:` block below is the plan of record) →
  - `repository: { owner: sifatulrabbi, name: homebrew-tap, token: "{{ .Env.HOMEBREW_TAP_GITHUB_TOKEN }}" }` — token MUST be the PAT env, **not** `{{ .Env.GITHUB_TOKEN }}`.
  - `directory: Formula`, `homepage`, `description`, `license: MIT`
  - `install: bin.install "grove"`
  - `test: system "#{bin}/grove", "--version"`
- **⚠ Verify the publish mechanism first (from review — F2, assumption).** Recent GoReleaser v2 has been steering binary installs toward `homebrew_casks:` and signalling deprecation of formula (`brews:`) publishing. Before authoring §3, pin the exact v2 minor and run `goreleaser check` to confirm whether `brews:` is still supported or whether we must use `homebrew_casks:` instead. This changes the block key, the stanza shape, and the generated path (`Formula/grove.rb` vs `Casks/`). If it silently no-ops, the GitHub Release still succeeds but the tap never updates. The end goal (`brew install sifatulrabbi/tap/grove`) works with either mechanism — only the config differs.
- Pin the exact GoReleaser v2 minor in CI and reconcile any renamed keys (`archives.formats` vs `format`, `directory` vs `folder`) against that pinned version during implementation via `goreleaser check` — do not trust key names from memory.

### 4. GitHub Actions — `.github/workflows/release.yml`

- Trigger: `on.push.tags: ['v*']`. `permissions.contents: write`.
- Steps: `actions/checkout@v4` (`fetch-depth: 0`) → `actions/setup-go@v5` (`go-version: '1.26'`) → `goreleaser/goreleaser-action@v6` (`version: '~> v2'`, `args: release --clean`).
- **The GoReleaser step's `env:` must set BOTH** (from review — F3): `GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}` (GoReleaser reads this to create the Release in the grove repo — omit it and the Release itself fails) **and** `HOMEBREW_TAP_GITHUB_TOKEN: ${{ secrets.HOMEBREW_TAP_GITHUB_TOKEN }}` (the PAT — lets GoReleaser push the formula into the *separate* tap repo; the default `GITHUB_TOKEN` is scoped to `grove` only and cannot cross-push).

### 5. CI workflow — `.github/workflows/ci.yml` (recommended)

- On push/PR to main: `go build ./...`, `go vet ./...`, `go test ./...` on Go 1.26. Keeps main release-worthy so a tag never ships a broken build.
- Also add a tidiness gate — `go mod tidy && git diff --exit-code go.mod go.sum` — so the release-time state is guaranteed clean (see §3 / F4).

### 6. Housekeeping

- `.gitignore`: add `/dist` (GoReleaser output).
- `README.md`: make `brew install sifatulrabbi/tap/grove` the primary install method; keep `go install` as an alternative. Note `grove skill install` still works post-brew.

## External / manual steps (orchestrator + user — after code lands)

1. **Create the tap repo with an initial commit**: `gh repo create sifatulrabbi/homebrew-tap --public --add-readme -d "Homebrew tap for sifatulrabbi's tools"`. **Use `--add-readme` (from review — F5)**: a repo created with zero commits has no default branch, and GoReleaser's first formula write can hit that no-default-branch edge case. `--add-readme` gives it a `main` to commit onto. Outward-facing → confirm before running.
2. **Create the PAT** (only step that must be done in the browser — GitHub has no API to mint PATs): a fine-grained PAT scoped to `homebrew-tap` with **Contents: Read/Write** (or a classic PAT with `repo`). Then store it on the grove repo: `gh secret set HOMEBREW_TAP_GITHUB_TOKEN -R sifatulrabbi/grove`.
3. **First release**: merge this branch to main, then `git tag v0.1.0 && git push origin v0.1.0`. Watch the Actions run.
4. **Verify install**: confirm the GitHub Release + `Formula/grove.rb` in the tap, then `brew install sifatulrabbi/tap/grove` and check `grove --version` and `grove skill install`.

## Execution plan (sub-agents)

Two independent slices authored in parallel, then integrate + verify:

- **Slice A — repo prep (senior-engineer)**: version wiring (§1) + tests, LICENSE (§2), README + `.gitignore` (§6).
- **Slice B — release tooling (senior-engineer)**: `.goreleaser.yaml` (§3) + `release.yml` (§4) + `ci.yml` (§5); validate locally with `goreleaser check` and a `goreleaser release --snapshot --clean` dry run (installing goreleaser via brew for validation).
- **Integration + verify (independent verifier)**: `go build`, `go test ./...`, `goreleaser check`, snapshot dry-run produces darwin/linux archives + a formula. Read-only; never fixes.
- **External steps** (§1–4 above): orchestrator drives with `gh`, user creates the PAT. Not a sub-agent slice.

Slices A and B don't overlap in files; B references the `main.version` symbol A creates but only by name, so authoring order doesn't matter. Real gate is verification after both land.

## Verification checklist (priority order — folds in the review's must-verify punch list)

1. **[F1] Version wiring.** `go build -ldflags "-X main.version=9.9.9" -o /tmp/grove . && /tmp/grove --version && /tmp/grove version` both print `9.9.9`; plain `go build` prints `dev`; `go test ./cmd/...` green with the new `version` unit test routed through `runCLI`/`newRootCmd()`.
2. **[F2] Publish mechanism.** Pin the exact v2 minor; `goreleaser check` passes and confirms whether `brews:` or `homebrew_casks:` is the correct key for that version. Reconcile `archives.formats`/`directory` against the pinned schema — not from memory.
3. **[F3] Token env.** `release.yml`'s GoReleaser step sets both `GITHUB_TOKEN` and `HOMEBREW_TAP_GITHUB_TOKEN`; the tap `repository.token` reads `{{ .Env.HOMEBREW_TAP_GITHUB_TOKEN }}`.
4. **[F4] Tidy state.** `go mod tidy` under Go 1.26 leaves no diff against committed `go.mod`/`go.sum`; `ci.yml` gates it.
5. **[dry run] Snapshot artifacts.** `goreleaser release --snapshot --clean` yields darwin+linux × amd64+arm64 tar.gz archives, a checksums file, and a rendered formula/cask; inspect `dist/` and confirm `install`/`test`/`sha256` are populated.
6. **[setup-go] Toolchain.** `actions/setup-go@v5` with `go-version: '1.26'` resolves ≥ 1.26.0 on the runner and `~> v2` GoReleaser builds cleanly — verified in the dry run.
7. **[F5] Tap init.** `homebrew-tap` created with an initial commit (default branch exists) before the first real tag.
8. After first tag: GitHub Release exists with all artifacts; formula/cask committed to `homebrew-tap`.
9. `brew install sifatulrabbi/tap/grove` installs; `grove --version` prints the tagged semver (not `dev`); `grove skill install` writes both `~/.claude/skills/grove/SKILL.md` and `~/.agents/skills/grove/SKILL.md`.
10. **[re-tag] Idempotency.** A second tag updates the formula in the tap automatically, new commit, no manual edit.

## Risks / notes

- **PAT is the one hard manual gate.** Without `HOMEBREW_TAP_GITHUB_TOKEN`, the release succeeds but the formula push fails. Set the secret before the first tag.
- **PAT expiry (F6).** A fine-grained PAT expires; when it does, automation breaks silently — green Release, no formula bump. It must be granted to the `homebrew-tap` repo specifically with Contents: Read/Write (a token scoped only to `grove` won't push to the tap). Note a renewal date somewhere.
- **Go 1.26 on CI**: `setup-go` must resolve ≥ 1.26.0 (go.mod requires `1.26.0`); pin explicitly. GoReleaser must be a version new enough to build with the repo's toolchain — pin `~> v2` and confirm in the dry run.
- **GoReleaser v2 schema drift** — the publish key itself (`brews:` vs `homebrew_casks:`, F2) and renamed keys (`archives.formats`, `directory`) — reconcile against the pinned version via `goreleaser check` rather than trusting memory.
- **Don't run a live local release from this clone (F7).** The local remote is the SSH alias `git@personal.github.com:...`; a real `goreleaser release` may fail to parse `personal.github.com` as the GitHub host. CI is unaffected (it uses HTTPS `github.com`). Local validation stays on `goreleaser check` + `--snapshot`, neither of which touches the remote.
- **Unsigned binary / macOS Gatekeeper (F8, open question).** The formula installs a prebuilt, unsigned binary (correct for a tap — no bottle, no from-source build). Homebrew tap installs generally run fine since brew doesn't apply the quarantine xattr, but there's no code-signing/notarization; a strict Gatekeeper policy could refuse it. Flagged, not blocking.
- Tag-triggered means a broken main can't ship by accident, but also means releases only happen when you tag — the CI workflow (§5) guards main so tags stay releasable.
