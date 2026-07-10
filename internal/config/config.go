// Package config loads grove's configuration, applying built-in defaults when
// no config file is present. It never writes to the config path.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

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
}

// Defaults returns the built-in configuration used when no config file exists
// or when a given key is omitted from the file.
func Defaults() Config {
	return Config{
		ProjectsDir:    "~/projects",
		WorkDir:        "~/work",
		DefaultCompany: "sequesto",
		BranchPrefix:   "sifatul/",
		CopyPatterns:   []string{".env", ".env.*", "CLAUDE.local.md"},
		CreateDirs:     []string{".planning", ".tmp"},
		SessionPrefix:  "proj-",
		TmuxWindows:    []string{"edit", "shell", "server", "claude"},
	}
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
	return expand(cfg), nil
}

// expand applies tilde expansion to path-valued fields.
func expand(cfg Config) Config {
	cfg.ProjectsDir = ExpandTilde(cfg.ProjectsDir)
	cfg.WorkDir = ExpandTilde(cfg.WorkDir)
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
