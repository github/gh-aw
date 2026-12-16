// This file provides command-line interface functionality for gh-aw.
// This file (logs_parsing_firewall.go) contains functionality for parsing
// and analyzing firewall logs from workflow runs.
//
// Key responsibilities:
//   - Locating firewall logs in various directory structures
//   - Running JavaScript firewall log parser
//   - Generating markdown summaries of firewall activity

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/nodejs"
)

var logsParsingFirewallLog = logger.New("cli:logs_parsing_firewall")

type firewallSummaryRequest struct {
	LogsDir string `json:"logs_dir"`
}

type firewallSummaryReply struct {
	Markdown string `json:"markdown"`
}

var summarizeFirewallLogs = nodejs.Bind[firewallSummaryRequest, firewallSummaryReply](
	setup.JavaScript.Module("parse_firewall_logs.cjs"),
	"summarize",
)

// parseFirewallLogs runs the JavaScript firewall log parser and writes markdown to firewall.md
func parseFirewallLogs(ctx context.Context, runDir string, verbose bool) error {
	logsParsingFirewallLog.Printf("Parsing firewall logs in: %s", runDir)

	// Check if squid logs directory exists in the run directory
	// The logs could be in several locations depending on the AWF version and artifact structure.
	logsDir, err := findFirewallLogsDir(runDir)
	if err != nil {
		return err
	}
	if logsDir == "" {
		logsParsingFirewallLog.Print("No firewall logs found, skipping parsing")
		// No firewall logs found - this is not an error, just skip parsing
		if verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("No firewall logs found in %s, skipping firewall log parsing", filepath.Base(runDir))))
		}
		return nil
	}

	if verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Found firewall logs in "+logsDir))
	}

	absoluteLogsDir, err := filepath.Abs(logsDir)
	if err != nil {
		return fmt.Errorf("failed to resolve firewall logs directory: %w", err)
	}

	reply, err := nodejs.Call(ctx, nodejs.Default(), summarizeFirewallLogs, firewallSummaryRequest{LogsDir: absoluteLogsDir})
	if err != nil {
		return fmt.Errorf("failed to execute firewall parser script: %w", err)
	}

	// Write the output to firewall.md in the run directory
	firewallMdPath := filepath.Join(runDir, "firewall.md")
	if err := os.WriteFile(firewallMdPath, []byte(strings.TrimSpace(reply.Markdown)), constants.FilePermPublic); err != nil {
		return fmt.Errorf("failed to write firewall.md: %w", err)
	}

	return nil
}

func dirHasMatchingFiles(dir string, globPattern string) (bool, error) {
	if !fileutil.DirExists(dir) {
		return false, nil
	}

	files, err := filepath.Glob(filepath.Join(dir, globPattern))
	if err != nil {
		return false, fmt.Errorf("failed to find firewall log files in %s: %w", dir, err)
	}

	return len(files) > 0, nil
}

func findFirewallLogsDir(runDir string) (string, error) {
	for _, candidate := range []struct {
		path        string
		description string
	}{
		{
			path:        filepath.Join(runDir, "sandbox", "firewall", "logs", "squid-logs"),
			description: "sandbox/firewall/logs/squid-logs",
		},
		{
			path:        filepath.Join(runDir, "sandbox", "firewall", "logs"),
			description: "sandbox/firewall/logs",
		},
		{
			path:        filepath.Join(runDir, "squid-logs"),
			description: "squid-logs",
		},
		{
			path:        filepath.Join(runDir, "workflow-logs", "squid-logs"),
			description: "workflow-logs/squid-logs",
		},
	} {
		hasLogs, err := dirHasMatchingFiles(candidate.path, "*.log")
		if err != nil {
			return "", err
		}
		if !hasLogs {
			continue
		}
		logsParsingFirewallLog.Printf("Found firewall logs in %s directory", candidate.description)
		return candidate.path, nil
	}

	return "", nil
}
