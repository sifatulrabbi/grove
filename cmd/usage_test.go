package cmd

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"charm.land/glamour/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sifatulrabbi/grove/docs"
)

func TestUsageWritesCompleteMarkdownWhenRedirected(t *testing.T) {
	stdout, stderr, err := runCLI(t, []string{"usage"})
	if err != nil {
		t.Fatalf("grove usage error = %v (stderr=%s)", err, stderr)
	}
	if stdout != string(docs.UsageMD) {
		t.Errorf("stdout does not match the complete embedded USAGE.md")
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestUsageRejectsArguments(t *testing.T) {
	_, _, err := runCLI(t, []string{"usage", "extra"})
	if err == nil {
		t.Fatal("grove usage extra error = nil, want an argument error")
	}
}

func TestUsageMarkdownIsEmbeddedFromSource(t *testing.T) {
	source, err := os.ReadFile("../docs/USAGE.md")
	if err != nil {
		t.Fatalf("read docs/USAGE.md: %v", err)
	}
	if !bytes.Equal(docs.UsageMD, source) {
		t.Fatal("embedded usage guide differs from docs/USAGE.md")
	}
}

func TestUsageTerminalRendererFormatsMarkdown(t *testing.T) {
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle("dark"),
		glamour.WithWordWrap(defaultUsageWidth),
	)
	if err != nil {
		t.Fatalf("new renderer: %v", err)
	}

	rendered, err := renderer.RenderBytes(docs.UsageMD)
	if err != nil {
		t.Fatalf("render usage: %v", err)
	}
	styledOutput := string(rendered)
	if !strings.Contains(styledOutput, "\x1b[") {
		t.Error("rendered output has no ANSI styling")
	}
	output := ansi.Strip(styledOutput)
	if !strings.Contains(output, "Grove usage") || !strings.Contains(output, "Legacy compatibility") {
		t.Error("rendered output does not include content from the beginning and end of the guide")
	}
}
