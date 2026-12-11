package cli

import (
	"errors"
	"fmt"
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
		Example: `  gh aw work-queue graph --pool default
  gh aw work-queue graph --pool default --file work-queue.jsonl`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pool, _ := cmd.Flags().GetString("pool")
			var state workqueue.Projection
			var err error
			if cmd.Flags().Changed("file") {
				state, err = workGraphReadFile(cmd)
			} else {
				state, err = workRead(cmd)
			}
			if err != nil {
				return err
			}
			workGraphLog.Printf("render pool=%s works=%d", pool, len(state.Works))
			markdown := workqueue.RenderPool(state, pool)
			return workPrint(cmd, map[string]any{"pool": pool, "markdown": markdown}, strings.TrimSuffix(markdown, "\n"))
		},
	}
	cmd.Flags().String("pool", "default", "Pool to render")
	cmd.Flags().String("file", "", "Render a local work-queue.jsonl instead of the queue branch (- for stdin)")
	return cmd
}

func workGraphReadFile(cmd *cobra.Command) (state workqueue.Projection, retErr error) {
	path, _ := cmd.Flags().GetString("file")
	if path == "" {
		return state, errors.New("--file requires a path or -")
	}
	var reader io.Reader
	if path == "-" {
		reader = cmd.InOrStdin()
	} else {
		file, err := os.Open(path)
		if err != nil {
			return state, err
		}
		defer func() {
			if closeErr := file.Close(); closeErr != nil {
				retErr = errors.Join(retErr, closeErr)
			}
		}()
		reader = file
	}
	data, err := io.ReadAll(io.LimitReader(reader, workqueue.LedgerBytes+1))
	if err != nil {
		return state, err
	}
	if len(data) > workqueue.LedgerBytes {
		return state, fmt.Errorf("resource_limit: ledger exceeds %d bytes", workqueue.LedgerBytes)
	}
	return workqueue.ReplayLog(data)
}
