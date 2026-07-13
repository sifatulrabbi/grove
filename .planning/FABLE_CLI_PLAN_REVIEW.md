# Grove CLI v2 — Plan Review: verb-based command grammar, profiles, and templates

Review date: 2026-07-13 (final revision after the explicit-launch decision: `new` and `work` prepare tmux workspaces but never launch agents; `launch` selects an agent per invocation; `status` is cross-repository and lists every discovered repo; `publish` is GitHub remote bootstrap with owner/visibility in profile config; legacy `claude_*` behavior is preserved only at compatibility shims; built-in templates are limited to reliable initialization with window commands as opt-in user config; the roadmap is one release with internal stages). Reviewed at commit `1dc2fe5` (main). This is a planning document only; no product source or documentation was changed.

## 1. Executive summary

The proposed interface — `grove new NAME at PROFILE [with TEMPLATE]`, `grove work on TASK`, `grove launch AGENT on TARGET to "MESSAGE"`, `grove status`, `grove open NAME`, `grove finish TASK`, `grove publish`, `grove doctor` — is a genuine improvement over the current design and is implementable without breaking anything that exists today. The single biggest win is structural, not cosmetic: today `grove worktree` multiplexes three verbs (`--new`, `--list`, `--rm`) through flags, which forces a 9-case mutual-exclusion matrix in `cmd/worktree.go:84-113` and is exactly the ffmpeg-shaped growth path the proposal wants to escape. Moving verbs to the command position (`work`, `launch`, `status`, `finish`) makes cobra do that work for free and caps per-command flags at 0–2.

Key verdicts, argued in detail below:

- **Command grammar**: adopt the preposition-keyword grammar (`at`, `with`, `on`, plus `to` for a goal/message) as the canonical spelling, with a small shared parser. Do not add flag twins (`--profile`) — two spellings of the same thing is how flag sprawl restarts. The grammar is unambiguous because the first positional is always the name/task/agent and keywords consume exactly one following token.
- **Agent launching is explicit and independent of profiles.** The canonical spelling is `grove launch <agent-name> on <worktree-title-or-project> to "<message>"`; `new` and `work` never auto-launch. The agent name is supplied every time and resolved as an executable or shell alias inside tmux. Grove creates/reuses a dedicated `agent-<agent-name>` window, so Codex and Claude can run side by side; it refuses to type into a busy same-named window. `on` may be omitted when the current project/worktree is unambiguous, and `at PROFILE` disambiguates same-named projects. No v2 profile or config key selects an agent.
- **`grove new` is the primary end-to-end workspace workflow, not just scaffolding**: it creates the repo, runs the template's setup steps, prepares the profile-defined tmux session with the right windows, and types user-configured template window commands (e.g. a dev server) into their windows. It stops with an agent-ready workspace; launching an agent is always the separate, intentional `launch` verb. §4.1 specifies the full pipeline and its JSON contract.
- **Profiles**: model as TOML tables `[profiles.NAME]` carrying location (`root`), workflow (branch/session prefixes, tmux windows, copy/create defaults), and publishing identity (GitHub owner, default visibility). Agent commands and launch behavior deliberately do not belong in profiles. Resolve the active profile by longest-prefix match of the repo's main root against profile roots, falling back to `default_profile`. Legacy flat keys synthesize profiles automatically, while legacy Claude keys remain available only to old-command compatibility shims.
- **Templates**: independent `[templates.NAME]` tables with two capabilities — `steps` (structured argv arrays executed via `exec.Command` directly, never a shell) and `windows` (per-window argv commands typed into matching tmux windows, per-token quoted). **Built-ins `go`/`ts`/`py` ship steps only — reliable initialization (`go mod init`, `bun init -y`, `uv init`) — and no window commands**, because `go mod init` produces no runnable source and `bun init` guarantees no dev script; shipping window commands that open panes onto immediate failures would be broken-by-default. Window commands are an opt-in user-template capability; the tradeoff and the considered starter-files alternative are stated in §5.2.
- **`grove status` is cross-repository and cross-worktree.** §4.3 specifies a simple daemon-free, state-file-free implementation: a bounded scan of the *direct children* of each configured profile root, one `git worktree list` per repo that actually has a `.worktrees/` directory, and a single `tmux list-sessions` for the whole fleet. **Every discovered repo gets a project row even with no live session and no worktrees**, so the status output is the complete inventory that `grove open` and `grove launch` can act on. Scope and performance envelope are explicit.
- **`grove publish` is remote bootstrap for a newly created repo**: create the GitHub repository via `gh` — targeting `OWNER/NAME` when the profile configures an owner, so personal and work repos land under the right account or organization without routine flags — set `origin`, make an initial commit when the repo has none, and push. It is *not* a PR workflow, and it does exactly one thing with no contextual magic: it refuses to run when `origin` already exists. §4.7.
- **Backwards compatibility**: keep `grove worktree --new/--list/--rm`, `grove new --work`, and all current JSON schemas working verbatim. The new verbs are additive; the old ones become thin shims over a shared engine, hidden from help later, never silently changed. This matters more than usual here because the shipped skill (`skills/grove/SKILL.md`, installed into `~/.claude/skills` and `~/.agents/skills`) hard-codes the old invocations, and old binaries with the old embedded skill will exist on the machine.
- **`grove open` deliberately breaks the "grove never attaches" invariant** — that is its entire purpose, so the invariant should be restated as "only `open` attaches; `new`/`work` never do". Because the user works inside tmux, `open` must use `switch-client` when `$TMUX` is set and `attach` otherwise, always with exact-name (`=`) targets, and must never touch any session it did not resolve by exact grove naming. Duplicate project names across profiles are handled by `grove open NAME at PROFILE`, with a clear ambiguity error when the qualifier is missing (§4.4).

The implementation plan (§9) is **one release** — grove v2 ships all eight commands together with the rewritten skill and docs — organized internally as three dependency-ordered stages: foundations (config v2, engine extraction, keyword parser), features (the eight verbs, parallelizable), and release assembly (docs, skill, deprecation shims, compatibility verification).

## 2. Current state — what exists and what must be preserved

### 2.1 Commands

