package templates

import (
	"strings"
	"testing"
)

func TestRenderHandoffFillsGoal(t *testing.T) {
	out, err := RenderHandoff("ship the agent launcher")
	if err != nil {
		t.Fatalf("RenderHandoff() error = %v", err)
	}
	if !strings.Contains(out, "## Goal") {
		t.Errorf("output missing the Goal heading:\n%s", out)
	}
	if !strings.Contains(out, "ship the agent launcher") {
		t.Errorf("output missing the goal text:\n%s", out)
	}
	// The other sections must remain as placeholder prompts.
	for _, section := range []string{"## Current state", "## Next steps", "## Gotchas"} {
		if !strings.Contains(out, section) {
			t.Errorf("output missing the %q section:\n%s", section, out)
		}
	}
	// The template placeholder must have been substituted, not left literal.
	if strings.Contains(out, "{{.Goal}}") {
		t.Errorf("output still contains the raw template placeholder:\n%s", out)
	}
}

func TestRenderHandoffEscapesNothingButKeepsSpecialChars(t *testing.T) {
	// text/template does not HTML-escape, so single quotes and other markdown
	// characters in the goal survive verbatim.
	goal := "handle 'quotes' & <brackets> in the goal"
	out, err := RenderHandoff(goal)
	if err != nil {
		t.Fatalf("RenderHandoff() error = %v", err)
	}
	if !strings.Contains(out, goal) {
		t.Errorf("goal with special characters not preserved verbatim:\n%s", out)
	}
}
