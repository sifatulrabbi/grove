// Package scaffold runs the setup steps for a new project template.
package scaffold

import (
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/sifatulrabbi/grove/internal/config"
)

// StepResult records one template step that was attempted.
type StepResult struct {
	Argv     []string
	Optional bool
	Err      error
}

// Result records the template steps that ran. Steps after a failed required
// step are not included because they were never attempted.
type Result struct {
	Steps []StepResult
}

// StepError reports a failed required template step.
type StepError struct {
	Index int
	Argv  []string
	Err   error
}

func (e *StepError) Error() string {
	return fmt.Sprintf("scaffold step %d %q failed: %v", e.Index+1, e.Argv, e.Err)
}

func (e *StepError) Unwrap() error { return e.Err }

// Run executes template setup steps in projectPath. Placeholders are replaced
// independently in every argv token, and commands are executed directly rather
// than through a shell. Child output and optional-failure notices go only to
// log; a nil log discards them.
func Run(template config.Template, projectName, projectPath string, log io.Writer) (Result, error) {
	if log == nil {
		log = io.Discard
	}

	result := Result{Steps: make([]StepResult, 0, len(template.Steps))}
	for i, step := range template.Steps {
		argv := substitute(step.Argv, projectName, projectPath)
		stepResult := StepResult{
			Argv:     argv,
			Optional: step.Optional,
		}

		if len(argv) == 0 {
			stepResult.Err = fmt.Errorf("argv is empty")
		} else {
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Dir = projectPath
			cmd.Stdout = log
			cmd.Stderr = log
			stepResult.Err = cmd.Run()
		}
		result.Steps = append(result.Steps, stepResult)

		if stepResult.Err == nil {
			continue
		}

		stepErr := &StepError{Index: i, Argv: argv, Err: stepResult.Err}
		if !step.Optional {
			return result, stepErr
		}
		fmt.Fprintf(log, "optional %v; continuing\n", stepErr)
	}

	return result, nil
}

func substitute(argv []string, projectName, projectPath string) []string {
	result := make([]string, len(argv))
	for i, token := range argv {
		token = strings.ReplaceAll(token, "{name}", projectName)
		result[i] = strings.ReplaceAll(token, "{path}", projectPath)
	}
	return result
}
