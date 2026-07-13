// Package docs embeds Grove's user-facing documentation in the binary.
package docs

import _ "embed"

// UsageMD is the complete Grove usage guide.
//
//go:embed USAGE.md
var UsageMD []byte
