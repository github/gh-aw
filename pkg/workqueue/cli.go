//go:build !js && !wasm

package workqueue

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// RuntimeAnnotation marks commands that run inside GitHub Actions jobs and take
// their repository from GITHUB_REPOSITORY, never from --repo.
const RuntimeAnnotation = "workqueue.runtime"

// ExitError ends a runtime command with Code after its diagnostics were printed.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("exit with code %d", e.Code) }

// RuntimeCommands returns the job-side commands of `gh aw work-queue`. Their
// standard output carries data (step lines, rpc responses, MCP messages), so it
// is the process stdout even though the gh-aw root routes output to stderr.
func RuntimeCommands() []*cobra.Command {
	commands := []*cobra.Command{stepCommand(), rpcCommand(), mcpServerCommand(), snapshotShowCommand(), planCommand(), memoryCommand()}
	for _, command := range commands {
		command.Annotations = map[string]string{RuntimeAnnotation: "true"}
		command.SetOut(os.Stdout)
	}
	return commands
}

// stepSpec is one `work-queue step <name>` command: a github-script step of the
// former JavaScript runtime.
type stepSpec struct {
	name  string
	short string
	flags func(*cobra.Command)
	run   func(ctx context.Context, runtime *runtime, cmd *cobra.Command) error
}

func addRequireAssignmentFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("require-assignment", false, "Require this run's work queue assignment (queue workers)")
}

// steps lists every runtime step.
var steps = []stepSpec{
	{name: "backoff", short: "Gate a scheduled producer run on its queue backoff",
		run: func(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
			return runBackoffStep(ctx, runtime)
		}},
	{name: "collect-intents", short: "Collect the work queue intents staged by the agent",
		run: func(_ context.Context, runtime *runtime, _ *cobra.Command) error {
			return runCollectIntentsStep(runtime)
		}},
	{name: "controls", short: "Process the trusted work queue controls staged by this run",
		flags: addRequireAssignmentFlag, run: runControlsStep},
	{name: "dispatch", short: "Run one pool dispatcher tick: collect garbage, claim and launch workers",
		run: func(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
			return runDispatcherTick(ctx, runtime)
		}},
	{name: "finish", short: "Publish the finish commit of this run's Claim",
		flags: addRequireAssignmentFlag, run: runFinishStep},
	{
		name:  "issue-event",
		short: "Cancel or steer Work from a trusted Issue event, then project Issues",
		run: func(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
			return handleIssueEvent(ctx, runtime)
		},
	},
	{name: "maintain", short: "Release abandoned Dispatches and checkpoint the ledger",
		flags: func(cmd *cobra.Command) {
			cmd.Flags().Bool("project-issues", false, "Project queue state onto Issues afterwards")
		},
		run: runMaintainStep},
	{name: "prepare-claim-adapter", short: "Prepare one Claim adapter's input artifact", run: runPrepareClaimAdapter},
	{name: "schedule", short: "Submit the Work of a scheduled queue worker run",
		run: func(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
			return runScheduleStep(ctx, runtime)
		}},
	{name: "snapshot", short: "Bind this run's Dispatch and write the activation snapshot",
		flags: func(cmd *cobra.Command) {
			cmd.Flags().Bool("require-assignment", false, "Require a work_queue_assignment (worker runs)")
			cmd.Flags().String("visible-work-ids-file", "", "JSON array of the Work IDs the snapshot exposes")
		},
		run: runSnapshotStep},
	{name: "summary", short: "Summarize queue activity since the activation snapshot",
		flags: func(cmd *cobra.Command) {
			cmd.Flags().String("snapshot", "", "Activation snapshot file")
		},
		run: runSummaryStep},
	{name: "terminate", short: "Release this worker run's Dispatch when it still holds an open Claim", run: runTerminateStep},
}

func stepCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "step", Short: "Run one work queue job step (GitHub Actions only)",
		Hidden: true, Args: cobra.NoArgs,
	}
	for _, spec := range steps {
		sub := &cobra.Command{
			Use: spec.name, Short: spec.short, Args: cobra.NoArgs,
			SilenceUsage: true, SilenceErrors: true,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStep(cmd, spec)
			},
		}
		if spec.flags != nil {
			spec.flags(sub)
		}
		command.AddCommand(sub)
	}
	return command
}

// runStep runs a step with the process runtime: a failure prints one error
// annotation and exits 1.
func runStep(cmd *cobra.Command, spec stepSpec) error {
	runtime := newRuntime(cmd.OutOrStdout(), cmd.ErrOrStderr())
	err := spec.run(cmd.Context(), runtime, cmd)
	var exit *ExitError
	if err == nil || errors.As(err, &exit) {
		return err
	}
	runtime.Error(err.Error())
	return &ExitError{Code: 1}
}
