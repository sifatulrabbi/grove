package scaffold

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/config"
)

func TestRunSubstitutesPerTokenAndRoutesChildOutputToLog(t *testing.T) {
	projectPath := t.TempDir()
	record := filepath.Join(t.TempDir(), "record")
	installFake(t, "record-step", 0, `
printf 'cwd=%s\n' "$PWD" >> "$SCAFFOLD_RECORD"
i=0
for arg in "$@"; do
  printf 'arg%d=%s\n' "$i" "$arg" >> "$SCAFFOLD_RECORD"
  i=$((i + 1))
done
printf 'child stdout\n'
printf 'child stderr\n' >&2
`)
	t.Setenv("SCAFFOLD_RECORD", record)

	template := config.Template{Steps: []config.TemplateStep{{
		Argv: []string{
			"record-step",
			"--name={name}",
			"{path}",
			"{path}/src/{name}",
			"plain",
		},
	}}}
	var log bytes.Buffer
	processStdout := filepath.Join(t.TempDir(), "stdout")
	stdoutFile, err := os.Create(processStdout)
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = stdoutFile
	t.Cleanup(func() { os.Stdout = oldStdout })

	result, err := Run(template, "my-app", projectPath, &log)
	os.Stdout = oldStdout
	if closeErr := stdoutFile.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if stdout, readErr := os.ReadFile(processStdout); readErr != nil || len(stdout) != 0 {
		t.Errorf("process stdout = %q, %v; want empty", stdout, readErr)
	}

	wantArgv := []string{
		"record-step",
		"--name=my-app",
		projectPath,
		projectPath + "/src/my-app",
		"plain",
	}
	if len(result.Steps) != 1 {
		t.Fatalf("len(Result.Steps) = %d, want 1", len(result.Steps))
	}
	if !reflect.DeepEqual(result.Steps[0].Argv, wantArgv) {
		t.Errorf("step argv = %#v, want %#v", result.Steps[0].Argv, wantArgv)
	}
	if result.Steps[0].Err != nil {
		t.Errorf("step error = %v, want nil", result.Steps[0].Err)
	}

	recorded, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	wantRecord := fmt.Sprintf(
		"cwd=%s\narg0=--name=my-app\narg1=%s\narg2=%s/src/my-app\narg3=plain\n",
		projectPath, projectPath, projectPath,
	)
	if string(recorded) != wantRecord {
		t.Errorf("fake executable record = %q, want %q", recorded, wantRecord)
	}
	if got := log.String(); got != "child stdout\nchild stderr\n" {
		t.Errorf("log = %q, want child stdout and stderr only", got)
	}
	if !reflect.DeepEqual(template.Steps[0].Argv, []string{"record-step", "--name={name}", "{path}", "{path}/src/{name}", "plain"}) {
		t.Error("Run mutated the template argv")
	}
}

func TestRunContinuesAfterOptionalFailureAndLogsIt(t *testing.T) {
	projectPath := t.TempDir()
	record := filepath.Join(t.TempDir(), "record")
	installFake(t, "optional-failure", 17, `printf 'optional child output\n'`)
	installFake(t, "after-optional", 0, `printf 'continued\n' >> "$SCAFFOLD_RECORD"`)
	t.Setenv("SCAFFOLD_RECORD", record)

	template := config.Template{Steps: []config.TemplateStep{
		{Argv: []string{"optional-failure", "one"}, Optional: true},
		{Argv: []string{"after-optional", "two"}},
	}}
	var log bytes.Buffer

	result, err := Run(template, "project", projectPath, &log)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil for optional failure", err)
	}
	if len(result.Steps) != 2 {
		t.Fatalf("len(Result.Steps) = %d, want 2", len(result.Steps))
	}
	if result.Steps[0].Err == nil {
		t.Error("optional failed step error = nil")
	}
	if result.Steps[1].Err != nil {
		t.Errorf("following step error = %v, want nil", result.Steps[1].Err)
	}
	if got := log.String(); !strings.Contains(got, "optional scaffold step 1") || !strings.Contains(got, "continuing") {
		t.Errorf("log = %q, want optional-failure notice", got)
	}
	if got, err := os.ReadFile(record); err != nil || string(got) != "continued\n" {
		t.Errorf("following step record = %q, %v; want continued", got, err)
	}
}

