package config

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	VisibilityPrivate = "private"
	VisibilityPublic  = "public"
)

var publishOwnerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)

// PublishConfig controls the destination chosen by grove publish. An empty
// Owner deliberately means the account authenticated by gh.
type PublishConfig struct {
	Owner      string `toml:"owner"`
	Visibility string `toml:"visibility"`
}

// ProfileDefaults are workspace settings inherited by every profile.
// Agent selection intentionally does not belong here.
type ProfileDefaults struct {
	BranchPrefix  string        `toml:"branch_prefix"`
	CopyPatterns  []string      `toml:"copy_patterns"`
	CreateDirs    []string      `toml:"create_dirs"`
	SessionPrefix string        `toml:"session_prefix"`
	TmuxWindows   []string      `toml:"tmux_windows"`
	Publish       PublishConfig `toml:"publish"`
}

// Profile is a fully resolved workspace profile. Fields omitted in TOML have
// already inherited from [defaults] when Config is returned by LoadFrom.
type Profile struct {
	Name          string        `toml:"-"`
	Root          string        `toml:"root"`
	BranchPrefix  string        `toml:"branch_prefix"`
	CopyPatterns  []string      `toml:"copy_patterns"`
	CreateDirs    []string      `toml:"create_dirs"`
	SessionPrefix string        `toml:"session_prefix"`
	TmuxWindows   []string      `toml:"tmux_windows"`
	Publish       PublishConfig `toml:"publish"`
}

// TemplateStep is one setup process executed directly, without a shell.
type TemplateStep struct {
	Argv     []string `toml:"argv"`
	Optional bool     `toml:"optional"`
}

// Template describes new-project initialization and opt-in tmux window
// commands. Both forms are argv arrays; no shell command strings are accepted.
type Template struct {
	Steps   []TemplateStep      `toml:"steps"`
	Windows map[string][]string `toml:"windows"`
}

// Resolve selects the profile whose root is the longest path prefix of
// repoRoot. When no profile contains repoRoot, it returns DefaultProfile.
func (c Config) Resolve(repoRoot string) Profile {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)

	best := ""
	bestLen := -1
	for _, name := range names {
		profile := c.Profiles[name]
		if profile.Root == "" || !pathContains(profile.Root, repoRoot) {
			continue
		}
		rootLen := len(filepath.Clean(profile.Root))
		if rootLen > bestLen {
			best, bestLen = name, rootLen
		}
	}
	if best != "" {
		return c.Profiles[best]
	}
	return c.Profiles[c.DefaultProfile]
}

