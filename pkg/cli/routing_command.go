package cli

// gh aw routing status and reset read and fence a workflow's adaptive routing
// history on memory/adaptive-routing/<workflow>, the branch the push_routing_history
// job writes (actions/setup/js/push_routing_history.cjs). They read and write the
// history's schema; applying runs is the writer's job alone.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/spf13/cobra"
)

var routingLog = logger.New("cli:routing_command")

type routingStatusOptions struct {
	JSON  bool
	Since *time.Time
}

// RoutingHistoryListEntry is one workflow's history in gh aw routing status without a workflow.
type RoutingHistoryListEntry struct {
	Workflow     string `json:"workflow"`
	Branch       string `json:"branch"`
	StateVersion int    `json:"state_version,omitempty"`
	Scopes       int    `json:"scopes"`
	Pairs        int    `json:"pairs"`
	LastRun      int64  `json:"last_run"`
	Unexplained  int64  `json:"unexplained"`
	UpdatedAt    string `json:"updated_at"`
}

// routingAPI is the GitHub access the commands need.
type routingAPI interface {
	// BranchHead returns the branch's head commit, or "" when the branch does not exist.
	BranchHead(ctx context.Context, branch string) (string, error)
	// ReadFile returns a file at a commit, or os.ErrNotExist.
	ReadFile(ctx context.Context, ref, path string) ([]byte, error)
	// HistoryBranches lists the branches under memory/adaptive-routing/.
	HistoryBranches(ctx context.Context) ([]string, error)
	// LatestRunNumber returns the workflow's newest run number, or 0 without runs.
	LatestRunNumber(ctx context.Context, workflowFile string) (int64, error)
	// CommitState commits state.json on the branch only while its head is still expectedHead.
	CommitState(ctx context.Context, branch, expectedHead string, content []byte, headline string) (string, error)
}

// NewRoutingCommand creates the routing command with its subcommands.
func NewRoutingCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "routing",
		Short: "Show or reset a workflow's adaptive routing history",
		Long: `Show or reset a workflow's adaptive routing history.

Set adaptive: true under model-routing to record eligible runs' models, efforts,
verdicts and costs on the workflow's memory/adaptive-routing/<workflow> branch.
The firewall uses that evidence to keep reliable incumbents, test promising
rivals and switch when warranted.

Available subcommands:
  - status - Show a workflow's adaptive routing evidence
  - reset  - Start a workflow's adaptive routing history afresh`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` routing status                  # List the routing histories in this repository
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef     # Show one workflow's evidence
  ` + string(constants.CLIExtensionPrefix) + ` routing reset pr-sous-chef      # Start that workflow's history afresh`,
	}
	cmd.AddCommand(newRoutingStatusSubcommand(), newRoutingResetSubcommand())
	return cmd
}

func newRoutingStatusSubcommand() *cobra.Command {
	var since string
	cmd := &cobra.Command{
		Use:   "status [workflow]",
		Short: "Show a workflow's adaptive routing evidence",
		Long: `Show a workflow's adaptive routing evidence.

For each scope, status shows the incumbent. For each model and effort, it shows
the runs, expected and hopeful success rates as of the last write, last outcome,
average credits, and tests. It also
counts recent runs that did not count, by reason. Without a workflow it lists
every routing history in the repository. Historical observe-mode runs are still
shown; they recorded evidence without changing model selection.

With --since <RFC3339>, status filters the structured window summary to runs in
the current generation above reset_after_run whose recorded history timestamp is
at or after the given time. Because history timestamps reflect save time,
--since is a coarse history-branch filter; callers that need strict executing-
revision isolation after a tier-only edit should still verify run revisions
separately.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` routing status
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --json
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --json --since 2026-12-01T00:00:00Z
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --repo owner/repo`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOutput, _ := cmd.Flags().GetBool("json")
			repo, _ := cmd.Flags().GetString("repo")
			sinceTime, err := parseRoutingSince(since, cmd.Flags().Changed("since"))
			if err != nil {
				return err
			}
			if len(args) == 0 && sinceTime != nil {
				return errors.New("--since requires a workflow argument")
			}
			api, err := newGHRoutingAPI(repo)
			if err != nil {
				return err
			}
			if len(args) > 0 {
				return runRoutingStatus(cmd.Context(), api, args[0], os.Stdout, routingStatusOptions{
					JSON:  jsonOutput,
					Since: sinceTime,
				})
			}
			return runRoutingList(cmd.Context(), api, os.Stdout, jsonOutput)
		},
	}
	addJSONFlag(cmd)
	addRepoFlag(cmd)
	cmd.Flags().StringVar(&since, "since", "", "Filter the status window to current-generation runs recorded at or after this RFC 3339 timestamp (coarse history-branch filter)")
	return cmd
}

func newRoutingResetSubcommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset <workflow>",
		Short: "Start a workflow's adaptive routing history afresh",
		Long: `Start a workflow's adaptive routing history afresh.

Reset reads the workflow's latest run number and, in one commit that lands only
if no run saved in the meantime, stops every run up to it from counting, empties
the recorded evidence and lets exploration resume. It keeps runs.jsonl, never
deletes the branch and needs write access to the repository.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` routing reset pr-sous-chef
  ` + string(constants.CLIExtensionPrefix) + ` routing reset pr-sous-chef --repo owner/repo`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, _ := cmd.Flags().GetString("repo")
			api, err := newGHRoutingAPI(repo)
			if err != nil {
				return err
			}
			return runRoutingReset(cmd.Context(), api, args[0], time.Now().UTC()) //nolint:uncheckedsliceindex // Cobra ExactArgs validates one argument.
		},
	}
	addRepoFlag(cmd)
	return cmd
}

