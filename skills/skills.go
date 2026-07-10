// Package skills embeds grove's shipped agent skill(s) so that `go install`
// users get them without a repo checkout. go:embed cannot reach outside its
// own package directory (no "../" patterns), which is why this lives in its
// own tiny package under skills/ rather than being embedded directly from
// cmd: cmd needs grove/SKILL.md, which sits one level below cmd's own
// directory tree.
package skills

import _ "embed"

// GroveSkillMD is the content of skills/grove/SKILL.md, grove's Claude
// Code / agent skill, embedded verbatim at build time.
//
//go:embed grove/SKILL.md
var GroveSkillMD []byte