| Today | Behavior | Fate under the proposal |
| --- | --- | --- |
| `grove new <name> [--work[=company]]` | mkdir + `git init` + empty README under `projects_dir` or `work_dir/<company>/repos`; path on stdout | Becomes the end-to-end workspace command `grove new NAME at PROFILE [with TEMPLATE]` (scaffold → template → tmux, never agent launch); `--work` kept as deprecated alias |
| `grove worktree --new <t> [--tmux] [--open-claude] [--goal] [--json]` | Idempotent worktree at `<root>/.worktrees/<repo>-<t>`, branch `<prefix><t>`, copies `copy_patterns`, creates `create_dirs`, optional detached tmux session, optional handoff seed, optional Claude launch with double-launch guard + folder-trust watcher | Becomes `grove work on TASK [to GOAL]` with profile-driven defaults; old form kept as shim (JSON keeps `claude_launched`) |
| `grove worktree --list [--json]` | Fleet-aware list for the current repo: title, branch, path, live session, claude busy/idle | Superseded by the cross-repo `grove status`; old repo-scoped form kept as shim (JSON keeps `claude_running`) |
| `grove worktree --rm <t> [--force] [--json]` | Remove worktree (git-enforced dirty refusal), kill exact session, delete branch (`-d`/`-D`); only step 1 fatal | Becomes `grove finish TASK [--force]`; old form kept as shim |
| `grove skill install` | Idempotent write of embedded SKILL.md to two well-known dirs | Unchanged |

### 2.2 Behavioral invariants that must survive the redesign

These are load-bearing decisions, documented in `.planning/PLAN.md` and enforced by tests; the new verbs must inherit them, not reimplement around them:

