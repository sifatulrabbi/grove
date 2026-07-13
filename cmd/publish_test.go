package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/testutil"
)

func TestPublishBootstrapsConfiguredOwnerPrivately(t *testing.T) {
	testutil.RequireGit(t)
	home := fakeHome(t)
	root := filepath.Join(home, "work", "acme", "repos", "api")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, root, "init", "-q")
	testutil.RunGit(t, root, "config", "user.email", "grove-test@example.com")
	testutil.RunGit(t, root, "config", "user.name", "grove test")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, home, `
default_profile = "personal"

[profiles.personal]
root = "~/projects"

[profiles.work]
root = "~/work/acme/repos"
[profiles.work.publish]
owner = "acme"
visibility = "private"
`)
	logPath := installFakeGH(t)
	t.Chdir(root)

	cmd := newPublishCmd()
	cmd.SetArgs(nil)
	stdout, stderr, err := captureCommandIO(t, cmd.Execute)
	if err != nil {
		t.Fatalf("publish error = %v (stderr=%s)", err, stderr)
	}
	if strings.TrimSpace(stdout) != "https://github.com/acme/api" {
		t.Fatalf("stdout = %q", stdout)
	}
	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(calls), "repo create acme/api --private --source . --remote origin --push") {
		t.Fatalf("gh calls = %q", calls)
	}
	if out := testutil.RunGit(t, root, "log", "-1", "--pretty=%s"); strings.TrimSpace(out) != "Initial commit" {
		t.Fatalf("commit subject = %q", out)
	}
}

func installFakeGH(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "gh.log")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$GH_FAKE_LOG"
if [ "$1" = "auth" ] && [ "$2" = "status" ]; then
  exit 0
fi
if [ "$1" = "repo" ] && [ "$2" = "create" ]; then
  printf 'https://github.com/%s\n' "$3"
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_FAKE_LOG", logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func captureCommandIO(t *testing.T, run func() error) (stdout, stderr string, runErr error) {
	t.Helper()
	oldStdout, oldStderr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW
	var outBuf, errBuf bytes.Buffer
	outDone := make(chan struct{})
	errDone := make(chan struct{})
	go func() { _, _ = io.Copy(&outBuf, outR); close(outDone) }()
	go func() { _, _ = io.Copy(&errBuf, errR); close(errDone) }()
	runErr = run()
	os.Stdout, os.Stderr = oldStdout, oldStderr
	_ = outW.Close()
	_ = errW.Close()
	<-outDone
	<-errDone
	return outBuf.String(), errBuf.String(), runErr
}
