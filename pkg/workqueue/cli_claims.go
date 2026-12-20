//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/spf13/cobra"
)

// scopedMessage is the original message with the type and claim_handle its
// normalization assigned.
func scopedMessage(original any, normalized any) any {
	record, ok := original.(object)
	normalizedRecord, isRecord := normalized.(object)
	if !ok || !isRecord {
		return normalized
	}
	scoped := maps.Clone(record)
	for _, key := range []string{"type", "claim_handle"} {
		if value, ok := normalizedRecord[key]; ok {
			scoped[key] = value
		}
	}
	return scoped
}

// executionRequest are the fields every per-Claim rpc carries.
type executionRequest struct {
	Assignment genericJSON `json:"assignment"`
	Staged     bool        `json:"staged"`
	OutputType string      `json:"output_type"`
}

// open opens the request's per-Claim execution with the queue client.
func (request executionRequest) open(rt *runtime) (*claimExecution, error) {
	assignment, err := request.Assignment.required()
	if err != nil {
		return nil, err
	}
	client, err := rt.GitHub(tokenQueue)
	if err != nil {
		return nil, err
	}
	x, err := newClaimExecution(rt, assignment, client)
	if err != nil {
		return nil, err
	}
	x.staged, x.outputType = request.Staged, request.OutputType
	return x, nil
}

// claimContextResult is the claim.context answer.
func claimContextResult(scope *claimScope) (map[string]any, error) {
	if scope == nil {
		return map[string]any{"scope": nil}, nil
	}
	result := map[string]any{"role": scope.Role, "assignment": nil, "snapshot": scope.Snapshot}
	if scope.Assignment == nil {
		return result, nil
	}
	result["assignment"] = scope.Assignment
	member := assignmentMember(scope.Assignment)
	handle, _ := member["handle"].(string)
	identity, err := claimIdentityOf(handle, scope.Assignment)
	if err != nil {
		return nil, err
	}
	result["identity"], result["namespace"] = identity, claimNamespace(identity)
	if scope.TransactionLog != "" {
		if state, err := protocol.ReplayLedger([]byte(scope.TransactionLog)); err == nil {
			if work := state.Works[identity.WorkID]; work != nil {
				result["work"] = map[string]any{"node_key": work.NodeKey, "graph_id": work.GraphID, "pool": work.Pool}
			}
		}
	}
	return result, nil
}

func rpcClaimContext(_ context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Payload genericJSON `json:"payload"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	payload, present, err := runEventPayload(rt)
	if input.Payload.Present {
		payload, _ = input.Payload.Value.(object)
		present, err = true, nil
	}
	if err != nil {
		return nil, err
	}
	scope, err := readClaimScopeContext(rt, payload, present)
	if err != nil {
		return nil, err
	}
	return claimContextResult(scope)
}

func rpcClaimNormalize(_ context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Assignment    genericJSON           `json:"assignment"`
		Snapshot      *claimSnapshotSummary `json:"snapshot"`
		Role          *string               `json:"role"`
		CurrentHandle string                `json:"current_handle"`
		Messages      []genericJSON         `json:"messages"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	var scope *claimScope
	if input.Snapshot != nil {
		scope = &claimScope{Snapshot: *input.Snapshot}
		if input.Assignment.Value != nil {
			var err error
			if scope.Assignment, err = normalizeAssignment(input.Assignment.Value); err != nil {
				return nil, err
			}
		}
	}
	role := rt.Getenv("GH_AW_WORK_QUEUE_ROLE")
	if input.Role != nil {
		role = *input.Role
	}
	items := []any{}
	for _, original := range input.Messages {
		normalized, err := normalizeRuntimeMessage(original.Value, scope, input.CurrentHandle, queueEnabled(rt.Env), role)
		if err != nil {
			item := map[string]any{"ok": false, "message": err.Error()}
			if code := protocol.ErrorCode(err); code != "" {
				item["code"] = code
			}
			items = append(items, item)
			continue
		}
		message, err := protocol.CanonicalGeneric(scopedMessage(original.Value, normalized))
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"ok": true, "message": json.RawMessage(message)})
	}
	return map[string]any{"items": items}, nil
}

