package gitx

import "testing"

func TestValidateSlug(t *testing.T) {
	valid := []string{
		"test-title",
		"fix-auth",
		"feature_123",
		"v1.2.3",
		"abc",
		"a",
		"Feature-ABC",
		"UPPER_CASE",
	}
	for _, s := range valid {
		if err := ValidateSlug(s); err != nil {
			t.Errorf("ValidateSlug(%q) = %v, want nil", s, err)
		}
	}

	invalid := []string{
		"",              // empty
		"has space",     // space
		"foo/bar",       // path separator
		"-leading-dash", // leading dash
		".hidden",       // leading dot
		"a..b",          // double dot
		"weird~name",    // tilde
		"star*",         // glob char
		"colon:name",    // colon
		"tab\tname",     // tab
		".",             // bare dot
		"café",          // non-ASCII
	}
	for _, s := range invalid {
		if err := ValidateSlug(s); err == nil {
			t.Errorf("ValidateSlug(%q) = nil, want error", s)
		}
	}
}