1. **Main-root resolution via `--git-common-dir`** (`internal/gitx/gitx.go:98`) so placement, session naming, and listing are identical from the main checkout, a subdirectory, or inside a linked worktree; copy source stays the *current* toplevel.
2. **`.worktrees/` ignored via `.git/info/exclude`**, never the tracked `.gitignore`.
3. **Idempotency for worktree operations**: re-running create reuses the worktree and session, never overwrites copied files or an existing `HANDOFF.md`.
4. **stdout is machine output only** (a path, or JSON); all human logging on stderr. tmux subprocess stdout is even redirected to stderr (`internal/tmuxx/tmuxx.go:142`) to protect this.
5. **Exact-match tmux targets** (`=name`) on every session-bearing tmux command — the fake-tmux harness deliberately models prefix matching to prove regressions fail.
6. **Double-launch guard** (`pane_current_command` must be a shell) and **alias-tolerant launch** (resolution via `command -v` inside the window's interactive shell, agent name validated as one safe token, message single-quote-escaped). The selected agent comes from the `launch` invocation, never config.
7. **Legacy folder-trust auto-accept only on the exact marker string**, only for a directory grove itself created, disableable via `trust_prompt_wait = 0`; this Claude-specific behavior remains confined to the legacy `--open-claude` shim.
8. **`--rm` never removes an arbitrary path** (must be a registered worktree), deletes the branch the worktree is *actually* on (`WorktreeBranch`), and only worktree removal itself is fatal.
9. **Graceful tmux absence**: preparation/status/cleanup paths degrade to a notice and preserve their current safe behavior. Explicit interactive actions (`open`, `launch`) fail cleanly because silently succeeding without opening or launching would be false success.
10. **Config is read-only, optional, defaults-complete**; unknown keys ignored (doctor is the right place to finally *surface* them — see §4.8).

### 2.3 Test assets to build on

`internal/testutil/faketmux.go` (a PATH-shimmed POSIX-shell tmux with call log, session/window state, scriptable pane frames and exit codes), `internal/testutil/git.go` (scratch repos), `cmd/cmd_test.go` (~2k lines exercising the full command surface against those fakes), `cmd/e2e_test.go` (builds the real binary). The same PATH-shim pattern extends naturally to fake `go`/`bun`/`uv`/`gh` binaries for template and publish tests.

## 3. Command grammar evaluation

### 3.1 The preposition-keyword form

`grove new billing-api at work with go` reads as a sentence and keeps the flag count near zero. Concerns examined:

- **Parse ambiguity**: none, given two rules — the first positional is always NAME/TASK/AGENT, and each keyword (`at`, `with`, `on`, `to`) consumes exactly the next token. A project literally named `at` is fine as args[0]; `grove new at work` (three tokens with a dangling value) is a clean error. Keywords may appear in either order, each at most once. For `launch`, the first positional is always AGENT, `on` introduces the target, and `to` introduces the message.
- **cobra fit**: cobra has no native keyword grammar, but `Args: cobra.ArbitraryArgs` plus a ~40-line shared parser (`cmd/keywords.go`) covers it. This is cheaper than the current mutual-exclusion switch it replaces.
- **Scriptability/JSON**: keywords are positional tokens, equally scriptable as flags; `--json` remains a plain flag on every machine-consumed command.
- **Completion**: a custom `ValidArgsFunction` can offer keywords, then profile/template names. Nice-to-have, scheduled in the release-assembly stage, not blocking.
- **Rejected alternative — flag twins** (`--profile`, `--template` alongside `at`/`with`): two spellings for one concept doubles the doc surface and test matrix and reintroduces the flag-accretion habit. One canonical spelling, excellent error messages (`"at" needs a profile name; known profiles: personal, work`).
- **Naming collision to document**: today `--work` on `grove new` means "company context"; tomorrow `work` is a verb meaning "start a task". The migration notes and deprecation message must spell this out (`--work=acme is now: grove new NAME at acme`).

### 3.2 Verb-by-verb assessment

- **`new`** — sound, and it must carry the *whole workspace-preparation workflow*: repo scaffolded, template applied, tmux session up with the profile's windows, and template-configured window commands running. It intentionally stops before agent launch; `grove launch` is the explicit next action when wanted. `at PROFILE` is strictly more general than `--work[=company]`; `with TEMPLATE` composes independently.
- **`work on TASK`** — sound: one command meaning "prepare or reopen this task workspace", replacing a flag incantation. The goal text needs a home; `to "<goal>"` fits the grammar (`grove work on fix-auth to "fix the expired-token redirect loop"`) and seeds the handoff without launching anything. Keep `on` mandatory in docs but accept its omission (`grove work fix-auth`) — the parser gets this for free and muscle memory will demand it.
- **`launch AGENT on TARGET to "MESSAGE"`** — sound and deliberately separate from workspace preparation. The canonical full form is `grove launch codex on fix-auth to "fix the redirect loop"`; from inside the desired project/worktree, `grove launch codex to "fix the redirect loop"` infers the target. `at PROFILE` disambiguates same-named projects. The command creates/reuses an `agent-<agent-name>` tmux window, resolves the supplied name through the window's interactive shell, and refuses a busy same-named window. Different names therefore run side by side without any profile-level default.
- **`status`** — sound, and **cross-repository is the accepted scope**: the point of a fleet view is answering "what do I have, and what is running where" without cd-ing into each repo. That second question implies the first: `status` must list every discovered repo, not only those with activity, so its output doubles as the inventory `grove open` and `grove launch` operate on. §4.3 shows this needs no daemon and no state file — profile roots already tell grove where every repo lives, and git/tmux remain the only sources of truth.
- **`open NAME [at PROFILE]`** — sound but needs sharpened semantics (§4.4): it can only usefully open *tmux sessions* (a CLI cannot cd its parent shell), so its scope is "switch/attach to the grove session for a worktree task in the current repo or for any discovered project, creating the session idempotently when its worktree/project exists without one". `at PROFILE` disambiguates duplicate project names across profiles.
- **`finish TASK`** — sound; better name than `--rm` because it states intent, which also justifies adding the one new safety check the current code lacks: refusing (without `--force`) when any of the task's agent windows is busy. Keep `--force` as a flag — it is a safety interlock, not workflow vocabulary, and should stay visually distinct from the sentence grammar.
- **`publish`** — the accepted feature is **remote bootstrap for a newly created repo**: after `grove new`, put the repo on GitHub — create the remote repository under the right owner, set `origin`, make the initial commit when there is none, push. It is not a PR workflow (an earlier draft of this review proposed push+draft-PR semantics; that was wrong and is dropped — PR creation is now an explicit non-goal). The owner and default visibility belong in profile config, not on the command line: publishing a work repo under the org and a personal repo under the user account is a property of *where the repo lives*, which is exactly what profiles encode. To avoid surprising contextual magic, `publish` does exactly this one thing and refuses when `origin` already exists.
- **`doctor`** — sound and overdue: it is the right home for surfacing config typos (currently silently ignored via TOML's lenient decode), stale git worktree registrations, and orphaned tmux sessions. Arbitrary launch-time agent aliases cannot be prevalidated globally because they are not configuration; `launch` resolves them in the target window's interactive shell.

### 3.3 Resulting flag budget (the anti-ffmpeg check)

| Command | Flags |
| --- | --- |
| `new` | `--json` |
| `work` | `--json` |
| `launch` | `--json` |
| `status` | `--json` |
| `open` | *(none — `at PROFILE` is grammar, not a flag)* |
| `finish` | `--force`, `--json` |
| `publish` | `--public` / `--private`, `--json` |
| `doctor` | `--json` |

Everything else moves into profiles/templates (durable workspace preferences — including publish owner/visibility — belong in config, not on the command line) or the keyword grammar (per-invocation identity: which task, which profile, which template, which explicitly selected agent, what message). Agent choice is intentionally *not* a durable preference.

## 4. Proposed command semantics (concrete contract)

Conventions carried over unchanged: human logs → stderr; stdout is exactly one machine-readable thing; `--json` swaps stdout to a single JSON document; exit 0 on success, 1 on error. Tmux absence degrades gracefully for preparation/status/cleanup, while `open`/`launch` return a clear error because their requested action cannot occur. The new `launch`/`status` surface uses agent-neutral names; the legacy shims alone emit `claude_launched`/`claude_running` (§6).

### 4.1 `grove new NAME at PROFILE [with TEMPLATE] [to GOAL] [--json]`

The end-to-end bootstrap. Pipeline, in order, with each tmux-dependent step degrading gracefully when tmux is absent:

1. **Scaffold**: target dir `<profile.root>/NAME`; `at PROFILE` is mandatory so Grove never guesses project placement. Error if existing and non-empty, exactly as today. mkdir → `git init` → empty `README.md` → create the profile's `create_dirs` (so `.planning/` exists for a handoff).
2. **Template steps** (when `with T`): run template `T`'s `steps` (§5.2) in the new dir via direct `exec.Command` — e.g. `go mod init`, `bun init -y`, `uv init`. A failed required step aborts the pipeline (later stages don't run), leaves the created directory in place, and reports which step failed with its argv echoed — never auto-delete a directory that now contains user-attributable state.
3. **Handoff** (when `to GOAL`): seed `.planning/HANDOFF.md` from the existing embedded template, same never-overwrite rule as today.
4. **tmux session**: prepare (detached, never attach) session `<session_prefix><NAME>` with the profile's `tmux_windows`, every window cwd'd to the project — the same engine `work` uses, minus the worktree naming. Existing session is reused, not recreated.
5. **Template window commands** (when `with T`, the session exists, and the template — necessarily a user-configured one, since built-ins ship none (§5.2) — defines `windows`): for each entry whose window name exists in the session, type the argv — each token single-quote-escaped, joined by spaces — into that window via the existing `SendKeysLiteral` + `SendEnter`, guarded by the same is-shell pane check used by `launch` (a busy pane is skipped with a notice, never typed over). A `windows` entry naming a window the profile doesn't create is a notice, not an error.

There is deliberately no agent-launch stage. A successful `new` leaves a prepared workspace; the user may then run `grove launch AGENT on NAME to "MESSAGE"` or launch nothing at all.

stdout: created path (compose with `cd "$(grove new x)"`). `--json`: `{"path": ..., "profile": ..., "template": ...|null, "steps_run": N, "handoff_seeded": bool, "session": ...|null, "session_created": bool, "windows_started": ["server", ...]}`.

Legacy `grove new <name> --work[=company]` remains accepted as a shim (scaffold-only, no tmux, no agent); combining `--work` with the new keywords is an error. Bare v2 `grove new <name>` is rejected because project creation always requires an explicit `at PROFILE`.

### 4.2 `grove work [on] TASK [to GOAL] [at PROFILE] [--json]`

- Must run inside a git repo. TASK validated by the existing slug rules.
- Profile: explicit `at` wins; otherwise longest-prefix match of `MainRepoRoot()` against profile roots; otherwise `default_profile`.
- Does the workspace-preparation subset of today's `worktree --new TASK --tmux [--goal GOAL]`, driven by the profile: worktree + branch + copies + dirs always; tmux session per `profile.tmux` (default on); handoff seeded when `to GOAL` is given (never overwriting). It never launches an agent, regardless of config.
- stdout: worktree path. `--json`: `path`, `branch`, `created`, `session`, `session_created`, `handoff_seeded`, plus additive `profile`. The legacy `worktree --new --open-claude --json` shim separately keeps its current `claude_launched` and `trust_prompt_accepted` fields and behavior.

### 4.3 `grove status [--json]` — cross-repository fleet view, no daemon, no state file

**Scope (explicit):** every repo that is a *direct child* of a configured profile root (a child directory containing `.git`), plus — when the command is run inside a repo that lives outside all profile roots — that repo too. No recursion below depth 1: profile roots are flat by construction (`~/projects/<repo>`, `~/work/<company>/repos/<repo>`), and unbounded recursion is how a status command becomes a filesystem crawler. A repo outside the roots and not the cwd is invisible to `status` — acceptable and documented; `doctor` does not scan for them either.

**Algorithm (bounded, all existing primitives):**
1. For each profile root, `os.ReadDir` (one syscall per root) and keep children with a `.git` entry.
2. For each such repo, `stat <repo>/.worktrees` — only when that directory exists, run `git worktree list --porcelain` there (via the existing `ListManagedWorktrees`). Repos without worktrees cost one stat, no subprocess.
3. One `tmux list-sessions -F '#{session_name}'` for the entire invocation yields the live-session set (replacing today's per-worktree `has-session` — same information, one subprocess). For each live grove-named session, list windows once; windows named `agent-*` are the v2 launch windows, and their `pane_current_command` values determine busy/idle. The legacy configured Claude window is additionally probed only when serving the old list shim.
4. **Rows: one project row per discovered repo — unconditionally — plus one row per grove worktree.** A repo with no live session and no worktrees still appears, with `-` in the session and agents columns: the fleet view is the full inventory of what `grove open`/`grove launch` can act on, not just what is currently active. A project row's session cell is the live `<session_prefix><NAME>` session when one exists, `-` otherwise; its agents cell lists launched agent windows and their state, or `-`.

**Performance envelope (explicit):** cost is `(#roots × 1 readdir) + (#repos-with-.worktrees × 1 git subprocess) + 1 tmux subprocess + (#live-grove-sessions × 1 list-windows subprocess) + (#agent-windows × 1 pane probe)`. The unconditional project rows are free — they come from the ReadDir already performed. No caching, no daemon, no state file — git and tmux remain the only sources of truth, and a slow-status complaint someday is a reason to parallelize the independent per-repo/session calls with a bounded worker pool, still not to add state.

**Output:** tab-separated `<profile>\t<repo>\t<title>\t<branch>\t<path>\t<session>\t<agents>`, sorted by profile, repo, then project row before its worktree rows (title `-` for project rows, worktrees sorted by title); the cwd's repo sorts first within its profile. The agents cell is a comma-separated list such as `codex:busy,claude-fable:idle`, or `-`. `--json`: array of `{"profile": ..., "repo": ..., "title": ...|null, "branch": ...|null, "path": ..., "session": ...|null, "session_active": bool, "agents": [{"name": ..., "running": bool}]}`; `[]` when empty. The legacy repo-scoped `grove worktree --list` shim keeps its exact current 5-column TSV and JSON contract (`claude_running` included) for existing pipelines and the installed skill.

### 4.4 `grove open NAME [at PROFILE]`

- Resolution, exact names only:
  1. When inside a repo: the worktree-task session for that repo, `<session_prefix><repo>-<NAME>` — a task title shadows a same-named project only when run inside that repo, which is the intuitive reading.
  2. Otherwise (or no task match): a project named NAME among the repos the §4.3 scan discovers. With `at PROFILE`, only that profile's root is searched. Without it, if NAME exists under more than one profile root, `open` fails with a clear ambiguity error listing the qualified forms (`grove open api at personal` / `grove open api at work`) — it never guesses.
- If the target's worktree/project exists but its session does not: create the session via the same idempotent engine (a convenience, not a new capability), then connect.
- Connect: `tmux switch-client -t =<session>` when `$TMUX` is set, else exec `tmux attach -t =<session>` with inherited stdio. Exact-name targets only. This is the *only* grove command that connects the user to tmux; `new`/`work` keep printing attach instructions and exiting.
- If nothing resolves: error listing known candidates (from the same enumeration `status` uses). No `--json` (interactive by nature).
- **Known naming limitation**: two same-named repos under profiles that share a `session_prefix` derive the *same session name*, so even the `at` qualifier reaches one shared session. The fix is per-profile `session_prefix` values (one config line); `doctor` warns when duplicate project names share a prefix (§4.8).

### 4.5 `grove launch AGENT [on TARGET] [at PROFILE] to "MESSAGE" [--json]`

- **Canonical full form:** `grove launch <agent-name> on <worktree-title-or-project> to "<message>"`. The selected agent is mandatory and is supplied on every invocation; there is no default-agent config and no profile-based launch behavior.
- **Target resolution:** `on TARGET` first resolves a worktree title in the current repo, then a project from the same fleet inventory used by `status`/`open`. `at PROFILE` restricts project lookup and resolves duplicate project names. When `on` is omitted, the current directory must be inside an identifiable project or managed worktree; otherwise the command fails with candidate examples. `launch` requires the project/worktree to already exist and never creates either. If its tmux session is missing, Grove may prepare that session idempotently before launching.
- **Window and concurrency:** validate AGENT as a single safe executable/alias token and derive exact window name `agent-<agent-name>`. Create the window in the target session when absent, cwd'd to the target path. Reuse it only when `pane_current_command` is a shell; if it is busy, refuse without sending any keys. A different agent name gets a different window, so `codex` and `claude-fable` can run concurrently in the same workspace.
- **Invocation:** inside the target window's interactive shell, resolve AGENT with `command -v` so executables and shell aliases both work. Then send `<agent-name> '<message>'`, with the message single-quote-escaped as one argument, using literal key sending plus Enter. The generic v2 path performs no brand-specific trust-prompt automation.
- stdout: target path. `--json`: `{"path": ..., "profile": ..., "target": ..., "session": ..., "window": "agent-<agent-name>", "agent": ..., "launched": true}`. Missing tmux, an unresolved command/alias, unknown target, or a busy same-named window is an error and sends no launch line.

### 4.6 `grove finish TASK [--force] [--json]`

- Same contract as today's `worktree --rm` (registered-worktree guard, real-branch deletion, fixed order, only worktree removal fatal, `--force` mapping to `git worktree remove --force` + `git branch -D`) with **one addition**: before removing, probe all `agent-*` windows in the session (plus the legacy Claude window when present); if any are busy, refuse with the names and "finish anyway with --force". This closes a real gap — today nothing stops `--rm --force` from yanking a worktree out from under running agents.
- JSON: current `--rm` schema (`path`, `removed`, `session_killed`, `branch_deleted`) plus additive `profile`. Scope note: `finish` tears down worktree tasks; removing a whole *project* remains a manual act on purpose (deleting a repo is not workflow, it is destruction).

### 4.7 `grove publish [--public|--private] [--json]` — GitHub remote bootstrap

The missing second half of `grove new`: put the freshly created local repo on GitHub. One action, no contextual branching:

- Must run inside a git repo (any subdirectory; main root via the existing resolution). Repo name = basename of the main root. Profile = longest-prefix match of the main root, same as every other command — which is what makes owner selection automatic: a repo under `~/work/sequesto/repos` publishes to the work profile's owner, one under `~/projects` to the personal account.
- **Refuses when `origin` already exists** — the repo is already published; grove prints the existing remote URL and exits 1. This is the no-surprising-magic rule: `publish` never guesses at pushing branches, syncing, or PRs on an already-published repo.
- Requires `gh` on PATH and authenticated (`gh auth status`); a clean error otherwise — remote bootstrap is exactly what `gh` is for, and shelling out matches grove's git/tmux philosophy.
- **Initial commit if appropriate**: when the repo has no commits yet (`git rev-parse -q --verify HEAD` fails), run `git add -A` + `git commit -m "Initial commit"` so there is something to push (this is the state `grove new` leaves: README + template output, all intentional). When commits exist, touch nothing — publish never stages or commits in a repo with history.
- **Create + wire + push**: `gh repo create <target> --<visibility> --source . --remote origin --push`, where `<target>` is `<profile.publish.owner>/<name>` when the profile configures an owner (a user or an organization — `gh` treats both identically) and bare `<name>` (gh's default authenticated account) otherwise. Visibility comes from `profile.publish.visibility` (built-in default `private`); `--public`/`--private` are the only overrides, explicit and mutually exclusive — routine publishing needs no flags at all.
- stdout: the repository URL. `--json`: `{"repo": "<owner>/<name>", "url": ..., "private": bool, "initial_commit": bool, "pushed": true}`.
- Outward-facing by definition, so it is the one command the skill should always confirm before running — stating the exact target `owner/name` and visibility in the confirmation; the CLI itself stays non-interactive but logs the resolved target to stderr before acting.

### 4.8 `grove doctor [--json]`

Read-only report; exits 1 only on hard failures (git missing, config unparseable), 0 with warnings otherwise. Checks: git/tmux/`gh` presence + versions (and `gh auth status` when publish config is present); config parses; **undecoded config keys** (via `toml.MetaData.Undecoded()` — first time typos become visible); legacy flat keys present → explain that the Claude-specific values are retained only for old-command compatibility while printing the profile migration for general fields; profile roots exist; duplicate project names across profiles sharing a `session_prefix` (the §4.4 collision) → warn with the suggested per-profile prefix; template `steps`/`windows` argv[0]s; skill files present and matching the embedded copy; and, when inside a repo: worktree registrations whose directories are gone (prune candidates) and live `<prefix><repo>-*` sessions with no matching worktree (orphans). Doctor does not try to prevalidate arbitrary launch-time aliases; `launch` resolves those in the target interactive shell. Doctor never mutates anything — it prints remediation commands for the user to run.

## 5. Configuration schema v2

### 5.1 Shape

```toml
# ~/.config/grove/config.toml — every key optional, file optional, never written by grove
default_profile = "personal"

[defaults]                       # shared workflow fields, inherited by every profile
branch_prefix   = "sifatul/"
session_prefix  = "proj-"
tmux_windows    = ["edit", "shell", "server"]
copy_patterns   = [".env", ".env.*", "CLAUDE.local.md"]
create_dirs     = [".planning", ".tmp"]

[defaults.publish]
visibility = "private"

[profiles.personal]
root = "~/projects"
# publish.owner unset -> gh's default authenticated account

[profiles.work]
root = "~/work/sequesto/repos"
[profiles.work.publish]
owner = "sequesto"               # gh repo create sequesto/<name>

# Built-in templates cover reliable initialization only (steps, no windows).
# A user template overrides a built-in wholesale and may opt in to windows:
[templates.ts]
steps = [
  { argv = ["bun", "init", "-y"] },
  { argv = ["bun", "add", "-d", "typescript"], optional = true },
]
[templates.ts.windows]
server = ["bun", "run", "dev"]   # opt-in: only sensible if YOUR ts setup defines a dev script
```

Resolution order for any workspace field: profile value → `[defaults]` → built-in default (today's non-agent `Defaults()` values). Tilde expansion applies to `root`. There is no v2 `[agent]` or `[profiles.*.agent]` table: agent selection, command resolution, message, and window creation all belong to each `grove launch` invocation. `publish.visibility` must be `private` or `public` (load-time validation); `publish.owner` is a bare GitHub login/org name.

### 5.2 Templates: structured argv, no shell strings — semantics, built-in scope, and safety

A template has two capabilities, both argv-structured, executed differently because they do different jobs:

- **`steps`** — setup commands run once at scaffold time. Each step is `{ argv = [...], optional = false }`, executed via `exec.Command(argv[0], argv[1:]...)` with `Dir` = the new project dir, stdout/stderr → grove's stderr (stdout purity). **No shell is ever involved**: no quoting, no word-splitting, no injection surface; a config value like `"go; rm -rf ~"` is just a binary name that fails LookPath. `optional = true` steps log-and-continue on failure (e.g. a formatter); required steps abort the template with the failing argv echoed.
- **`windows`** — a table mapping a tmux window name to an argv to start there (dev server, test watcher). These necessarily run *inside the window's interactive shell* — a long-running visible process in a pane is their entire purpose — so grove converts the argv to a line by single-quote-escaping **each token independently** (the existing `ShellSingleQuote`) and joining with spaces, then sends it with the existing `SendKeysLiteral` + `SendEnter`, gated by the same is-shell pane guard as `launch`. The shell line is grove-assembled from structured tokens; no shell string ever appears in config. Windows not present in the profile's session, busy panes, or absent tmux are all notice-and-skip.

**Built-in scope — reliable initialization only.** The shipped templates are `go` = `[["go", "mod", "init", "{name}"]]`, `ts` = `[["bun", "init", "-y"]]`, `py` = `[["uv", "init", "--name", "{name}", "."]]` — steps only, **no built-in window commands**. The reason is correctness, not caution for its own sake: `go mod init` creates a module file but no runnable source, so a built-in `server = ["go", "run", "."]` would open a window onto an immediate compile error; `bun init -y` does not guarantee a `dev` script, so `["bun", "run", "dev"]` would fail the same way. A tool whose flagship command visibly errors out of the box teaches users to distrust it. **Tradeoff, stated plainly**: this costs the out-of-box "dev server already running" demo — a fresh `grove new api with ts` ends at "session ready" rather than "server running" — and buys the guarantee that everything grove starts by default actually works. Users who standardize their stacks opt in with three lines of template config (§5.1), which is also where the knowledge of *their* dev script actually lives. The alternative — a `files` starter-file capability (built-ins shipping an embedded `main.go` / `dev`-scripted `package.json` so window commands become guaranteed-runnable) — is a coherent, safe design (write-only into the just-created dir, never overwrite) but grows template scope and opinionation for this release; it is deferred as an open question (§12) rather than smuggled in.

- Placeholders `{name}` and `{path}` are substituted **per argv element, after tokenization** — a value can never split into extra arguments. Validation at load: non-empty argv, non-empty tokens, unknown `{placeholder}`s rejected with a clear error.
- Built-ins are defined in Go (not embedded TOML) and merged under user templates — a user `[templates.go]` fully replaces the built-in of the same name (replace, not merge, so behavior is predictable).
- Open default to confirm: the built-in `go` template uses `go mod init {name}`; users who want `github.com/sifatulrabbi/{name}` override the template (one line of config). A `{module_prefix}` variables system was considered and rejected for v1 — a general feature smuggled in through one use case.
- Templates apply to `new` only. Worktrees (`work`) inherit the repo's existing stack; per-profile window commands for worktrees are a plausible later idea, listed as a non-goal now.

### 5.3 Legacy key mapping (automatic, silent, tested)

When the file contains today's flat keys, the loader synthesizes: `profiles.personal.root = projects_dir`; if `work_dir`+`default_company` resolve, `profiles.work.root = <work_dir>/<default_company>/repos`; general workflow keys (`branch_prefix`, `session_prefix`, `tmux_windows`, `copy_patterns`, `create_dirs`) populate `[defaults]`. `default_profile = "personal"`. The existing `claude_command`, `claude_fallback`, `claude_window`, `kickoff_message`, and `trust_prompt_wait` values are loaded into a private **legacy compatibility** structure used only by `worktree --new --open-claude` and the legacy list/status mapping; they never become v2 profile/default fields and never affect `new`, `work`, or `launch`. No legacy key maps to `[defaults.publish]` (publishing is new; its built-in default is owner-unset + private). Explicit `[profiles.*]`/`[defaults]` tables always win over synthesized general fields. `grove new --work=<other-company>` keeps working because the legacy path derivation (`work_dir/<company>/repos`) is retained in the shim. Doctor reports legacy keys and clearly separates compatibility-only Claude settings from the suggested v2 profile config; grove never rewrites the file.

## 6. Backwards compatibility

1. **Old commands keep working verbatim**: `grove worktree --new/--list/--rm` and `grove new --work` become thin shims over the shared engine. Their stdout and JSON schemas and exit codes are pinned by golden tests. In particular, `worktree --new --open-claude` still reads the flat legacy Claude settings, performs its current fallback/trust behavior, and emits the same `claude_launched`/`trust_prompt_accepted` results. None of that behavior leaks into v2 profiles or commands.
2. **JSON schemas are frozen at the shims.** The shipped skill parses `path`, `branch`, `created`, `session`, `session_created`, `handoff_seeded`, `claude_launched`, `trust_prompt_accepted` (and `claude_running` from `--list`) — all preserved exactly. V2 workspace preparation has no launch fields; the new `launch` command reports the explicitly supplied agent, and new `status` reports an `agents` collection. Compatibility mapping remains at the shim boundary.
3. **The installed skill lags the binary.** Users run whatever SKILL.md was last installed; old skills issue old commands. Shims ship in the same release as the rewritten skill (propagation via the existing idempotent `grove skill install`) so both generations work simultaneously.
4. **On-disk artifacts don't change**: worktree paths (`.worktrees/<repo>-<title>`), branch names, worktree session names, exclude handling, handoff template — all identical, so pre-existing worktrees and sessions are picked up by `status`/`finish` with zero migration. (Synthesized legacy profiles keep `session_prefix = "proj-"` etc., which is what makes this true — pinned by an explicit test.) The only *new* artifact class is the project session `<session_prefix><NAME>` from the end-to-end `new`.
5. **Deprecation is staged inside one release, never abrupt**: v2 ships new verbs + shims + a one-line stderr deprecation notice on shims (stderr only — never contaminating stdout/JSON); a *later* release may add `Hidden: true` in help; removal is optional and unscheduled (personal tool — shims are cheap once they share the engine).

## 7. Safety review of the proposal

- **`open` attaching**: the user lives inside tmux (a mistake here kills their workspace). Requirements: `switch-client` (not nested `attach`) when `$TMUX` is set; every target exact-name (`=`); `open` performs no destructive tmux verb, ever; ambiguity is an error, never a guess. The existing fake-tmux harness already models prefix-matching, so wrong-session regressions are testable.
- **`launch` isolation** (§4.5): an agent name maps to an exact `agent-<name>` window, every tmux target uses exact matching, resolution happens in the target's interactive shell, the message is sent as one quoted argument, and a non-shell pane is a hard refusal. Launch never creates the project/worktree and never falls back to a different agent. Different names get different windows by construction.
- **`finish` busy-agent guard** (§4.6): net safety *gain* over `--rm`. `--force` retains today's documented blast radius (dirty worktree + unmerged branch + one or more busy agent windows); the skill's confirmation gate stays the human checkpoint.
- **Template `steps`**: no shell, LookPath-resolved argv[0], post-tokenization substitution, load-time validation (§5.2). Steps run only in a directory grove just created — never in an existing project.
- **Template `windows`**: the one place structured argv meets an interactive shell; safety = grove-controlled per-token single-quoting (config never contains a shell string), the is-shell pane guard, exact-name targets, and the fact that the argv comes from the user's own opt-in config acting on a directory grove just created. Built-ins ship none, so nothing runs in a pane by default that grove cannot guarantee works.
- **No automatic agent launch**: `new` and `work` contain no launch branch, profiles contain no agent choice, and `launch` always requires an explicit agent and message. Claude-specific fallback/folder-trust automation remains reachable only through the legacy `--open-claude` shim and retains its exact-marker restriction.
- **`publish`**: the only command that leaves the machine. Conservative by construction: refuses when `origin` exists (never re-publishes or "syncs"), private visibility unless the profile or an explicit flag says otherwise, owner resolved from durable config rather than guessed, target `owner/name` logged before acting and stated in the skill's confirmation, commits only in a zero-commit repo, no force-push capability at all.
- **`status`**: read-only by construction; the scan never descends past profile-root children and never touches repos it finds beyond `ReadDir`/`stat`/`git worktree list`.
- **`doctor`**: strictly read-only; prints remediation commands rather than running them (an orphan-session kill is exactly the kind of destructive tmux action that must stay in human hands).
- **`new` pipeline failure**: keep the directory, report precisely which stage failed; deleting a directory that a half-run template may have populated is the riskier behavior. Stages after the failure point are skipped; agent launch is never part of this pipeline.

## 8. Implementation boundaries

```
internal/config     schema v2: profiles, defaults-inheritance, templates (steps + windows), publish (owner/visibility), general legacy synthesis, validation (owner token, visibility enum, template argv rules); legacy Claude launch keys live in a separate compatibility-only view
internal/workflow   NEW — the engine extracted from cmd/worktree.go, generalized to serve both worktrees and projects: CreateWorktree(opts) (Result, error), CreateProject(opts), SetupSession(), StartWindowCommands(), List(), Remove(opts); logs to an injected io.Writer, returns structs, does no printing/encoding itself; new-path create functions never launch agents
internal/agent      NEW — explicit launch primitive: validate/derive `agent-<name>`, ensure/reuse the exact window, resolve executable or alias inside its interactive shell, busy-window refusal, quoted message send, and launched-agent window inspection for status/finish
internal/scaffold   NEW — template step runner: substitution, LookPath, exec, optional-step handling
internal/fleet      NEW — the status scan: profile-root enumeration (project rows for every repo), per-repo worktree listing, batched session probing, and name→repo resolution shared with `open` (thin composition of gitx/tmuxx/workflow primitives)
internal/gitx       + HasCommits, CurrentBranch, AddAllAndCommit (publish); WorktreesWithMissingDirs (doctor)
internal/ghx        NEW, tiny — gh wrapper: Available, AuthStatus, RepoCreate(target, visibility) (publish)
internal/tmuxx      + ListSessions (fleet/doctor), SwitchOrAttach (open; the one function allowed to connect a client)
internal/templates  unchanged (handoff note) — note the name collision with the new feature; the scaffold package is named to avoid it
cmd/                keywords.go (parser), work.go, launch.go, status.go, open.go, finish.go, publish.go, doctor.go; new.go rebuilt on the preparation pipeline (legacy --work path preserved); worktree.go shrinks to a shim over internal/workflow plus the compatibility-only Claude launcher
skills/grove/SKILL.md  rewritten to the new verbs (release-assembly stage)
```

The engine extraction is the linchpin: today `runWorktreeNew`/`runWorktreeList`/`runWorktreeRemove` interleave logic, stderr printing, and JSON encoding. Both command generations and the `new` pipeline must share worktree/project/session primitives, while explicit v2 launch and legacy Claude launch sit at separate boundaries so the old brand-specific behavior cannot become an accidental profile default. The extraction is proven by the existing test suite passing with stdout/JSON byte-identical.

## 9. Implementation plan — one release, three internal stages

Grove v2 is **a single product release**: all eight commands, the rewritten skill, and the docs ship together, because the skill and docs must describe one coherent interface and the shims guarantee nothing breaks in the meantime. The stages below are internal sequencing (each a worktree/PR that lands green on main), not separate releases.

### Stage A — Foundations (sequential; everything depends on this)

- **A1. Config schema v2** — `internal/config`: profile/defaults/template types (steps *and* windows), publish table (owner/visibility), inheritance resolution, general legacy-key synthesis (§5.3), separate compatibility-only legacy Claude settings, validation (owner token, visibility enum, template argv, placeholder names), `Resolve(repoRoot) Profile` longest-prefix lookup, `toml.MetaData` undecoded-keys exposure for doctor. Tests: default-only, legacy-only, mixed (new wins, old fills gaps), proof that legacy Claude keys do not enter resolved v2 profiles, inheritance chain profile→defaults→builtin, tilde expansion, every validation error, prefix resolution incl. nested roots, publish defaults (owner unset, private).
- **A2. Engine extraction with explicit compatibility boundary** — move create/list/remove/session logic from `cmd/worktree.go` into `internal/workflow` taking option structs + `Profile` + log `io.Writer`; generalize session setup to serve a project dir as well as a worktree. New-path `CreateWorktree`/`CreateProject` have no agent options or launch result fields. Keep the current Claude launcher callable only from `cmd/worktree.go`'s `--open-claude` shim, which maps to the frozen legacy JSON names. Definition of done: existing suite passes with **stdout/JSON byte-identical** and new tests prove v2 `new`/`work` never invoke launch code.
- **A3. Keyword parser** — `cmd/keywords.go`: fixed keyword set, one value each, order-free, duplicate rejection, tailored errors. Pure function + table tests.

### Stage B — Features (parallelizable across worktrees after Stage A)

- **B1. `grove work` + `grove finish`** — the worktree lifecycle pair on the new grammar. `work`: profile-driven preparation, `to GOAL`, no launch flags or fields; `finish`: guard every busy `agent-*` window (and the compatibility-only legacy Claude window) with `--force` bypass. Tests: fresh/reuse, goal seed/no-clobber, tmux absent, proof that no launch keys are sent, multi-agent busy guard, and guard refusal leaving everything untouched.
- **B2. `internal/scaffold` + end-to-end `grove new`** — step runner with fake `go`/`bun`/`uv` PATH shims asserting exact argv and substitution; built-in steps-only templates; the full §4.1 preparation pipeline including opt-in window commands; `--work` shim intact; failure handling (dir kept, stage named, later stages skipped). Tests: pipeline order `session → template window sends`, built-ins send **no** window commands, user window commands are quoted correctly, busy-pane skip, tmux-absent degradation, JSON with no launch fields, and an explicit assertion that no agent window is created.
- **B3. `internal/agent` + `grove launch`** — safe agent token/window derivation, shared fleet target resolver, cwd inference, `at PROFILE` disambiguation, session preparation for an existing target, interactive-shell `command -v`, literal quoted-message send, and same-name busy refusal. Tests: executable and alias resolution, exact `agent-<name>` targets, missing target, ambiguous target, current-target inference, missing command, absent tmux, same-agent busy refusal with zero keys sent, idle same-agent relaunch, and two different agents running in separate windows.
- **B4. `internal/fleet` + `grove status`** — the §4.3 scan plus `agent-*` window inventory. Tests: multi-root fixture, **project rows present for repos with no sessions and no worktrees**, direct-children-only boundary, live project-session rows, cwd-outside-roots inclusion, JSON `agents` array with multiple agents/states, and the legacy `worktree --list` shim byte-unchanged (`claude_running` included).
- **B5. `grove open`** — `tmuxx.SwitchOrAttach`, resolution order (task → project via the shared fleet lookup), `at PROFILE` qualifier, ambiguity error without it, session auto-create for an existing target, unknown-name error with candidates. Tests via fake tmux asserting exact argv (`switch-client -t =…` with `TMUX` set in env; `attach` otherwise), that no destructive tmux verbs are emitted, and the duplicate-name matrix.
- **B6. `internal/ghx` + `grove publish`** — gitx additions, `gh` detection/auth check, origin-exists refusal, zero-commit initial commit, owner/visibility resolution from the profile, `repo create` argv building, `--public`/`--private` overrides. Tests: fake `git`/`gh` PATH shims asserting argv — **`sequesto/name` when the work profile configures an owner, bare `name` for the personal profile**, `--private` by default, profile visibility and flag override precedence — plus refusal paths, initial-commit vs existing-history behavior, JSON. No network in tests.
- **B7. `grove doctor`** — check framework (name, pass/warn/fail, detail, remediation string), the checks from §4.8 including duplicate-name/shared-prefix and gh auth, plus clear reporting of compatibility-only legacy Claude keys. Tests: PATH manipulation for missing tools, config fixtures for undecoded/legacy keys and colliding project names, scratch repo with a pruned-dir worktree and a fake orphan session. Doctor has no configured-agent check.

### Stage C — Release assembly (sequential, after all of B)

- **C1. Skill + docs** — rewrite SKILL.md around the new verbs, teaching the canonical `grove launch AGENT on TARGET to "MESSAGE"` and the current-target shorthand; state prominently that `new`/`work` never launch agents and profiles never choose them. Preserve confirmation gates for `finish --force` and `publish`; move legacy forms to a compatibility appendix; add completion for keywords/profiles/templates and launch targets.
- **C2. Deprecation + release verification** — one-line stderr deprecation notices on shims (test: notices never touch stdout); run the full compatibility lock suite (golden JSONs with legacy `claude_*` names, TSV byte-equality for the legacy list, legacy config producing today's exact names and Claude behavior); e2e lifecycle on the built binary: `new x with go` → `launch codex on x to "inspect the scaffold"` (shimmed executable) → `publish` (shimmed gh) → `work on t` → `launch claude-fable on t to "implement the task"` → `status` (project/worktree rows plus agents) → `open t` → `finish t --force`. Tag the release.

## 10. Test plan summary

- **Unit**: config v2 matrix incl. proof that profiles contain no agent settings (A1), keyword parser including `launch` grammar (A3), scaffold substitution/validation (B2), agent token/window/message handling (B3), fleet scan boundaries and multi-agent inventory (B4), doctor checks (B7).
- **Command-level with fakes**: every new verb against faketmux + scratch repos, mirroring `cmd_test.go`; fake PATH shims for `go`/`bun`/`uv`/`gh` and agent executable/alias resolution; exact-window, busy-window, multi-agent, pipeline-order, and exact-argv/key assertions via shim logs.
- **Compatibility locks**: golden JSON for the three legacy schemas asserting `claude_launched`/`claude_running` survive at the shims (A2); the legacy `worktree --list` TSV byte-unchanged (B4); legacy config produces today's exact session/branch/path names and `--open-claude` behavior; v2 `new`/`work` remain launch-free even when those legacy keys exist.
- **E2e** (built binary, real git, gated like today's `e2e_test.go`): the full C2 lifecycle in a scratch environment, including two explicit agent names on separate targets.
- **Explicitly not tested against real tmux/agent services/GitHub/network** — consistent with the existing suite; any live tmux experiment follows the standing safety rules (unique `-L` socket on every command), but this plan needs none.

## 11. Explicit non-goals

- **No flag twins for keywords** (`--profile`/`--template`/`--goal` as alternates) — one canonical spelling.
- **No default agent, agent alias registry, agent launch command, auto-launch setting, or agent window setting in v2 config/profiles.** Agent choice is explicit on every `launch`. `claude_*` config survives only in the legacy compatibility structure and frozen old-command JSON.
- **No shell strings in config, no shell execution for template steps** — steps are argv-only exec. Template window commands are grove-assembled from structured tokens; explicit launch takes one validated command/alias token and one quoted message from the CLI.
- **No built-in template window commands, and no starter-file capability this release** — built-ins do reliable initialization only; window commands are opt-in user config (§5.2 states the tradeoff), and the `files` capability is deferred, not rejected (§12).
- **No config file writing or auto-migration** — grove remains read-only on its config; doctor prints suggested config, the user pastes it.
- **No recursive or unbounded status scanning, no daemon, no watch mode, no state file** — `status` reads direct children of profile roots per invocation; git and tmux remain the only sources of truth.
- **No PR creation, branch syncing, force-push, or release automation in `publish`** — remote bootstrap only; it refuses already-published repos rather than guessing intent. Homebrew publishing stays in its own track (`brew-support` worktree).
- **No attach or agent-launch behavior in `new`/`work`** — only `open` connects and only `launch` launches; the workspace-preparation commands do neither.
- **No `tmux kill-server` or broad session cleanup** — Grove may remove only an exact, fully resolved session it owns, using exact-name targeting. Tests use the fake tmux harness or isolated exact sessions and never touch the user's tmux server globally.
- **No worktree/session/branch renaming or on-disk migration** — existing artifacts are recognized as-is.
- **No project deletion via `finish`** — worktree teardown only; deleting a repo stays manual.
- **No template window commands for worktrees (`work`)** — templates apply to `new`; worktrees inherit the repo's stack. Plausible later as a profile field, out of scope now.
- **No new template variable system** (`{module_prefix}` etc.) — `{name}`/`{path}` only; richer needs are met by overriding a template.
- **No TUI; no go-git/libgit2; no tmux control-mode client** — subprocess wrappers stay.
- **No removal of legacy commands in this release** — shims + stderr notices ship; help-hiding and removal are later decisions.

## 12. Open questions (with recommended defaults so work can start)

1. **Built-in `go` template module path** — recommended: `go mod init {name}`, overridable; no variables feature.
2. **Starter-files template capability** (`files` writing an embedded runnable `main.go` / `dev`-scripted `package.json`, which would make built-in window commands guaranteed-correct) — recommended: defer to a later release; this release ships steps-only built-ins with windows as opt-in user config (§5.2).
3. **Template window commands: submit or pre-type?** — recommended: type *and* submit (an opted-in window command reflects the user's own stack, so it is expected to work; a failure fails visibly in its own pane). A per-window `submit = false` option is easy to add later.
4. **`grove open` when the target doesn't exist at all** — recommended: error with candidate list (never create a worktree or project as a side effect of `open`).
5. **`publish` with no `publish.owner` configured** — recommended: bare `<name>`, i.e. gh's default authenticated account, with the resolved target always logged before acting.
