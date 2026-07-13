package cmd

import (
	"fmt"
	"io"
	"os"

	"charm.land/glamour/v2"
	"github.com/charmbracelet/x/term"
	"github.com/sifatulrabbi/grove/docs"
	"github.com/spf13/cobra"
)

const defaultUsageWidth = 80

func newUsageCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "usage",
		Short: "Show Grove's complete usage guide",
		Long:  "Render Grove's complete embedded usage guide with terminal-friendly Markdown formatting.",
		Args:  cobra.NoArgs,
		RunE:  runUsage,
	}
}

func runUsage(cmd *cobra.Command, _ []string) error {
	out := cmd.OutOrStdout()
	fd, interactive := terminalFD(out)
	if !interactive {
		_, err := out.Write(docs.UsageMD)
		return err
	}

	width := defaultUsageWidth
	if terminalWidth, _, err := term.GetSize(fd); err == nil && terminalWidth > 0 {
		width = terminalWidth
	}

	style := os.Getenv("GLAMOUR_STYLE")
	if style == "" {
		style = "dark"
	}
	if os.Getenv("NO_COLOR") != "" {
		style = "notty"
	}

	renderer, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(style),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return fmt.Errorf("prepare usage renderer: %w", err)
	}

	rendered, err := renderer.RenderBytes(docs.UsageMD)
	if err != nil {
		return fmt.Errorf("render usage guide: %w", err)
	}
	_, err = out.Write(rendered)
	return err
}

func terminalFD(w io.Writer) (uintptr, bool) {
	file, ok := w.(interface{ Fd() uintptr })
	if !ok {
		return 0, false
	}
	fd := file.Fd()
	return fd, term.IsTerminal(fd)
}
