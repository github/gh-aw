//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// Control-plane commands: `step dispatch|controls|schedule|backoff|collect-intents`,
// `plan stage` and rpc control.dispatch-intent.

func init() {
	registerStep(stepSpec{name: "dispatch", short: "Run one pool dispatcher tick: collect garbage, claim and launch workers",
		run: func(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
			return runDispatcherTick(ctx, runtime)
		}})
	registerStep(stepSpec{name: "controls", short: "Process the trusted work queue controls staged by this run",
		flags: func(cmd *cobra.Command) {
			cmd.Flags().Bool("require-assignment", false, "Require this run's work queue assignment (queue workers)")
		},
		run: runControlsStep})
	registerStep(stepSpec{name: "schedule", short: "Submit the Work of a scheduled queue worker run",
		run: func(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
			return runScheduleStep(ctx, runtime)
		}})
	registerStep(stepSpec{name: "backoff", short: "Gate a scheduled producer run on its queue backoff",
		run: func(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
			return runBackoffStep(ctx, runtime)
		}})
	registerStep(stepSpec{name: "collect-intents", short: "Collect the work queue intents staged by the agent",
		run: func(_ context.Context, runtime *runtime, _ *cobra.Command) error {
			return runCollectIntentsStep(runtime)
		}})
	registerRPC("control.dispatch-intent", rpcDispatchIntent)
}

// parseControlConfig is JSON.parse of GH_AW_WORK_QUEUE_CONTROL_CONFIG; a
// non-object configuration is empty.
func parseControlConfig(raw string, present bool) (object, error) {
	if !present {
		return nil, typeError(`"undefined" is not valid JSON`)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil || decoder.More() {
		return nil, plainError("work queue control configuration is not valid JSON")
	}
	config, ok := value.(object)
	if !ok {
		return object{}, nil
	}
	return config, nil
}

// runControlsStep is the "Process trusted work queue controls" step: the queue
// client (GH_AW_WORK_QUEUE_TOKEN), the dispatch client
// (GH_AW_WORK_QUEUE_DISPATCH_TOKEN, else the dispatch-workflow github-token)
// and the dependency resolver, then the controls.
func runControlsStep(ctx context.Context, runtime *runtime, cmd *cobra.Command) error {
	options, err := newControlOptions(runtime)
	if err != nil {
		return err
	}
	raw, present := runtime.LookupEnv("GH_AW_WORK_QUEUE_CONTROL_CONFIG")
	if options.config, err = parseControlConfig(raw, present); err != nil {
		return err
	}
	options.requireAssignment, _ = cmd.Flags().GetBool("require-assignment")
	budgetText := runtime.Getenv("GH_AW_WORK_QUEUE_DISPATCH_BUDGET")
	if budgetText == "" {
		budgetText = "1"
	}
	budget, _ := jsNumberFromString(budgetText)
	if !controlStagedMode(runtime.Env, options.config) {
		if token, ok := runtime.LookupEnv("GH_AW_WORK_QUEUE_TOKEN"); ok && !dependencyReadToken(token) {
			return plainError("work_queue_publisher_credential_token_invalid")
		}
		if token := runtime.Getenv("GH_AW_WORK_QUEUE_DISPATCH_TOKEN"); token != "" {
			if !dependencyReadToken(token) {
				return plainError("work_queue_dispatch_credential_token_invalid")
			}
			if options.dispatchClient, err = runtime.GitHub(tokenDispatch); err != nil {
				return err
			}
		} else if value, ok := options.config["github-token"]; ok {
			token, isString := value.(string)
			if !isString || !dependencyReadToken(token) {
				return plainError("work_queue_dispatch_credential_token_invalid")
			}
			if options.dispatchClient, err = runtime.NewGitHub(token); err != nil {
				return plainError("work_queue_dispatch_credential_client_unavailable")
			}
		}
		queueClient, err := runtime.GitHub(tokenQueue)
		if err != nil {
			return err
		}
		if options.resolver, err = newCompilerDependencyResolver(runtime, queueClient); err != nil {
			return err
		}
	}
	return options.runControls(ctx, &budget)
}

// rpcDispatchIntent serves dispatch_workflow's work_queue_dispatch_next:
// {message, config, remaining_dispatches, staged} → receipt.
func rpcDispatchIntent(ctx context.Context, runtime *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Message             json.RawMessage `json:"message"`
		Config              json.RawMessage `json:"config"`
		RemainingDispatches *int64          `json:"remaining_dispatches"`
		Staged              bool            `json:"staged"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	value, _, err := decodeGeneric(input.Message)
	if err != nil {
		return nil, err
	}
	message, ok := value.(object)
	if !ok {
		return nil, queueError("request_invalid", "message must be an object")
	}
	if input.RemainingDispatches == nil {
		return nil, queueError("request_invalid", "remaining_dispatches must be an integer")
	}
	options, err := newControlOptions(runtime)
	if err != nil {
		return nil, err
	}
	config, _, err := decodeGeneric(input.Config)
	if err != nil {
		return nil, err
	}
	if config, ok := config.(object); ok {
		options.config = config
	}
	options.staged = input.Staged
	if options.dispatchClient, err = runtime.GitHub(tokenDispatch); err != nil {
		return nil, err
	}
	return options.dispatchQueueIntent(ctx, message, int(*input.RemainingDispatches))
}

// planCommand is `work-queue plan stage`: stage the deterministic submission of
// a trusted plan for this run's controls.
func planCommand() *cobra.Command {
	plan := &cobra.Command{Use: "plan", Short: "Stage trusted work queue plans (GitHub Actions only)", Args: cobra.NoArgs}
	var file, intents string
	stage := &cobra.Command{
		Use: "stage", Short: "Stage the submission of a {version:1, nodes:[…]} plan", Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			value, err := decodeStrict(data)
			if err != nil {
				return err
			}
			path := intents
			if path == "" {
				path = defaultControlIntentPath(newRuntime(cmd.OutOrStdout(), cmd.ErrOrStderr()))
			}
			staged, err := stagePlanIntents(path, value)
			if err != nil {
				return err
			}
			encoded, err := marshalJSON(map[string]any{"intent_id": staged[0]["intent_id"]})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
			return err
		},
	}
	stage.Flags().StringVar(&file, "file", "", "Plan JSON file")
	stage.Flags().StringVar(&intents, "intents", "", "Staged intent file (default ${RUNNER_TEMP}/gh-aw/safeoutputs/work-queue/work-queue.intents.jsonl)")
	_ = stage.MarkFlagRequired("file")
	plan.AddCommand(stage)
	return plan
}
