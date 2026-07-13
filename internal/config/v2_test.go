package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeV2Config(t *testing.T, body string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestV2DefaultsAreAgentNeutral(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg, err := LoadFrom(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultProfile != "personal" {
		t.Fatalf("DefaultProfile = %q, want personal", cfg.DefaultProfile)
	}
	if got, want := cfg.Defaults.TmuxWindows, []string{"edit", "shell", "server"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("v2 tmux windows = %v, want %v", got, want)
	}
	if got, want := cfg.Profiles["personal"].Root, filepath.Join(home, "projects"); got != want {
		t.Errorf("personal root = %q, want %q", got, want)
	}
	if got, want := cfg.Profiles["work"].Root, filepath.Join(home, "work", "sequesto", "repos"); got != want {
		t.Errorf("work root = %q, want %q", got, want)
	}
	if cfg.Defaults.Publish.Visibility != VisibilityPrivate || cfg.Defaults.Publish.Owner != "" {
		t.Errorf("default publish = %+v, want owner unset and private", cfg.Defaults.Publish)
	}
}

func TestV2BuiltInTemplatesAreStepOnly(t *testing.T) {
	cfg := Defaults()
	want := map[string][]string{
		"go": {"go", "mod", "init", "{name}"},
		"ts": {"bun", "init", "-y"},
		"py": {"uv", "init", "--name", "{name}", "."},
	}
	for name, argv := range want {
		template, ok := cfg.Templates[name]
		if !ok {
			t.Errorf("missing built-in template %q", name)
			continue
		}
		if len(template.Steps) != 1 || !reflect.DeepEqual(template.Steps[0].Argv, argv) {
			t.Errorf("template %s steps = %+v, want argv %v", name, template.Steps, argv)
		}
		if len(template.Windows) != 0 {
			t.Errorf("template %s windows = %v, want none", name, template.Windows)
		}
	}
}

func TestV2LegacySynthesisAndExplicitTablesWin(t *testing.T) {
	path := writeV2Config(t, `
projects_dir = "~/legacy-personal"
work_dir = "~/legacy-work"
default_company = "acme"
branch_prefix = "legacy/"
session_prefix = "legacy-"
tmux_windows = ["legacy-shell"]

default_profile = "work"

[defaults]
session_prefix = "new-"
copy_patterns = []

[defaults.publish]
visibility = "public"

[profiles.work]
branch_prefix = "new/"

[profiles.work.publish]
owner = "acme-inc"
`)
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	home := os.Getenv("HOME")
	if got, want := cfg.Profiles["personal"].Root, filepath.Join(home, "legacy-personal"); got != want {
		t.Errorf("personal root = %q, want %q", got, want)
	}
	work := cfg.Profiles["work"]
	if got, want := work.Root, filepath.Join(home, "legacy-work", "acme", "repos"); got != want {
		t.Errorf("work root = %q, want %q", got, want)
	}
	if work.BranchPrefix != "new/" || work.SessionPrefix != "new-" {
		t.Errorf("resolved work profile = %+v, explicit profile/defaults should win", work)
	}
	if !reflect.DeepEqual(work.TmuxWindows, []string{"legacy-shell"}) {
		t.Errorf("work tmux windows = %v, want legacy gap fill", work.TmuxWindows)
	}
	if work.CopyPatterns == nil || len(work.CopyPatterns) != 0 {
		t.Errorf("work copy patterns = %#v, explicit empty list must be preserved", work.CopyPatterns)
	}
	if work.Publish != (PublishConfig{Owner: "acme-inc", Visibility: VisibilityPublic}) {
		t.Errorf("work publish = %+v", work.Publish)
	}
	if cfg.DefaultProfile != "work" {
		t.Errorf("default profile = %q, want work", cfg.DefaultProfile)
	}
}

func TestV2LegacyClaudeKeysDoNotAffectProfiles(t *testing.T) {
	path := writeV2Config(t, `
claude_command = "custom-claude"
claude_fallback = "other-claude"
claude_window = "special-agent"
kickoff_message = "do it"
trust_prompt_wait = 99
`)
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ClaudeCommand != "custom-claude" || cfg.ClaudeWindow != "special-agent" {
		t.Fatal("legacy Claude compatibility fields were not retained")
	}
	if got, want := cfg.Profiles["personal"].TmuxWindows, []string{"edit", "shell", "server"}; !reflect.DeepEqual(got, want) {
		t.Errorf("profile windows = %v, want agent-neutral %v", got, want)
	}
}

func TestV2CustomTemplateReplacesBuiltIn(t *testing.T) {
	path := writeV2Config(t, `
[templates.ts]
steps = [
  { argv = ["bun", "create", "{name}", "{path}"], optional = true },
]
[templates.ts.windows]
server = ["bun", "run", "dev"]
`)
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	template := cfg.Templates["ts"]
	if len(template.Steps) != 1 || !template.Steps[0].Optional || template.Steps[0].Argv[1] != "create" {
		t.Errorf("custom ts template = %+v", template)
	}
	if !reflect.DeepEqual(template.Windows["server"], []string{"bun", "run", "dev"}) {
		t.Errorf("custom ts windows = %v", template.Windows)
	}
}

func TestResolveUsesLongestProfileRootAndFallsBack(t *testing.T) {
	base := t.TempDir()
	cfg := Defaults()
	cfg.DefaultProfile = "personal"
	cfg.Profiles = map[string]Profile{
		"personal": {Name: "personal", Root: filepath.Join(base, "repos")},
		"nested":   {Name: "nested", Root: filepath.Join(base, "repos", "work")},
	}
	if got := cfg.Resolve(filepath.Join(base, "repos", "work", "api")); got.Name != "nested" {
		t.Errorf("Resolve(nested) = %q, want nested", got.Name)
	}
	if got := cfg.Resolve(filepath.Join(base, "repos-other", "api")); got.Name != "personal" {
		t.Errorf("Resolve(prefix collision) = %q, want fallback personal", got.Name)
	}
	if got := cfg.Resolve(filepath.Join(base, "elsewhere")); got.Name != "personal" {
		t.Errorf("Resolve(outside) = %q, want fallback personal", got.Name)
	}
}

func TestV2Validation(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"visibility", "[defaults.publish]\nvisibility = \"internal\"\n", "visibility"},
		{"owner slash", "[defaults.publish]\nowner = \"acme/team\"\n", "bare GitHub"},
		{"owner leading dash", "[defaults.publish]\nowner = \"-acme\"\n", "bare GitHub"},
		{"unknown default profile", "default_profile = \"missing\"\n", "default_profile"},
		{"profile root", "[profiles.other]\nbranch_prefix = \"x/\"\n", "profiles.other.root"},
		{"empty step argv", "[templates.bad]\nsteps = [{ argv = [] }]\n", "at least one token"},
		{"empty step token", "[templates.bad]\nsteps = [{ argv = [\"tool\", \"\"] }]\n", "must not be empty"},
		{"unknown placeholder", "[templates.bad]\nsteps = [{ argv = [\"tool\", \"{module}\"] }]\n", "unknown placeholder"},
		{"unclosed placeholder", "[templates.bad]\nsteps = [{ argv = [\"tool\", \"{name\"] }]\n", "unknown placeholder"},
		{"empty window argv", "[templates.bad.windows]\nserver = []\n", "at least one token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadFrom(writeV2Config(t, tt.body))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("LoadFrom() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestV2TracksUndecodedKeys(t *testing.T) {
	cfg, err := LoadFrom(writeV2Config(t, `
mispelled_key = true
[profiles.personal]
another_typo = "x"
`))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(cfg.UndecodedKeys, ",")
	if !strings.Contains(got, "mispelled_key") || !strings.Contains(got, "profiles.personal.another_typo") {
		t.Errorf("UndecodedKeys = %v, want both unknown keys", cfg.UndecodedKeys)
	}
}