func rpcClaimAuthorize(ctx context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		executionRequest
		Message           genericJSON `json:"message"`
		Resource          genericJSON `json:"resource"`
		Effect            bool        `json:"effect"`
		RequireCompletion *bool       `json:"require_completion"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	x, err := input.open(rt)
	if err != nil {
		return nil, err
	}
	_, proof, err := x.authorize(ctx, input.Message.Value, claimAuthorizeOptions{effect: input.Effect, resource: input.Resource.Value, hasResource: input.Resource.Present, requireCompletion: input.RequireCompletion == nil || *input.RequireCompletion})
	return proof, err
}

func rpcClaimArtifact(_ context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Assignment genericJSON `json:"assignment"`
		Base       *string     `json:"base"`
		Filename   string      `json:"filename"`
		CheckDir   string      `json:"check_dir"`
		CheckFile  string      `json:"check_file"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	value, err := input.Assignment.required()
	if err != nil {
		return nil, err
	}
	assignment, err := normalizeAssignment(value)
	if err != nil {
		return nil, err
	}
	handle, _ := assignmentMember(assignment)["handle"].(string)
	identity, err := claimIdentityOf(handle, assignment)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"namespace": claimNamespace(identity), "path": nil}
	switch {
	case input.Filename != "":
		if result["path"], err = scopedArtifactFilename(input.Filename, handle, assignment); err != nil {
			return nil, err
		}
	case input.Base != nil:
		if result["path"], err = claimArtifactPath(*input.Base, handle, assignment); err != nil {
			return nil, err
		}
	}
	if input.CheckFile != "" {
		return result, assertClaimArtifactFile(input.CheckFile, input.CheckDir, handle, assignment)
	}
	if input.CheckDir != "" {
		_, err = assertClaimArtifactDirectory(input.CheckDir, handle, assignment)
	}
	return result, err
}

// rpcGateRequest is one effect.gate request.
type rpcGateRequest struct {
	executionRequest
	Protocol          string      `json:"protocol"`
	Names             []string    `json:"names"`
	Method            string      `json:"method"`
	URL               string      `json:"url"`
	Route             string      `json:"route"`
	Params            genericJSON `json:"params"`
	Body              genericJSON `json:"body"`
	Query             string      `json:"query"`
	Variables         genericJSON `json:"variables"`
	CompiledResources genericJSON `json:"compiled_resources"`
	TargetRepository  string      `json:"target_repository"`
}

func rpcEffectGate(ctx context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input rpcGateRequest
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	x, err := input.open(rt)
	if err != nil {
		return nil, err
	}
	x.targetRepository = input.TargetRepository
	if input.Protocol == "graphql" {
		record, _ := input.Variables.Value.(object)
		if record == nil {
			record = object{}
		}
		mutation, err := isGraphMutation(input.Query)
		if err != nil {
			return nil, err
		}
		if !mutation {
			return effectGate{Kind: "read"}, nil
		}
		repositories, targets, err := x.gateGraphMutation(ctx, input.Query, record)
		if err != nil {
			return nil, err
		}
		var repository any
		if len(repositories) == 1 {
			repository = repositories[0]
		}
		gate := effectGate{Kind: "write", Record: &effectRecord{Repository: repository, Kind: "graphql"}, Targets: targets}
		if commit := commitOnBranchMutation(input.Query, record); commit != nil {
			gate.Record.Operation, gate.Record.BranchName, gate.Record.ExpectedHeadOID = "createCommitOnBranch", commit.branchName, commit.expectedHeadOID
		}
		return gate, nil
	}
	if len(input.Names) == 0 {
		return nil, protocol.PlainError("Claim effect call requires its client property path")
	}
	call := restEffectCall{Names: input.Names, Method: strings.ToUpper(input.Method), Route: cmp.Or(input.Route, input.URL), URL: input.URL, Body: input.Body.Value}
	call.Params, _ = input.Params.Value.(object)
	if list, ok := input.CompiledResources.Value.([]any); ok {
		targets := make([]object, 0, len(list))
		for _, value := range list {
			target, _ := value.(object)
			targets = append(targets, target)
		}
		x.resources = &claimResourceScope{targets: targets, operations: []string{strings.Join(call.Names, "."), "request:" + call.Method + " " + routeMethodPrefix.ReplaceAllString(call.Route, ""), "request:" + call.Method + " " + routeMethodPrefix.ReplaceAllString(call.URL, "")}}
	}
	gate, _, err := x.gateREST(ctx, call)
	return gate, err
}

