package cli

import (
	"errors"
	"fmt"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"io"
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workqueue"
	"github.com/spf13/cobra"
)

var workGraphLog = logger.New("cli:work_command_graph")

func workGraphCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "graph", Short: "Render one pool's kanban board as Markdown",
		Long: "Render one pool as a GitHub Markdown table with Todo | In progress | Done | Not planned\n" +
			"columns. This is the view the work-queue board Issue shows.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pool, _ := cmd.Flags().GetString("pool")
			var markdown string
			var err error
			if cmd.Flags().Changed("file") {
				data, readErr := workGraphReadFile(cmd)
				if readErr != nil {
					return readErr
				}
				markdown, err = workqueue.RenderLog(cmd.Context(), data, pool)
			} else {
				markdown, err = workBranch(cmd).Render(cmd.Context(), pool)
			}
			if err != nil {
				return err
			}
			workGraphLog.Printf("render pool=%s", pool)
			return workPrint(cmd, map[string]any{"pool": pool, "markdown": markdown}, strings.TrimSuffix(markdown, "\n"))
		},
	}
	cmd.Flags().String("pool", "default", "Pool to render")
	cmd.Flags().String("file", "", "Render a local work-queue.jsonl instead of the queue branch (- for stdin)")
	return cmd
}

func workGraphReadFile(cmd *cobra.Command) (data []byte, retErr error) {
	path, _ := cmd.Flags().GetString("file")
	if path == "" {
		return nil, errors.New("--file requires a path or -")
	}
	var reader io.Reader
	if path == "-" {
		reader = cmd.InOrStdin()
	} else {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer func() {
			if closeErr := file.Close(); closeErr != nil {
				retErr = errors.Join(retErr, closeErr)
			}
		}()
		reader = file
	}
	data, err := io.ReadAll(io.LimitReader(reader, protocol.LedgerBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > protocol.LedgerBytes {
		return nil, fmt.Errorf("resource_limit: ledger exceeds %d bytes", protocol.LedgerBytes)
	}
	return data, nil
}
