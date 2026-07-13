package cmd

import (
	"fmt"
	"strings"
)

// keywordSpec describes one positional keyword and the value it consumes.
// ValueName is used only to make parse errors specific to the command grammar.
type keywordSpec struct {
	Name      string
	ValueName string
}

// parseKeywordArgs parses order-independent keyword/value pairs such as
// "at work with go". Every allowed keyword consumes exactly one following
// argument and may appear at most once. Whether a particular keyword is
// required is command-specific and intentionally left to the caller.
func parseKeywordArgs(command string, args []string, allowed ...keywordSpec) (map[string]string, error) {
	byName := make(map[string]keywordSpec, len(allowed))
	for _, spec := range allowed {
		byName[spec.Name] = spec
	}

	values := make(map[string]string, len(allowed))
	for len(args) > 0 {
		name := args[0]
		spec, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("%s: unexpected %q; expected %s", command, name, keywordChoices(allowed))
		}
		if _, duplicate := values[name]; duplicate {
			return nil, fmt.Errorf("%s: %q can only be used once", command, name)
		}
		if len(args) == 1 {
			return nil, fmt.Errorf("%s: missing %s after %q", command, spec.ValueName, name)
		}

		values[name] = args[1]
		args = args[2:]
	}

	return values, nil
}

func keywordChoices(specs []keywordSpec) string {
	choices := make([]string, 0, len(specs))
	for _, spec := range specs {
		choices = append(choices, fmt.Sprintf("%s <%s>", spec.Name, spec.ValueName))
	}

	switch len(choices) {
	case 0:
		return "no more arguments"
	case 1:
		return choices[0]
	case 2:
		return choices[0] + " or " + choices[1]
	default:
		return strings.Join(choices[:len(choices)-1], ", ") + ", or " + choices[len(choices)-1]
	}
}
