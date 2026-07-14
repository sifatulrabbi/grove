package cmd

import (
	"reflect"
	"testing"
)

func TestParseKeywordArgs(t *testing.T) {
	tests := []struct {
		name    string
		command string
		args    []string
		allowed []keywordSpec
		want    map[string]string
		wantErr string
	}{
		{
			name:    "new accepts no optional keywords",
			command: "new",
			allowed: newKeywordSpecs(),
			want:    map[string]string{},
		},
		{
			name:    "new accepts keywords in grammar order",
			command: "new",
			args:    []string{"at", "work", "with", "go", "to", "create the API"},
			allowed: newKeywordSpecs(),
			want: map[string]string{
				"at":   "work",
				"with": "go",
				"to":   "create the API",
			},
		},
		{
			name:    "keywords are order independent",
			command: "new",
			args:    []string{"to", "create the API", "with", "go", "at", "work"},
			allowed: newKeywordSpecs(),
			want: map[string]string{
				"at":   "work",
				"with": "go",
				"to":   "create the API",
			},
		},
		{
			name:    "work grammar",
			command: "work",
			args:    []string{"on", "fix-auth", "to", "fix the redirect", "at", "work"},
			allowed: []keywordSpec{
				{Name: "on", ValueName: "task"},
				{Name: "to", ValueName: "goal"},
				{Name: "at", ValueName: "profile"},
			},
			want: map[string]string{
				"on": "fix-auth",
				"to": "fix the redirect",
				"at": "work",
			},
		},
		{
			name:    "launch grammar",
			command: "launch",
			args:    []string{"with", "opencode run", "on", "fix-auth", "at", "work", "to", "fix the redirect loop"},
			allowed: []keywordSpec{
				{Name: "with", ValueName: "command"},
				{Name: "on", ValueName: "target"},
				{Name: "at", ValueName: "profile"},
				{Name: "to", ValueName: "message"},
			},
			want: map[string]string{
				"with": "opencode run",
				"on":   "fix-auth",
				"at":   "work",
				"to":   "fix the redirect loop",
			},
		},
		{
			name:    "duplicate keyword",
			command: "new",
			args:    []string{"at", "work", "at", "personal"},
			allowed: newKeywordSpecs(),
			wantErr: `new: "at" can only be used once`,
		},
		{
			name:    "missing value",
			command: "launch",
			args:    []string{"on", "fix-auth", "to"},
			allowed: []keywordSpec{
				{Name: "on", ValueName: "target"},
				{Name: "at", ValueName: "profile"},
				{Name: "to", ValueName: "message"},
			},
			wantErr: `launch: missing message after "to"`,
		},
		{
			name:    "unexpected token lists tailored choices",
			command: "new",
			args:    []string{"on", "task"},
			allowed: newKeywordSpecs(),
			wantErr: `new: unexpected "on"; expected at <profile>, with <template>, or to <goal>`,
		},
		{
			name:    "stray value after a pair",
			command: "launch",
			args:    []string{"on", "fix-auth", "extra"},
			allowed: []keywordSpec{{Name: "on", ValueName: "target"}},
			wantErr: `launch: unexpected "extra"; expected on <target>`,
		},
		{
			name:    "no allowed keywords",
			command: "status",
			args:    []string{"extra"},
			wantErr: `status: unexpected "extra"; expected no more arguments`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseKeywordArgs(tt.command, tt.args, tt.allowed...)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("parseKeywordArgs() error = nil, want %q", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Fatalf("parseKeywordArgs() error = %q, want %q", err, tt.wantErr)
				}
				if got != nil {
					t.Errorf("parseKeywordArgs() = %#v on error, want nil", got)
				}
				return
			}

			if err != nil {
				t.Fatalf("parseKeywordArgs() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseKeywordArgs() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func newKeywordSpecs() []keywordSpec {
	return []keywordSpec{
		{Name: "at", ValueName: "profile"},
		{Name: "with", ValueName: "template"},
		{Name: "to", ValueName: "goal"},
	}
}