func pathContains(root, path string) bool {
	root = filepath.Clean(root)
	path = filepath.Clean(path)
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func builtinProfileDefaults() ProfileDefaults {
	return ProfileDefaults{
		BranchPrefix:  "sifatul/",
		CopyPatterns:  []string{".env", ".env.*", "CLAUDE.local.md"},
		CreateDirs:    []string{".planning", ".tmp"},
		SessionPrefix: "proj-",
		TmuxWindows:   []string{"edit", "shell", "server"},
		Publish:       PublishConfig{Visibility: VisibilityPrivate},
	}
}

func builtinTemplates() map[string]Template {
	return map[string]Template{
		"go": {Steps: []TemplateStep{{Argv: []string{"go", "mod", "init", "{name}"}}}},
		"ts": {Steps: []TemplateStep{{Argv: []string{"bun", "init", "-y"}}}},
		"py": {Steps: []TemplateStep{{Argv: []string{"uv", "init", "--name", "{name}", "."}}}},
	}
}

func setBuiltinV2(cfg *Config) {
	defaults := builtinProfileDefaults()
	cfg.DefaultProfile = "personal"
	cfg.Defaults = defaults
	cfg.Profiles = map[string]Profile{
		"personal": profileFromDefaults("personal", cfg.ProjectsDir, defaults),
		"work":     profileFromDefaults("work", filepath.Join(cfg.WorkDir, cfg.DefaultCompany, "repos"), defaults),
	}
	cfg.Templates = builtinTemplates()
}

func profileFromDefaults(name, root string, defaults ProfileDefaults) Profile {
	return Profile{
		Name: name, Root: root,
		BranchPrefix: defaults.BranchPrefix, CopyPatterns: cloneStrings(defaults.CopyPatterns),
		CreateDirs: cloneStrings(defaults.CreateDirs), SessionPrefix: defaults.SessionPrefix,
		TmuxWindows: cloneStrings(defaults.TmuxWindows), Publish: defaults.Publish,
	}
}

// rawConfig exists only to distinguish omitted v2 fields from explicitly
// empty ones. toml.MetaData supplies presence information.
type rawConfig struct {
	ProjectsDir     string   `toml:"projects_dir"`
	WorkDir         string   `toml:"work_dir"`
	DefaultCompany  string   `toml:"default_company"`
	BranchPrefix    string   `toml:"branch_prefix"`
	CopyPatterns    []string `toml:"copy_patterns"`
	CreateDirs      []string `toml:"create_dirs"`
	SessionPrefix   string   `toml:"session_prefix"`
	TmuxWindows     []string `toml:"tmux_windows"`
	ClaudeCommand   string   `toml:"claude_command"`
	ClaudeFallback  string   `toml:"claude_fallback"`
	ClaudeWindow    string   `toml:"claude_window"`
	KickoffMessage  string   `toml:"kickoff_message"`
	TrustPromptWait int      `toml:"trust_prompt_wait"`

	DefaultProfile string                `toml:"default_profile"`
	Defaults       rawProfileDefaults    `toml:"defaults"`
	Profiles       map[string]rawProfile `toml:"profiles"`
	Templates      map[string]Template   `toml:"templates"`
}

type rawProfileDefaults struct {
	BranchPrefix  string           `toml:"branch_prefix"`
	CopyPatterns  []string         `toml:"copy_patterns"`
	CreateDirs    []string         `toml:"create_dirs"`
	SessionPrefix string           `toml:"session_prefix"`
	TmuxWindows   []string         `toml:"tmux_windows"`
	Publish       rawPublishConfig `toml:"publish"`
}

type rawProfile struct {
	Root          string           `toml:"root"`
	BranchPrefix  string           `toml:"branch_prefix"`
	CopyPatterns  []string         `toml:"copy_patterns"`
	CreateDirs    []string         `toml:"create_dirs"`
	SessionPrefix string           `toml:"session_prefix"`
	TmuxWindows   []string         `toml:"tmux_windows"`
	Publish       rawPublishConfig `toml:"publish"`
}

type rawPublishConfig struct {
	Owner      string `toml:"owner"`
	Visibility string `toml:"visibility"`
}

func applyV2(cfg *Config, raw rawConfig, md toml.MetaData) error {
	defaults := builtinProfileDefaults()

	// Explicit legacy general keys fill v2 gaps. Compatibility-only Claude
	// keys are intentionally absent from this mapping.
	if md.IsDefined("branch_prefix") {
		defaults.BranchPrefix = cfg.BranchPrefix
	}
	if md.IsDefined("copy_patterns") {
		defaults.CopyPatterns = cloneStrings(cfg.CopyPatterns)
	}
	if md.IsDefined("create_dirs") {
		defaults.CreateDirs = cloneStrings(cfg.CreateDirs)
	}
	if md.IsDefined("session_prefix") {
		defaults.SessionPrefix = cfg.SessionPrefix
	}
	if md.IsDefined("tmux_windows") {
		defaults.TmuxWindows = cloneStrings(cfg.TmuxWindows)
	}

	applyRawDefaults(&defaults, raw.Defaults, md)
	if err := validatePublish("defaults.publish", defaults.Publish); err != nil {
		return err
	}

	profiles := map[string]Profile{
		"personal": profileFromDefaults("personal", cfg.ProjectsDir, defaults),
		"work":     profileFromDefaults("work", filepath.Join(cfg.WorkDir, cfg.DefaultCompany, "repos"), defaults),
	}
	for name, rp := range raw.Profiles {
		root := ""
		if existing, ok := profiles[name]; ok {
			root = existing.Root
		}
		profile := profileFromDefaults(name, root, defaults)
		applyRawProfile(&profile, rp, md, name)
		profile.Root = ExpandTilde(profile.Root)
		if strings.TrimSpace(profile.Root) == "" {
			return fmt.Errorf("profiles.%s.root must not be empty", name)
		}
		if err := validatePublish("profiles."+name+".publish", profile.Publish); err != nil {
			return err
		}
		profiles[name] = profile
	}

	defaultProfile := "personal"
	if md.IsDefined("default_profile") {
		defaultProfile = raw.DefaultProfile
	}
	if _, ok := profiles[defaultProfile]; !ok {
		return fmt.Errorf("default_profile %q does not name a configured profile", defaultProfile)
	}

	templates := builtinTemplates()
	for name, template := range raw.Templates {
		if err := validateTemplate(name, template); err != nil {
			return err
		}
		templates[name] = cloneTemplate(template)
	}

	cfg.DefaultProfile = defaultProfile
	cfg.Defaults = defaults
	cfg.Profiles = profiles
	cfg.Templates = templates
	cfg.UndecodedKeys = cfg.UndecodedKeys[:0]
	for _, key := range md.Undecoded() {
		cfg.UndecodedKeys = append(cfg.UndecodedKeys, key.String())
	}
	return nil
}

func applyRawDefaults(dst *ProfileDefaults, raw rawProfileDefaults, md toml.MetaData) {
	if md.IsDefined("defaults", "branch_prefix") {
		dst.BranchPrefix = raw.BranchPrefix
	}
	if md.IsDefined("defaults", "copy_patterns") {
		dst.CopyPatterns = cloneStrings(raw.CopyPatterns)
	}
	if md.IsDefined("defaults", "create_dirs") {
		dst.CreateDirs = cloneStrings(raw.CreateDirs)
	}
	if md.IsDefined("defaults", "session_prefix") {
		dst.SessionPrefix = raw.SessionPrefix
	}
	if md.IsDefined("defaults", "tmux_windows") {
		dst.TmuxWindows = cloneStrings(raw.TmuxWindows)
	}
	if md.IsDefined("defaults", "publish", "owner") {
		dst.Publish.Owner = raw.Publish.Owner
	}
	if md.IsDefined("defaults", "publish", "visibility") {
		dst.Publish.Visibility = raw.Publish.Visibility
	}
}

func applyRawProfile(dst *Profile, raw rawProfile, md toml.MetaData, name string) {
	prefix := []string{"profiles", name}
	defined := func(parts ...string) bool { return md.IsDefined(append(prefix, parts...)...) }
	if defined("root") {
		dst.Root = raw.Root
	}
	if defined("branch_prefix") {
		dst.BranchPrefix = raw.BranchPrefix
	}
	if defined("copy_patterns") {
		dst.CopyPatterns = cloneStrings(raw.CopyPatterns)
	}
	if defined("create_dirs") {
		dst.CreateDirs = cloneStrings(raw.CreateDirs)
	}
	if defined("session_prefix") {
		dst.SessionPrefix = raw.SessionPrefix
	}
	if defined("tmux_windows") {
		dst.TmuxWindows = cloneStrings(raw.TmuxWindows)
	}
	if defined("publish", "owner") {
		dst.Publish.Owner = raw.Publish.Owner
	}
	if defined("publish", "visibility") {
		dst.Publish.Visibility = raw.Publish.Visibility
	}
}

func validatePublish(path string, publish PublishConfig) error {
	if publish.Visibility != VisibilityPrivate && publish.Visibility != VisibilityPublic {
		return fmt.Errorf("%s.visibility must be %q or %q, got %q", path, VisibilityPrivate, VisibilityPublic, publish.Visibility)
	}
	if publish.Owner != "" && !publishOwnerRe.MatchString(publish.Owner) {
		return fmt.Errorf("%s.owner %q must be a bare GitHub login or organization name", path, publish.Owner)
	}
	return nil
}

func validateTemplate(name string, template Template) error {
	for i, step := range template.Steps {
		if err := validateArgv(step.Argv); err != nil {
			return fmt.Errorf("templates.%s.steps[%d].argv: %v", name, i, err)
		}
	}
	for window, argv := range template.Windows {
		if strings.TrimSpace(window) == "" {
			return fmt.Errorf("templates.%s.windows contains an empty window name", name)
		}
		if err := validateArgv(argv); err != nil {
			return fmt.Errorf("templates.%s.windows.%s: %v", name, window, err)
		}
	}
	return nil
}

func validateArgv(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("must contain at least one token")
	}
	for i, token := range argv {
		if token == "" {
			return fmt.Errorf("token %d must not be empty", i)
		}
		left := strings.ReplaceAll(strings.ReplaceAll(token, "{name}", ""), "{path}", "")
		if strings.ContainsAny(left, "{}") {
			return fmt.Errorf("token %d contains an unknown placeholder: %q (only {name} and {path} are supported)", i, token)
		}
	}
	return nil
}

func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	return append([]string{}, in...)
}

func cloneTemplate(in Template) Template {
	out := Template{Steps: make([]TemplateStep, len(in.Steps))}
	for i, step := range in.Steps {
		out.Steps[i] = TemplateStep{Argv: cloneStrings(step.Argv), Optional: step.Optional}
	}
	if in.Windows != nil {
		out.Windows = make(map[string][]string, len(in.Windows))
		for name, argv := range in.Windows {
			out.Windows[name] = cloneStrings(argv)
		}
	}
	return out
}