func TestRunStopsAfterRequiredFailure(t *testing.T) {
	projectPath := t.TempDir()
	record := filepath.Join(t.TempDir(), "record")
	installFake(t, "required-failure", 23, `printf 'required child output\n' >&2`)
	installFake(t, "after-required", 0, `printf 'should not run\n' >> "$SCAFFOLD_RECORD"`)
	t.Setenv("SCAFFOLD_RECORD", record)

	template := config.Template{Steps: []config.TemplateStep{
		{Argv: []string{"required-failure", "one"}},
		{Argv: []string{"after-required", "two"}},
	}}
	var log bytes.Buffer

	result, err := Run(template, "project", projectPath, &log)
	if err == nil {
		t.Fatal("Run() error = nil, want required-step failure")
	}
	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("Run() error = %T, want *StepError", err)
	}
	if stepErr.Index != 0 || !reflect.DeepEqual(stepErr.Argv, []string{"required-failure", "one"}) {
		t.Errorf("StepError = %#v, want index 0 and exact argv", stepErr)
	}
	if len(result.Steps) != 1 {
		t.Fatalf("len(Result.Steps) = %d, want only attempted required step", len(result.Steps))
	}
	if result.Steps[0].Err == nil {
		t.Error("failed step error = nil")
	}
	if _, statErr := os.Stat(record); !os.IsNotExist(statErr) {
		t.Errorf("later step record exists (stat error %v); later step must not run", statErr)
	}
	if got := log.String(); got != "required child output\n" {
		t.Errorf("log = %q, want required child's stderr", got)
	}
}

func TestRunDoesNotInterpretShellSyntax(t *testing.T) {
	projectPath := t.TempDir()
	record := filepath.Join(t.TempDir(), "record")
	createdByShell := filepath.Join(t.TempDir(), "must-not-exist")
	installFake(t, "literal-args", 0, `printf '%s\n' "$1" > "$SCAFFOLD_RECORD"`)
	t.Setenv("SCAFFOLD_RECORD", record)
	shellSyntax := "literal; touch " + createdByShell

	result, err := Run(config.Template{Steps: []config.TemplateStep{{
		Argv: []string{"literal-args", shellSyntax},
	}}}, "project", projectPath, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(result.Steps) != 1 || result.Steps[0].Argv[1] != shellSyntax {
		t.Fatalf("step argv = %#v, want literal shell syntax", result.Steps)
	}
	if got, err := os.ReadFile(record); err != nil || string(got) != shellSyntax+"\n" {
		t.Errorf("recorded arg = %q, %v; want literal token", got, err)
	}
	if _, err := os.Stat(createdByShell); !os.IsNotExist(err) {
		t.Errorf("shell syntax was interpreted; target stat error = %v", err)
	}
}

func TestRunEmptyTemplate(t *testing.T) {
	result, err := Run(config.Template{}, "project", t.TempDir(), nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(result.Steps) != 0 {
		t.Errorf("len(Result.Steps) = %d, want 0", len(result.Steps))
	}
}

func TestRunEmptyArgvReturnsStructuredFailure(t *testing.T) {
	result, err := Run(config.Template{Steps: []config.TemplateStep{{}}}, "project", t.TempDir(), nil)
	if err == nil {
		t.Fatal("Run() error = nil, want empty-argv failure")
	}
	var stepErr *StepError
	if !errors.As(err, &stepErr) || !strings.Contains(stepErr.Error(), "argv is empty") {
		t.Fatalf("Run() error = %v, want structured empty-argv StepError", err)
	}
	if len(result.Steps) != 1 || result.Steps[0].Err == nil {
		t.Errorf("Result.Steps = %#v, want one failed attempted step", result.Steps)
	}
}

func installFake(t *testing.T, name string, exitCode int, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("PATH shim uses a POSIX shell")
	}

	dir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nset -eu\n" + body + fmt.Sprintf("\nexit %d\n", exitCode)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
