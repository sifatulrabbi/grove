package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/sifatulrabbi/grove/internal/config"
	"github.com/sifatulrabbi/grove/internal/gitx"
	"github.com/spf13/cobra"
)

// workSentinel is the value cobra assigns when --work is given without an
// explicit "=company", signalling a fallback to the configured default_company.
// It must be printable: cobra renders NoOptDefVal verbatim in --help.
const workSentinel = "default"

// newNewCmd builds a fresh "new" subcommand. See newRootCmd for why this is
// a constructor rather than a package-level *cobra.Command.
func newNewCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "new <name> [--work[=<company>]]",
		Short: "Create a new project repository",
		Long: "Create a new project directory, run git init, and add an empty README.md.\n\n" +
			"By default the project is created under projects_dir (~/projects).\n" +
			"With --work it is created under work_dir/<company>/repos. --work with no\n" +
			"value uses default_company from config.\n\n" +
			"The created path is printed to stdout so it can be composed, e.g.\n" +
			"  cd \"$(grove new my-app)\"",
		Args: cobra.ExactArgs(1),
		RunE: runNew,
	}
	c.Flags().String("work", "", "create under work_dir/<company>/repos (defaults to default_company)")
	// Enable `--work` without a value; the sentinel means "use default_company".
	c.Flags().Lookup("work").NoOptDefVal = workSentinel
	return c
}

func runNew(cmd *cobra.Command, args []string) error {
	name := args[0]

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	base := cfg.ProjectsDir
	if cmd.Flags().Changed("work") {
		company, _ := cmd.Flags().GetString("work")
		if company == workSentinel {
			company = cfg.DefaultCompany
		}
		if company == "" {
			return fmt.Errorf("--work needs a company: pass --work=<company> or set default_company in config")
		}
		base = filepath.Join(cfg.WorkDir, company, "repos")
	}

	target := filepath.Join(base, name)

	if info, err := os.Stat(target); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s exists and is not a directory", target)
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s already exists and is not empty", target)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %v", target, err)
	}

	if err := gitx.Init(target); err != nil {
		return err
	}

	readme := filepath.Join(target, "README.md")
	if err := os.WriteFile(readme, []byte{}, 0o644); err != nil {
		return fmt.Errorf("cannot create README.md: %v", err)
	}

	fmt.Fprintf(os.Stderr, "created project at %s\n", target)
	fmt.Fprintln(os.Stdout, target)
	return nil
}
