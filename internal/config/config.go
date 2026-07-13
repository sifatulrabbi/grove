// Package config loads grove's configuration, applying built-in defaults when
// no config file is present. It never writes to the config path.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// claudeCmdRe restricts claude_command / claude_fallback to a single safe
// shell token. Those values are interpolated UNQUOTED into the launch line
// (so a shell alias still resolves), so a value like "claude; rm -rf ~" would
// otherwise execute. Only letters, digits, and . _ / - are allowed.
var claudeCmdRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// Config holds all grove settings. Every field has a built-in default so the
// tool works with zero configuration. All keys in the TOML file are optional;
// unknown keys are ignored.
type Config struct {
	ProjectsDir    string   `toml:"projects_dir"`
	WorkDir        string   `toml:"work_dir"`
	DefaultCompany string   `toml:"default_company"`
	BranchPrefix   string   `toml:"branch_prefix"`
	CopyPatterns   []string `toml:"copy_patterns"`
	CreateDirs     []string `toml:"create_dirs"`
	SessionPrefix  string   `toml:"session_prefix"`
	TmuxWindows    []string `toml:"tmux_windows"`

	// ClaudeCommand is the Claude CLI grove tries first when launching an agent
	// with --open-claude. It is resolved inside the tmux window's interactive
	// shell (not via exec.LookPath), so it may be a shell alias.
	ClaudeCommand string `toml:"claude_command"`
	// ClaudeFallback is used when ClaudeCommand is not resolvable in that shell.
	ClaudeFallback string `toml:"claude_fallback"`
	// ClaudeWindow is the tmux window the Claude CLI is launched in.
	ClaudeWindow string `toml:"claude_window"`
	// KickoffMessage is the first message sent to the Claude CLI. The
	// placeholders {title}, {branch}, and {path} are substituted at launch.
	KickoffMessage string `toml:"kickoff_message"`
	// TrustPromptWait is how many seconds --open-claude watches the claude
	// window for Claude Code's folder-trust prompt and auto-accepts it. 0 (or
	// negative) disables the watcher entirely.
	TrustPromptWait int `toml:"trust_prompt_wait"`

	// V2 workspace configuration. These fields are additive: the flat fields
	// above remain the compatibility API for the legacy command surface.
	DefaultProfile string              `toml:"default_profile"`
	Defaults       ProfileDefaults     `toml:"defaults"`
	Profiles       map[string]Profile  `toml:"profiles"`
	Templates      map[string]Template `toml:"templates"`

	// UndecodedKeys records TOML keys unknown to grove. Loading remains lenient
	// for compatibility; doctor can use this list to surface likely typos.
	UndecodedKeys []string `toml:"-"`
}

// Defaults returns the built-in configuration used when no config file exists
// or when a given key is omitted from the file.
func Defaults() Config {
	cfg := Config{
		ProjectsDir:     "~/projects",
		WorkDir:         "~/work",
		DefaultCompany:  "sequesto",
		BranchPrefix:    "sifatul/",
		CopyPatterns:    []string{".env", ".env.*", "CLAUDE.local.md"},
		CreateDirs:      []string{".planning", ".tmp"},
		SessionPrefix:   "proj-",
		TmuxWindows:     []string{"edit", "shell", "server", "claude"},
		ClaudeCommand:   "claude-fable",
		ClaudeFallback:  "claude",
		ClaudeWindow:    "claude",
		KickoffMessage:  "/goal achieve the goal(s) in @.planning/HANDOFF.md",
		TrustPromptWait: 15,
	}
	setBuiltinV2(&cfg)
	return cfg
}

// DefaultPath returns the path grove reads its config from. It honours
// XDG_CONFIG_HOME and otherwise falls back to ~/.config/grove/config.toml.
func DefaultPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "grove", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %v", err)
	}
	return filepath.Join(home, ".config", "grove", "config.toml"), nil
}

// Load reads the config from the default path, falling back to built-in
// defaults when the file is absent.
func Load() (Config, error) {
	path, err := DefaultPath()
	if err != nil {
		return Defaults(), err
	}
	return LoadFrom(path)
}

// LoadFrom loads config from an explicit path. A missing file is not an error:
// the built-in defaults are returned. Values present in the file override the
// corresponding defaults; omitted keys keep their default.
func LoadFrom(path string) (Config, error) {
	cfg := Defaults()

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return expand(cfg), nil
	}
	if err != nil {
		return expand(cfg), fmt.Errorf("cannot read config %s: %v", path, err)
	}

	if err := toml.Unmarshal(data, &cfg); err != nil {
		return expand(cfg), fmt.Errorf("invalid config %s: %v", path, err)
	}

	var raw rawConfig
	metadata, err := toml.Decode(string(data), &raw)
	if err != nil {
		return expand(cfg), fmt.Errorf("invalid config %s: %v", path, err)
	}
	cfg = expand(cfg)
	if err := normalizeClaude(&cfg); err != nil {
		return cfg, err
	}
	if err := applyV2(&cfg, raw, metadata); err != nil {
		return cfg, fmt.Errorf("invalid config %s: %v", path, err)
	}
	return cfg, nil
}

// normalizeClaude fills empty claude_command / claude_fallback with their
// built-in defaults (so an explicit "" in the file does not produce a
// degenerate launch line) and rejects any value that is not a single safe
// shell token, since both are interpolated unquoted into the launch line.
func normalizeClaude(cfg *Config) error {
	d := Defaults()
	if strings.TrimSpace(cfg.ClaudeCommand) == "" {
		cfg.ClaudeCommand = d.ClaudeCommand
	}
	if strings.TrimSpace(cfg.ClaudeFallback) == "" {
		cfg.ClaudeFallback = d.ClaudeFallback
	}
	if !claudeCmdRe.MatchString(cfg.ClaudeCommand) {
		return fmt.Errorf("invalid claude_command %q: use only letters, digits, and the characters . _ / -", cfg.ClaudeCommand)
	}
	if !claudeCmdRe.MatchString(cfg.ClaudeFallback) {
		return fmt.Errorf("invalid claude_fallback %q: use only letters, digits, and the characters . _ / -", cfg.ClaudeFallback)
	}
	return nil
}

// expand applies tilde expansion to path-valued fields.
func expand(cfg Config) Config {
	cfg.ProjectsDir = ExpandTilde(cfg.ProjectsDir)
	cfg.WorkDir = ExpandTilde(cfg.WorkDir)
	for name, profile := range cfg.Profiles {
		profile.Root = ExpandTilde(profile.Root)
		cfg.Profiles[name] = profile
	}
	return cfg
}

// ExpandTilde replaces a leading ~ or ~/ with the user's home directory. If the
// home directory cannot be resolved, the path is returned unchanged.
func ExpandTilde(p string) string {
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
