package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sifatulrabbi/grove/internal/doctor"
)

func TestWriteDoctorPlain(t *testing.T) {
	report := doctor.Report{
		Checks: []doctor.Check{
			{Name: "git", Status: doctor.Pass, Detail: "found"},
			{Name: "tmux", Status: doctor.Warn, Detail: "not found", Suggestion: "install tmux"},
			{Name: "config", Status: doctor.Fail, Detail: "invalid"},
		},
		Summary: doctor.Summary{Passed: 1, Warnings: 1, Failures: 1},
	}
	var out bytes.Buffer
	writeDoctorPlain(&out, report)

	for _, want := range []string{
		"PASS  git: found",
		"WARN  tmux: not found",
		"suggestion: install tmux",
		"FAIL  config: invalid",
		"Summary: 1 passed, 1 warnings, 1 failures",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plain output = %q, want %q", out.String(), want)
		}
	}
}

func TestWriteDoctorJSON(t *testing.T) {
	want := doctor.Report{
		Checks:  []doctor.Check{{Name: "git", Status: doctor.Pass, Detail: "found"}},
		Summary: doctor.Summary{Passed: 1},
	}
	var out bytes.Buffer
	if err := writeDoctorJSON(&out, want); err != nil {
		t.Fatalf("writeDoctorJSON() error = %v", err)
	}
	var got doctor.Report
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("JSON output is invalid: %v\n%s", err, out.String())
	}
	if len(got.Checks) != 1 || got.Checks[0] != want.Checks[0] || got.Summary != want.Summary {
		t.Errorf("JSON report = %#v, want %#v", got, want)
	}
}

func TestNewDoctorCmdRejectsArguments(t *testing.T) {
	command := newDoctorCmd()
	command.SetArgs([]string{"extra"})
	if err := command.Execute(); err == nil {
		t.Fatal("doctor accepted an unexpected positional argument")
	}
}