func rpcEffectResources(ctx context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		executionRequest
		Resources  []genericJSON `json:"resources"`
		Operations []string      `json:"operations"`
		Git        *struct {
			Repository string   `json:"repository"`
			Branch     string   `json:"branch"`
			Paths      []string `json:"paths"`
		} `json:"git"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	x, err := input.open(rt)
	if err != nil {
		return nil, err
	}
	var targets []object
	capture := func() error {
		targets = x.resources.targets
		return nil
	}
	if input.Git != nil {
		err = x.withGitEffects(ctx, input.Git.Repository, input.Git.Branch, input.Git.Paths, capture)
	} else {
		resources := make([]object, 0, len(input.Resources))
		for _, resource := range input.Resources {
			record, ok := resource.Value.(object)
			if !ok {
				return nil, protocol.PlainError("Claim effect target requires an independently resolved resource")
			}
			resources = append(resources, record)
		}
		err = x.withResourceEffects(ctx, resources, input.Operations, capture)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"targets": targets}, nil
}

func rpcEffectAppend(_ context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Effects       []genericJSON `json:"effects"`
		File          string        `json:"file"`
		GraphIdentity *struct {
			Query     string      `json:"query"`
			Variables genericJSON `json:"variables"`
			Response  genericJSON `json:"response"`
		} `json:"graph_identity"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	result := map[string]any{}
	if input.GraphIdentity != nil {
		var err error
		if result["id"], err = graphEffectIdentity(input.GraphIdentity.Query, input.GraphIdentity.Variables.Value, input.GraphIdentity.Response.Value); err != nil {
			return nil, err
		}
	}
	effects := make([]object, 0, len(input.Effects))
	for _, value := range input.Effects {
		effect, _ := value.Value.(object)
		effects = append(effects, effect)
	}
	lines, err := appendClaimEffects(effects, cmp.Or(input.File, effectsFilePath(rt.Env)))
	result["lines"] = lines
	return result, err
}

// claimEffectRequest is one effect.execute request.
type claimEffectRequest struct {
	Kind    string
	Adapter any
	Config  object
	Message object
	Staged  bool
}

// effectExecutor runs one kind of Claim-scoped native effect.
type effectExecutor func(x *claimExecution, ctx context.Context, request claimEffectRequest, staged bool) (object, error)

var effectExecutors = map[string]effectExecutor{
	"github_rest":    (*claimExecution).executeRESTAdapter,
	"github_graphql": (*claimExecution).executeGraphQLAdapter,
	"git_tree":       (*claimExecution).executeGitTreeAdapter,
	"sarif":          (*claimExecution).executeSARIF,
	"code_coverage":  (*claimExecution).executeCoverage,
	"upload_asset":   (*claimExecution).executeUploadAsset,
}

// executeClaimEffect runs one Claim-scoped native effect handler.
func (x *claimExecution) executeClaimEffect(ctx context.Context, request claimEffectRequest) (object, error) {
	execute, ok := effectExecutors[request.Kind]
	if !ok {
		return nil, protocol.QueueError("request_invalid", "unsupported Claim effect %q", request.Kind)
	}
	x.ledger = &claimLedger{}
	defer func() {
		if x.ledger.cleanup != nil {
			x.ledger.cleanup()
		}
		x.ledger = nil
	}()
	return execute(x, ctx, request, request.Staged || controlStagedMode(x.rt.Env, request.Config))
}

