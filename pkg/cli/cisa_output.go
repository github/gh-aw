package cli

// cisa_output.go: flags and output for `gh aw audit <run> --cisa`, which exports a
// Markdown evidence report for the CISA Secure Software Development Attestation Form.

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/spf13/cobra"
)

func addCISAFlags(cmd *cobra.Command) {
	cmd.Flags().String("producer", "", "Software producer company name for Section II (requires --cisa)")
	cmd.Flags().String("product", "", "Product name for Section I (requires --cisa; default: owner/repo)")
	cmd.Flags().String("product-version", "", "Product version for Section I (requires --cisa; default: run head SHA)")
	cmd.Flags().String("contact", "", "Primary contact for Section II (requires --cisa)")
}

func getCISAOptions(cmd *cobra.Command) CISAOptions {
	opts := CISAOptions{GeneratedAt: time.Now().UTC()}
	opts.Producer, _ = cmd.Flags().GetString("producer")
	opts.Product, _ = cmd.Flags().GetString("product")
	opts.ProductVersion, _ = cmd.Flags().GetString("product-version")
	opts.Contact, _ = cmd.Flags().GetString("contact")
	return opts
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

// collectCISARunEvidence reads source-specific evidence from the run directory.
func collectCISARunEvidence(run WorkflowRun, runOutputDir string) CISARunEvidence {
	ev := CISARunEvidence{WorkflowPath: run.WorkflowPath}
	runDir := firstNonEmpty(run.LogsPath, runOutputDir)
	if runDir == "" {
		return ev
	}
	if fw, err := analyzeFirewallLogs(runDir, false); err == nil && fw != nil && fw.TotalRequests > 0 {
		ev.FirewallLog = fw
	}
	detection := readThreatDetectionEvidence(runDir)
	ev.DetectionVerdict = detection.HasVerdict
	if detection.HasVerdict {
		ev.DetectionThreats = detection.Verdict.threatKinds()
	}
	run.LogsPath = runDir
	ev.DetectionNotStarted = threatDetectionExecutionNotStarted(run)
	return ev
}
