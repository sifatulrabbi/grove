package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/skills"
)

// This file tests `grove skill install` in isolation from cmd_test.go (which
// a parallel slice is actively editing) to avoid stepping on its edits, while
// reusing the shared runCLI/fakeHome/assert* helpers defined there.

// ---------------------------------------------------------------------------
// grove skill install
// ---------------------------------------------------------------------------

func claudeSkillPath(home string) string {
	return filepath.Join(home, ".claude", "skills", "grove", "SKILL.md")
}

func agentsSkillPath(home string) string {
	return filepath.Join(home, ".agents", "skills", "grove", "SKILL.md")
}

func TestSkillInstallFreshHomeCreatesBothTargets(t *testing.T) {
	home := fakeHome(t)

	claudePath := claudeSkillPath(home)
	agentsPath := agentsSkillPath(home)

	stdout, stderr, err := runCLI(t, []string{"skill", "install"})
	if err != nil {
		t.Fatalf("grove skill install error = %v (stderr=%s)", err, stderr)
	}

	assertIsDir(t, filepath.Join(home, ".agents", "skills"))
	assertIsDir(t, filepath.Join(home, ".claude", "skills", "grove"))
	assertFileContent(t, claudePath, string(skills.GroveSkillMD))
	assertFileContent(t, agentsPath, string(skills.GroveSkillMD))

	wantStdout := claudePath + "\n" + agentsPath + "\n"
	if stdout != wantStdout {
		t.Errorf("stdout = %q, want %q", stdout, wantStdout)
	}
	if !strings.Contains(stderr, "installed skill: "+claudePath) {
		t.Errorf("stderr = %q, want it to mention installing %s", stderr, claudePath)
	}
	if !strings.Contains(stderr, "installed skill: "+agentsPath) {
		t.Errorf("stderr = %q, want it to mention installing %s", stderr, agentsPath)
	}
}

func TestSkillInstallSecondRunIsUpToDate(t *testing.T) {
	home := fakeHome(t)
	claudePath := claudeSkillPath(home)
	agentsPath := agentsSkillPath(home)

	if _, _, err := runCLI(t, []string{"skill", "install"}); err != nil {
		t.Fatalf("first run error = %v", err)
	}
	claudeInfo, err := os.Stat(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	agentsInfo, err := os.Stat(agentsPath)
	if err != nil {
		t.Fatal(err)
	}

	stdout, stderr, err := runCLI(t, []string{"skill", "install"})
	if err != nil {
		t.Fatalf("second run error = %v (stderr=%s)", err, stderr)
	}

	wantStdout := claudePath + "\n" + agentsPath + "\n"
	if stdout != wantStdout {
		t.Errorf("stdout = %q, want %q", stdout, wantStdout)
	}
	if !strings.Contains(stderr, "skill up to date: "+claudePath) {
		t.Errorf("stderr = %q, want it to mention %s is up to date", stderr, claudePath)
	}
	if !strings.Contains(stderr, "skill up to date: "+agentsPath) {
		t.Errorf("stderr = %q, want it to mention %s is up to date", stderr, agentsPath)
	}

	assertFileContent(t, claudePath, string(skills.GroveSkillMD))
	assertFileContent(t, agentsPath, string(skills.GroveSkillMD))

	claudeInfo2, err := os.Stat(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	agentsInfo2, err := os.Stat(agentsPath)
	if err != nil {
		t.Fatal(err)
	}
	if claudeInfo.ModTime() != claudeInfo2.ModTime() {
		t.Errorf("%s mtime changed on a no-op re-run: %v -> %v", claudePath, claudeInfo.ModTime(), claudeInfo2.ModTime())
	}
	if agentsInfo.ModTime() != agentsInfo2.ModTime() {
		t.Errorf("%s mtime changed on a no-op re-run: %v -> %v", agentsPath, agentsInfo.ModTime(), agentsInfo2.ModTime())
	}
}

func TestSkillInstallRestoresTamperedTarget(t *testing.T) {
	home := fakeHome(t)
	claudePath := claudeSkillPath(home)
	agentsPath := agentsSkillPath(home)

	if _, _, err := runCLI(t, []string{"skill", "install"}); err != nil {
		t.Fatalf("first run error = %v", err)
	}

	// Tamper with only the claude target.
	if err := os.WriteFile(claudePath, []byte("tampered content"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, stderr, err := runCLI(t, []string{"skill", "install"})
	if err != nil {
		t.Fatalf("grove skill install error = %v (stderr=%s)", err, stderr)
	}

	if !strings.Contains(stderr, "updated skill: "+claudePath) {
		t.Errorf("stderr = %q, want it to mention updating the tampered %s", stderr, claudePath)
	}
	if !strings.Contains(stderr, "skill up to date: "+agentsPath) {
		t.Errorf("stderr = %q, want it to mention %s is still up to date", stderr, agentsPath)
	}
	assertFileContent(t, claudePath, string(skills.GroveSkillMD))
	assertFileContent(t, agentsPath, string(skills.GroveSkillMD))
}

func TestSkillInstallAgentsTargetParentIsFileErrors(t *testing.T) {
	home := fakeHome(t)
	claudePath := claudeSkillPath(home)

	// ~/.agents/skills pre-exists as a plain file, not a directory, so
	// installSkillFile's MkdirAll for the agents target must fail cleanly.
	agentsSkills := filepath.Join(home, ".agents", "skills")
	if err := os.MkdirAll(filepath.Dir(agentsSkills), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentsSkills, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, err := runCLI(t, []string{"skill", "install"})
	if err == nil {
		t.Fatal("grove skill install error = nil, want an error when ~/.agents/skills is a file")
	}
	if strings.Count(strings.TrimSpace(err.Error()), "\n") != 0 {
		t.Errorf("error = %q, want a clean one-line message", err.Error())
	}

	// The claude target (installed first) still succeeded; its path was
	// already printed to stdout before the agents target failed.
	assertFileContent(t, claudePath, string(skills.GroveSkillMD))
	if !strings.Contains(stdout, claudePath) {
		t.Errorf("stdout = %q, want it to contain the successfully installed claude path %s", stdout, claudePath)
	}
	if !strings.Contains(stderr, "installed skill: "+claudePath) {
		t.Errorf("stderr = %q, want it to mention installing %s", stderr, claudePath)
	}

	// No partial write under the ~/.agents/skills file: it must remain a
	// plain file with its original content, not a directory.
	info, statErr := os.Stat(agentsSkills)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if info.IsDir() {
		t.Fatalf("%s became a directory, want it to remain the pre-existing file untouched", agentsSkills)
	}
	assertFileContent(t, agentsSkills, "not a directory")
}

// ---------------------------------------------------------------------------
// grove skill (bare)
// ---------------------------------------------------------------------------

func TestSkillBareErrors(t *testing.T) {
	fakeHome(t)

	_, _, err := runCLI(t, []string{"skill"})
	if err == nil {
		t.Fatal("grove skill error = nil, want an error for a bare invocation with no subcommand")
	}
	if !strings.Contains(err.Error(), "install") {
		t.Errorf("error = %v, want it to mention the 'install' subcommand", err)
	}
}