func rpcEffectExecute(ctx context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		executionRequest
		Kind    string      `json:"kind"`
		Ordinal int64       `json:"ordinal"`
		Adapter genericJSON `json:"adapter"`
		Config  genericJSON `json:"config"`
		Message genericJSON `json:"message"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	x, err := input.open(rt)
	if err != nil {
		return nil, err
	}
	x.ordinal = input.Ordinal
	effect := claimEffectRequest{Kind: input.Kind, Staged: input.Staged, Adapter: input.Adapter.Value}
	if effect.Config, _ = input.Config.Value.(object); effect.Config == nil {
		effect.Config = object{}
	}
	if effect.Message, _ = input.Message.Value.(object); effect.Message == nil {
		return nil, protocol.PlainError("Claim effect requires an object message")
	}
	result, err := x.executeClaimEffect(ctx, effect)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": result, "effects": x.effectRecords()}, nil
}

func rpcAdapterProject(_ context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Assignment genericJSON `json:"assignment"`
		Type       string      `json:"type"`
		Message    genericJSON `json:"message"`
		Adapter    genericJSON `json:"adapter"`
		File       string      `json:"file"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	assignment, err := input.Assignment.required()
	if err != nil {
		return nil, err
	}
	x, err := newClaimExecution(rt, assignment, nil)
	if err != nil {
		return nil, err
	}
	projected, err := x.projectClaimAdapter(input.Message.Value, input.Adapter.Value, input.Type, input.File)
	if err != nil {
		return nil, err
	}
	return map[string]any{"projected": projected}, nil
}

func rpcGitAuthorizePush(ctx context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		executionRequest
		Remote string `json:"remote"`
		Branch string `json:"branch"`
		CWD    string `json:"cwd"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	x, err := input.open(rt)
	if err != nil {
		return nil, err
	}
	repositories, err := x.authorizeGitPush(ctx, input.Remote, input.CWD, input.Branch)
	if err != nil {
		return nil, err
	}
	return map[string]any{"repositories": repositories}, nil
}

func rpcMemoryPrepare(_ context.Context, rt *runtime, request json.RawMessage) (any, error) {
	var input struct {
		Message    json.RawMessage `json:"message"`
		Config     genericJSON     `json:"config"`
		Assignment genericJSON     `json:"assignment"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	message := input.Message
	if message == nil {
		message = json.RawMessage("null")
	}
	return prepareMemorySnapshot(rt.Env, message, input.Config.Value, input.Assignment.Value, input.Assignment.Present)
}

// loadPartitionedAgentOutput is loadAgentOutput({partitioning:true}) outside a
// Claim execution: every item normalized against the snapshot's Claim scope,
// failures kept as rejected items. ok=false carries the load failure text.
func loadPartitionedAgentOutput(rt *runtime, scope *claimScope) ([]any, bool, string) {
	filename := rt.Getenv("GH_AW_AGENT_OUTPUT")
	if filename == "" {
		rt.Info("No GH_AW_AGENT_OUTPUT environment variable found")
		return nil, false, ""
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		message := err.Error()
		if errors.Is(err, fs.ErrNotExist) {
			message = "ENOENT: no such file or directory, open '" + filename + "'"
		}
		message = "Error reading agent output file: " + message
		rt.Info(message)
		return nil, false, message
	}
	if protocol.IsBlank(string(data)) {
		rt.Info("Agent output content is empty")
		return nil, false, ""
	}
	parsed, err := protocol.DecodeStrict(data)
	if err != nil {
		return nil, false, "Error parsing agent output JSON: " + err.Error()
	}
	document, _ := parsed.(object)
	items, ok := document["items"].([]any)
	if !ok {
		rt.Info("No valid items found in agent output")
		return nil, false, ""
	}
	enabled, role := queueEnabled(rt.Env), rt.Getenv("GH_AW_WORK_QUEUE_ROLE")
	result := make([]any, 0, len(items))
	for _, item := range items {
		record, isRecord := item.(object)
		if kind, ok := record["type"].(string); ok {
			record["type"] = normalizeSafeOutputName(kind)
		}
		normalized, err := normalizeRuntimeMessage(item, scope, "", enabled, role)
		if err == nil {
			result = append(result, scopedMessage(item, normalized))
			continue
		}
		rejected := object{"type": record["type"], "_claimScopeError": err.Error()}
		if handle, ok := record["claim_handle"]; ok && isRecord {
			rejected["claim_handle"] = handle
		}
		if code := protocol.ErrorCode(err); code != "" {
			rejected["_claimScopeErrorCode"] = code
		}
		result = append(result, rejected)
	}
	return result, true, ""
}