func missingRoutingHistoryError(workflowID, branch string) error {
	return fmt.Errorf("no routing history for %s: %s does not exist. Set adaptive: true under model-routing in the workflow and let it run", workflowID, branch)
}

func runRoutingStatus(ctx context.Context, api routingAPI, workflowID string, out io.Writer, opts routingStatusOptions) error {
	branch, err := routingBranch(workflowID)
	if err != nil {
		return err
	}
	head, err := api.BranchHead(ctx, branch)
	if err != nil {
		return err
	}
	if head == "" {
		return missingRoutingHistoryError(workflowID, branch)
	}
	state, err := readRoutingState(ctx, api, head, workflowID)
	if err != nil {
		return err
	}
	lines, err := readRoutingRuns(ctx, api, head)
	if err != nil {
		return err
	}
	status, err := buildRoutingStatus(workflowID, branch, head, state, lines, opts.Since)
	if err != nil {
		return fmt.Errorf("routing status for %s: %w", workflowID, err)
	}
	if opts.JSON {
		encoded, err := marshalIndentJSONOrWrap(status, "routing status")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(encoded))
		return err
	}
	return printRoutingStatus(os.Stderr, status)
}

func runRoutingList(ctx context.Context, api routingAPI, out io.Writer, jsonOutput bool) error {
	branches, err := api.HistoryBranches(ctx)
	if err != nil {
		return err
	}
	entries := []RoutingHistoryListEntry{}
	for _, branch := range branches {
		workflowID := strings.TrimPrefix(branch, workflow.RoutingHistoryBranchPrefix)
		if _, err := routingBranch(workflowID); err != nil {
			routingLog.Printf("Skipping %s: not a workflow's history branch", branch)
			continue
		}
		head, err := api.BranchHead(ctx, branch)
		if err != nil {
			return err
		}
		if head == "" {
			continue // deleted since it was listed
		}
		state, err := readRoutingState(ctx, api, head, workflowID)
		if err != nil {
			return fmt.Errorf("%s: %w", branch, err)
		}
		entry := RoutingHistoryListEntry{
			Workflow:     workflowID,
			Branch:       branch,
			StateVersion: state.V,
			Scopes:       len(state.Scopes),
			LastRun:      state.LastRun,
			Unexplained:  state.Unexplained,
		}
		for _, scope := range state.Scopes {
			entry.Pairs += len(scope.Pairs)
		}
		if state.Updated != nil {
			entry.UpdatedAt = state.Updated.At
		}
		entries = append(entries, entry)
	}
	if jsonOutput {
		encoded, err := marshalIndentJSONOrWrap(entries, "routing status")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(encoded))
		return err
	}
	printRoutingList(os.Stderr, entries)
	return nil
}

func runRoutingReset(ctx context.Context, api routingAPI, workflowID string, now time.Time) error {
	branch, err := routingBranch(workflowID)
	if err != nil {
		return err
	}
	head, err := api.BranchHead(ctx, branch)
	if err != nil {
		return err
	}
	if head == "" {
		return missingRoutingHistoryError(workflowID, branch)
	}
	state, err := readRoutingState(ctx, api, head, workflowID)
	if err != nil {
		return err
	}
	latest, err := api.LatestRunNumber(ctx, workflowID+".lock.yml")
	if err != nil {
		return err
	}
	at := now.Format(time.RFC3339)
	content, err := encodeRoutingState(resetRoutingState(*state, latest, at))
	if err != nil {
		return err
	}
	commit, err := api.CommitState(ctx, branch, head, content, fmt.Sprintf("Reset the routing history after run %d", latest))
	if err != nil {
		return fmt.Errorf("could not reset %s: %w", branch, err)
	}
	fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf(
		"Reset the routing history for %s: runs up to %d no longer count, and exploration can resume. runs.jsonl is kept (commit %s).", workflowID, latest, commit)))
	return nil
}
