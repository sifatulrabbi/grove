// Package templates embeds grove's text templates (currently the handoff
// note seeded by `worktree --new --goal`) so `go install` users get them
// without a repo checkout. go:embed cannot reach outside its own package
// directory, which is why the embedded file lives here alongside this file,
// mirroring the skills package precedent.
package templates

import (
	"bytes"
	_ "embed"
	"text/template"
)

//go:embed handoff.md
var handoffMD string

// handoffTmpl is the parsed handoff template. It is parsed once at init; a
// parse failure here is a build-time authoring bug, so Must is appropriate.
var handoffTmpl = template.Must(template.New("handoff").Parse(handoffMD))

// RenderHandoff renders the handoff-note stub with the given goal text filling
// the Goal section. The remaining sections are placeholder prompts for a human
// (or agent) to complete.
func RenderHandoff(goal string) (string, error) {
	var buf bytes.Buffer
	if err := handoffTmpl.Execute(&buf, struct{ Goal string }{Goal: goal}); err != nil {
		return "", err
	}
	return buf.String(), nil
}
