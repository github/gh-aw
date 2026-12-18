package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/repoutil"
	"github.com/spf13/cobra"
)

// NewSessionsCommand creates the experimental command for retrieving unified agent sessions.
func NewSessionsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sessions",
		Short: "Experimental: download unified agent sessions from workflow runs",
	}
	cmd.SetOut(os.Stdout)
	downloadCmd := &cobra.Command{
		Use:   "download <run-id-or-url>",
		Short: "Experimental: download a unified agent session as JSONL or Markdown",
		Long: `Experimental: download the unified agent session from a workflow run.

Prefers aw_session.jsonl in the usage artifact. If it is absent, reconstructs
the unified session from the agent artifact using the same parsers as audit.
Reconstructed sessions include only evidence present in the downloaded artifacts.

Writes JSONL to standard output by default. Use --format markdown for a
privacy-preserving summary, --atif for ATIF-v1.8 JSON, or --file to write
the selected format to a file. --output/-o remains a deprecated alias for --file.
--atif retains private source evidence and
cannot be combined with --format markdown.
Known historical Pi observations are normalized when trusted run metadata identifies
the Pi engine. Unknown extensions and other-engine sessions remain unchanged.
Node.js is required for reconstruction, Pi normalization, and Markdown rendering.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` sessions download 1234567890
  ` + string(constants.CLIExtensionPrefix) + ` sessions download 1234567890 --repo owner/repo --format markdown
  ` + string(constants.CLIExtensionPrefix) + ` sessions download https://github.com/owner/repo/actions/runs/1234567890 --file session.jsonl
  ` + string(constants.CLIExtensionPrefix) + ` sessions download 1234567890 --atif --file session.atif`,
		Args: cobra.ExactArgs(1),
		RunE: runSessionsDownloadCommand,
	}
	addRepoFlag(downloadCmd)
	downloadCmd.Flags().String("format", "jsonl", "Output format: jsonl or markdown")
	downloadCmd.Flags().String("file", "", "Write session text to a file instead of standard output")
	downloadCmd.Flags().StringP("output", "o", "", "Deprecated alias for --file")
	_ = downloadCmd.Flags().MarkDeprecated("output", "use --file instead")
	addATIFFlag(downloadCmd)
	_ = downloadCmd.RegisterFlagCompletionFunc("format", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{"jsonl", "markdown"}, cobra.ShellCompDirectiveNoFileComp
	})
	cmd.AddCommand(downloadCmd)
	return cmd
}

func runSessionsDownloadCommand(cmd *cobra.Command, args []string) error {
	format, _ := cmd.Flags().GetString("format")
	if format != "jsonl" && format != "markdown" {
		return fmt.Errorf("invalid session format %q: expected jsonl or markdown", format)
	}
	exportATIF, _ := cmd.Flags().GetBool("atif")
	if exportATIF && format != "jsonl" {
		return errors.New("--atif cannot be combined with --format markdown")
	}
	components, err := parser.ParseRunURLExtended(args[0]) //nolint:uncheckedsliceindex // cobra.ExactArgs(1)
	if err != nil {
		return err
	}
	if components.Number <= 0 {
		return fmt.Errorf("invalid run ID %d: expected a positive run ID", components.Number)
	}
	repoFlag, _ := cmd.Flags().GetString("repo")
	if repoFlag != "" && components.Owner == "" {
		// Session downloads also accept host-prefixed slugs for GHES and Proxima.
		ownerRepo, host := repoutil.NormalizeRepoForAPI(repoFlag)
		owner, repo, err := repoutil.SplitRepoSlug(ownerRepo)
		if err != nil {
			return err
		}
		components.Owner, components.Repo, components.Host = owner, repo, host
	}
	verbose, _ := cmd.Flags().GetBool("verbose")
	content, err := downloadSession(cmd.Context(), components, format, verbose)
	if err != nil {
		return err
	}
	if exportATIF {
		content, err = convertSessionATIF(cmd.Context(), content)
		if err != nil {
			return err
		}
	}
	output, err := sessionOutputPath(cmd)
	if err != nil {
		return err
	}
	if output != "" {
		if err := writeSessionFileAtomically(output, content); err != nil {
			return fmt.Errorf("failed to write session to %s: %w", output, err)
		}
		return nil
	}
	_, err = cmd.OutOrStdout().Write(content)
	return err
}

func sessionOutputPath(cmd *cobra.Command) (string, error) {
	output, _ := cmd.Flags().GetString("output")
	file, _ := cmd.Flags().GetString("file")
	if output != "" && file != "" && output != file {
		return "", errors.New("--file and deprecated --output cannot specify different paths")
	}
	if file != "" {
		return file, nil
	}
	return output, nil
}

func writeSessionFileAtomically(path string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if _, err := file.Write(content); err != nil {
		return errors.Join(err, file.Close())
	}
	mode := constants.FilePermSensitive
	if info, err := os.Stat(path); err == nil {
		mode &= info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return errors.Join(err, file.Close())
	}
	if err := file.Chmod(mode); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}
