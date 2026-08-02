package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/sifatulrabbi/grove/internal/doctor"
	"github.com/sifatulrabbi/grove/internal/tmuxx"
	"github.com/spf13/cobra"
)

func newDoctorCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "doctor",
		Short: "Check Grove's local setup",
		Long:  "Run read-only checks for tools, configuration, profiles, templates, skills, worktrees, and tmux sessions.",
		Args:  cobra.NoArgs,
		RunE:  runDoctor,
	}
	c.Flags().Bool("json", false, "print a structured JSON report")
	return c
}

func runDoctor(cmd *cobra.Command, _ []string) error {
	report := doctor.Run(doctor.Options{Tmux: tmuxx.DefaultClient()})
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if jsonOutput {
		if err := writeDoctorJSON(cmd.OutOrStdout(), report); err != nil {
			return err
		}
	} else {
		writeDoctorPlain(cmd.OutOrStdout(), report)
	}
	if report.HasFailures() {
		return errors.New("doctor found one or more failures")
	}
	return nil
}

func writeDoctorPlain(out io.Writer, report doctor.Report) {
	for _, check := range report.Checks {
		fmt.Fprintf(out, "%-4s  %s: %s\n", strings.ToUpper(string(check.Status)), check.Name, check.Detail)
		if check.Suggestion != "" {
			fmt.Fprintf(out, "      suggestion: %s\n", check.Suggestion)
		}
	}
	fmt.Fprintf(out, "\nSummary: %d passed, %d warnings, %d failures\n", report.Summary.Passed, report.Summary.Warnings, report.Summary.Failures)
}

func writeDoctorJSON(out io.Writer, report doctor.Report) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
