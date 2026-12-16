//go:build !js && !wasm

package workqueue

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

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

// steps lists every runtime step; each component registers its own in init.
var steps = []stepSpec{}

func registerStep(spec stepSpec) { steps = append(steps, spec) }

func stepCommand() *cobra.Command {
	command := &cobra.Command{
		Use: "step", Short: "Run one work queue job step (GitHub Actions only)",
		Hidden: true, Args: cobra.NoArgs,
	}
	ordered := slices.Clone(steps)
	slices.SortFunc(ordered, func(a, b stepSpec) int { return strings.Compare(a.name, b.name) })
	for _, spec := range ordered {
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