// runPrepareClaimAdapter is the prepare job step of a Claim adapter.
func runPrepareClaimAdapter(ctx context.Context, rt *runtime, _ *cobra.Command) error {
	if lifecycleStaged(rt) {
		rt.Info("Staged Claim adapter preparation skipped before execution Claims")
		return rt.SetOutput("active", "false")
	}
	payload, present, err := runEventPayload(rt)
	if err != nil {
		return err
	}
	scope, err := readClaimScopeContext(rt, payload, present)
	if err != nil {
		return err
	}
	if scope == nil || scope.Assignment == nil {
		return protocol.PlainError("ERR_VALIDATION: Claim adapter preparation requires the authenticated immutable worker snapshot")
	}
	items, ok, failure := loadPartitionedAgentOutput(rt, scope)
	if !ok {
		if failure != "" {
			failure = ": " + failure
		}
		return protocol.PlainError("ERR_VALIDATION: Claim adapter preparation cannot load agent output" + failure)
	}
	configText := cmp.Or(rt.Getenv("GH_AW_CLAIM_ADAPTER_CONFIG"), "{}")
	adapter, err := protocol.DecodeStrict([]byte(configText))
	if err != nil {
		return err
	}
	client, err := rt.GitHub(tokenQueue)
	if err != nil {
		return err
	}
	result, err := prepareAdapterContext(ctx, rt, client, scope.Assignment, adapter, rt.Getenv("GH_AW_CLAIM_ADAPTER_INDEX"), rt.Getenv("GH_AW_CLAIM_ADAPTER_TYPE"), items, "")
	if err != nil {
		return err
	}
	active := "false"
	if result.Active {
		active = "true"
	}
	if err := rt.SetOutput("active", active); err != nil || !result.Active {
		return err
	}
	for _, variable := range [][2]string{{"GH_AW_CLAIM_HANDLE", result.ClaimHandle}, {"GH_AW_CLAIM_INPUT", result.InputFile}, {"GH_AW_AGENT_OUTPUT", result.InputFile}, {"GH_AW_CLAIM_OUTPUT", result.OutputFile}, {"GH_AW_CLAIM_ASSIGNMENT", result.AssignmentFile}, {"GH_AW_CLAIM_ARTIFACTS", result.Directory}} {
		if err := rt.ExportVariable(variable[0], variable[1]); err != nil {
			return err
		}
	}
	payloadJSON, err := protocol.CanonicalGeneric(result.Payload)
	if err != nil {
		return err
	}
	for _, output := range [][2]string{{"payload", string(payloadJSON)}, {"directory", result.Directory}, {"claim_handle", result.ClaimHandle}} {
		if err := rt.SetOutput(output[0], output[1]); err != nil {
			return err
		}
	}
	return nil
}

// memoryCommand is `work-queue memory restore`.
func memoryCommand() *cobra.Command {
	command := &cobra.Command{Use: "memory", Short: "Work queue memory history (GitHub Actions only)", Args: cobra.NoArgs}
	var options memoryRestoreOptions
	restore := &cobra.Command{
		Use: "restore", Short: "Read a memory history: the legacy branch and every Claim snapshot",
		Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := newRuntime(cmd.OutOrStdout(), cmd.ErrOrStderr())
			client, err := rt.GitHub(tokenQueue)
			if err != nil {
				return err
			}
			history, err := restoreMemory(cmd.Context(), client, options)
			if err != nil {
				return err
			}
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetEscapeHTML(false)
			return encoder.Encode(history)
		},
	}
	restore.Flags().StringVar(&options.Repository, "repository", "", "Repository owner/name of the memory history")
	restore.Flags().StringVar(&options.RepositoryID, "repository-id", "", "Native repository ID the repository must have")
	restore.Flags().StringVar(&options.LegacyRef, "legacy-ref", "", "Legacy memory ref (e.g. heads/memory/<name>)")
	restore.Flags().StringVar(&options.LegacyBase, "legacy-base", "", "Commit read when the legacy ref is absent")
	restore.Flags().StringVar(&options.SnapshotPrefix, "snapshot-prefix", "", "Ref prefix of Claim memory snapshots (e.g. heads/memory/<name>-runs/claims/)")
	restore.Flags().StringVar(&options.File, "file", "", "Memory file name inside each Claim snapshot")
	for _, flag := range []string{"repository", "repository-id", "legacy-ref", "legacy-base", "snapshot-prefix", "file"} {
		_ = restore.MarkFlagRequired(flag)
	}
	command.AddCommand(restore)
	return command
}
