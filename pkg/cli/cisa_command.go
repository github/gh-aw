package cli

// cisa_command.go: `gh aw cisa <run>` exports a Markdown evidence report for the
// CISA Secure Software Development Attestation Form from a single workflow run.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/spf13/cobra"
)

var cisaCommandLog = logger.New("cli:cisa_command")

const cisaCommandLong = `Export a Markdown evidence report for the CISA Secure Software Development
Attestation Form from a single workflow run.

The run is audited (artifacts and logs are downloaded and cached like ` + "`audit`" + `), and
evidence is mapped to the form's Section III clauses and their related NIST SSDF
tasks. Each clause is marked observed, not-observed, or unknown for this run only.

The report is evidence only. It is not an attestation and never states that a
practice is met. The form must be signed by the CEO or a designee, or be backed
by an approved third-party assessment.

The Markdown is printed to stdout and saved as cisa.md in the run's output directory.`

const cisaCommandExample = `  ` + string(constants.CLIExtensionPrefix) + ` cisa 1234567890
  ` + string(constants.CLIExtensionPrefix) + ` cisa https://github.com/owner/repo/actions/runs/1234567890
  ` + string(constants.CLIExtensionPrefix) + ` cisa 1234567890 --repo owner/repo --producer "Example Corp" --product-version 2.3.0
  ` + string(constants.CLIExtensionPrefix) + ` audit 1234567890 --cisa  # Equivalent alias`

// NewCISACommand creates the cisa command.
func NewCISACommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "cisa <run-id-or-url>",
		Short:   "Export a CISA secure software attestation evidence report for a run",
		Long:    cisaCommandLong,
		Example: cisaCommandExample,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			outputDir, _ := cmd.Flags().GetString("output")
			repoFlag, _ := cmd.Flags().GetString("repo")
			verbose, _ := cmd.Flags().GetBool("verbose")
			return runCISA(cmd, args[0], repoFlag, outputDir, verbose)
		},
	}
	addOutputFlag(cmd, defaultLogsOutputDir)
	addRepoFlag(cmd)
	addCISAFlags(cmd)
	RegisterDirFlagCompletion(cmd, "output")
	cmd.SetOut(os.Stdout)
	return cmd
}

func addCISAFlags(cmd *cobra.Command) {
	cmd.Flags().String("producer", "", "Software producer company name for Section II")
	cmd.Flags().String("product", "", "Product name for Section I (default: owner/repo)")
	cmd.Flags().String("product-version", "", "Product version for Section I (default: run head SHA)")
	cmd.Flags().String("contact", "", "Primary contact for Section II")
}

func getCISAOptions(cmd *cobra.Command) CISAOptions {
	opts := CISAOptions{GeneratedAt: time.Now().UTC()}
	opts.Producer, _ = cmd.Flags().GetString("producer")
	opts.Product, _ = cmd.Flags().GetString("product")
	opts.ProductVersion, _ = cmd.Flags().GetString("product-version")
	opts.Contact, _ = cmd.Flags().GetString("contact")
	return opts
}

func runCISA(cmd *cobra.Command, runIDOrURL, repoFlag, outputDir string, verbose bool) error {
	ctx := cmd.Context()
	components, err := parser.ParseRunURLExtended(runIDOrURL)
	if err != nil {
		return err
	}
	if components.JobID > 0 {
		return errors.New("cisa requires a run ID or run URL, not a job or step URL")
	}
	if err := applyAuditRepoFlag(ctx, repoFlag, components); err != nil {
		return err
	}
	cisaOpts := getCISAOptions(cmd)
	cisaOpts.Repository = components.Owner + "/" + components.Repo
	cisaCommandLog.Printf("Exporting CISA report: run=%d repo=%s", components.Number, cisaOpts.Repository)
	_, err = AuditWorkflowRun(ctx, components.Number, AuditOptions{
		Owner:     components.Owner,
		Repo:      components.Repo,
		Hostname:  components.Host,
		OutputDir: outputDir,
		Verbose:   verbose,
		CISA:      &cisaOpts,
	})
	return err
}

func renderCISAReport(data AuditData, runOutputDir string, opts CISAOptions) error {
	markdown := renderCISAMarkdown(buildCISAReport(data, opts))
	if runOutputDir != "" {
		if err := os.MkdirAll(runOutputDir, constants.DirPermSensitive); err != nil {
			return fmt.Errorf("failed to create output directory: %w", err)
		}
		path := filepath.Join(runOutputDir, cisaReportFile)
		if err := os.WriteFile(path, []byte(markdown), constants.FilePermSensitive); err != nil {
			return fmt.Errorf("failed to write CISA report: %w", err)
		}
		fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("CISA evidence report saved to "+path))
	}
	fmt.Fprint(os.Stdout, markdown)
	return nil
}
