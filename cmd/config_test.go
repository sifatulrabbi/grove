package cmd

import (
	"strings"
	"testing"
)

func TestConfigShowReportsResolvedInheritedProfile(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	t.Chdir(repo)
	stdout, stderr, err := runCLI(t, []string{"config", "show", "--json"})
	if err != nil {
		t.Fatalf("config show error = %v (stderr=%s)", err, stderr)
	}
	obj := decodeJSONObject(t, stdout)
	if obj["profile"] != "personal" || obj["branch_prefix"] != "sifatul/" || obj["session_prefix"] != "proj-" {
		t.Fatalf("resolved config = %v", obj)
	}
	patterns := obj["copy_patterns"].([]any)
	if len(patterns) < 2 || patterns[1] != ".env.*" {
		t.Fatalf("copy patterns = %v, want inherited .env.*", patterns)
	}
	windows := obj["tmux_windows"].([]any)
	if strings.Join([]string{windows[0].(string), windows[1].(string), windows[2].(string)}, ",") != "edit,shell,server" {
		t.Fatalf("tmux windows = %v", windows)
	}
}

func TestConfigShowRejectsUnknownProfile(t *testing.T) {
	_, repo := cleanFixtureRepo(t)
	t.Chdir(repo)
	_, _, err := runCLI(t, []string{"config", "show", "at", "missing"})
	if err == nil || !strings.Contains(err.Error(), "unknown profile") {
		t.Fatalf("error = %v, want unknown profile", err)
	}
}
