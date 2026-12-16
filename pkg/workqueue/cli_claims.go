//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

func init() {
	registerStep(stepSpec{name: "prepare-claim-adapter", short: "Prepare one Claim adapter's input artifact", run: runPrepareClaimAdapter})
	registerRPC("claim.context", rpcClaimContext)
	registerRPC("claim.normalize", rpcClaimNormalize)
	registerRPC("claim.authorize", rpcClaimAuthorize)
	registerRPC("claim.artifact", rpcClaimArtifact)
	registerRPC("effect.gate", rpcEffectGate)
	registerRPC("effect.resources", rpcEffectResources)
	registerRPC("effect.append", rpcEffectAppend)
	registerRPC("effect.execute", rpcEffectExecute)
	registerRPC("adapter.project", rpcAdapterProject)
	registerRPC("git.authorize-push", rpcGitAuthorizePush)
	registerRPC("memory.prepare", rpcMemoryPrepare)
}

// claimStagedMode is isStagedMode: the safe-output or adapter staged flag, or
// a templatable-true config staged value.
func claimStagedMode(env map[string]string, config object) bool {
	staged := config["staged"]
	return env["GH_AW_SAFE_OUTPUTS_STAGED"] == "true" || env["GH_AW_CLAIM_ADAPTER_STAGED"] == "true" || staged == true || staged == "true"
}

// decodeGeneric decodes a raw JSON member (absent → nil, false).
func decodeGeneric(raw json.RawMessage) (any, bool, error) {
	if raw == nil {
		return nil, false, nil
	}
	value, err := decodeStrict(raw)
	return value, true, err
}

// orderedScoped is a normalized message in its original member order.
func orderedScoped(original any, normalized any) any {
	ordered, ok := original.(*orderedObject)
	record, isRecord := normalized.(object)
	if !ok || !isRecord {
		return normalized
	}
	scoped := &orderedObject{keys: append([]string{}, ordered.keys...), values: map[string]any{}}
	for key, value := range ordered.values {
		scoped.values[key] = value
	}
	for _, key := range []string{"type", "claim_handle"} {
		if value, ok := record[key]; ok && scoped.values[key] != value {
			scoped.set(key, value)
		}
	}
	return scoped
}

// orderedJSON renders an ordered value as raw JSON for an rpc result.
func orderedJSON(value any) (json.RawMessage, error) {
	text, err := jsStringify(value)
	return json.RawMessage(text), err
}

// executionRequest are the fields every per-Claim rpc carries.
type executionRequest struct {
	Assignment json.RawMessage `json:"assignment"`
	Staged     bool            `json:"staged"`
	OutputType string          `json:"output_type"`
}

// open opens the request's per-Claim execution with the queue client.
func (request executionRequest) open(rt *Runtime) (*claimExecution, error) {
	assignment, err := decodeStrict(request.Assignment)
	if err != nil {
		return nil, err
	}
	client, err := rt.GitHub(TokenQueue)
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
func claimContextResult(scope *ClaimScope) (map[string]any, error) {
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
	identity, err := ClaimIdentityOf(handle, scope.Assignment)
	if err != nil {
		return nil, err
	}
	result["identity"], result["namespace"] = identity, ClaimNamespace(identity)
	if scope.TransactionLog != "" {
		if state, err := ReplayLedger([]byte(scope.TransactionLog)); err == nil {
			if work := state.Works[identity.WorkID]; work != nil {
				result["work"] = map[string]any{"node_key": work.NodeKey, "graph_id": work.GraphID, "pool": work.Pool}
			}
		}
	}
	return result, nil
}

func rpcClaimContext(_ context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	payload, present, err := runEventPayload(rt)
	if input.Payload != nil {
		var value any
		value, present, err = decodeGeneric(input.Payload)
		payload, _ = value.(object)
	}
	if err != nil {
		return nil, err
	}
	scope, err := ReadClaimScopeContext(rt, payload, present)
	if err != nil {
		return nil, err
	}
	return claimContextResult(scope)
}

func rpcClaimNormalize(_ context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Assignment    json.RawMessage       `json:"assignment"`
		Snapshot      *ClaimSnapshotSummary `json:"snapshot"`
		Role          *string               `json:"role"`
		CurrentHandle string                `json:"current_handle"`
		Messages      []json.RawMessage     `json:"messages"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	var scope *ClaimScope
	if input.Snapshot != nil {
		scope = &ClaimScope{Snapshot: *input.Snapshot}
		assignment, _, err := decodeGeneric(input.Assignment)
		if err != nil {
			return nil, err
		}
		if assignment != nil {
			if scope.Assignment, err = NormalizeAssignment(assignment); err != nil {
				return nil, err
			}
		}
	}
	role := rt.Getenv("GH_AW_WORK_QUEUE_ROLE")
	if input.Role != nil {
		role = *input.Role
	}
	items := []any{}
	for _, raw := range input.Messages {
		ordered, err := decodeOrdered(raw)
		if err != nil {
			return nil, err
		}
		normalized, err := NormalizeRuntimeMessage(orderedGeneric(ordered), scope, input.CurrentHandle, queueEnabled(rt.Env), role)
		if err != nil {
			item := map[string]any{"ok": false, "message": err.Error()}
			if code := ErrorCode(err); code != "" {
				item["code"] = code
			}
			items = append(items, item)
			continue
		}
		message, err := orderedJSON(orderedScoped(ordered, normalized))
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"ok": true, "message": message})
	}
	return map[string]any{"items": items}, nil
}

func rpcClaimAuthorize(ctx context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		executionRequest
		Message           json.RawMessage `json:"message"`
		Resource          json.RawMessage `json:"resource"`
		Effect            bool            `json:"effect"`
		RequireCompletion *bool           `json:"require_completion"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	x, err := input.open(rt)
	if err != nil {
		return nil, err
	}
	message, _, err := decodeGeneric(input.Message)
	if err != nil {
		return nil, err
	}
	resource, hasResource, err := decodeGeneric(input.Resource)
	if err != nil {
		return nil, err
	}
	_, proof, err := x.authorize(ctx, message, claimAuthorizeOptions{effect: input.Effect, resource: resource, hasResource: hasResource, requireCompletion: input.RequireCompletion == nil || *input.RequireCompletion})
	return proof, err
}

func rpcClaimArtifact(_ context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Assignment json.RawMessage `json:"assignment"`
		Base       *string         `json:"base"`
		Filename   string          `json:"filename"`
		CheckDir   string          `json:"check_dir"`
		CheckFile  string          `json:"check_file"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	value, err := decodeStrict(input.Assignment)
	if err != nil {
		return nil, err
	}
	assignment, err := NormalizeAssignment(value)
	if err != nil {
		return nil, err
	}
	handle, _ := assignmentMember(assignment)["handle"].(string)
	identity, err := ClaimIdentityOf(handle, assignment)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"namespace": ClaimNamespace(identity), "path": nil}
	switch {
	case input.Filename != "":
		if result["path"], err = scopedArtifactFilename(input.Filename, handle, assignment); err != nil {
			return nil, err
		}
	case input.Base != nil:
		if result["path"], err = ClaimArtifactPath(*input.Base, handle, assignment); err != nil {
			return nil, err
		}
	}
	if input.CheckFile != "" {
		return result, AssertClaimArtifactFile(input.CheckFile, input.CheckDir, handle, assignment)
	}
	if input.CheckDir != "" {
		_, err = AssertClaimArtifactDirectory(input.CheckDir, handle, assignment)
	}
	return result, err
}

// rpcGateRequest is one effect.gate request.
type rpcGateRequest struct {
	executionRequest
	Protocol          string          `json:"protocol"`
	Names             []string        `json:"names"`
	Method            string          `json:"method"`
	URL               string          `json:"url"`
	Route             string          `json:"route"`
	Params            json.RawMessage `json:"params"`
	Body              json.RawMessage `json:"body"`
	Query             string          `json:"query"`
	Variables         json.RawMessage `json:"variables"`
	CompiledResources json.RawMessage `json:"compiled_resources"`
	TargetRepository  string          `json:"target_repository"`
}

func rpcEffectGate(ctx context.Context, rt *Runtime, request json.RawMessage) (any, error) {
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
		variables, _, err := decodeGeneric(input.Variables)
		if err != nil {
			return nil, err
		}
		record, _ := variables.(object)
		if record == nil {
			record = object{}
		}
		if !isGraphMutation(input.Query) {
			return EffectGate{Kind: "read"}, nil
		}
		repositories, targets, err := x.gateGraphMutation(ctx, input.Query, record)
		if err != nil {
			return nil, err
		}
		var repository any
		if len(repositories) == 1 {
			repository = repositories[0]
		}
		gate := EffectGate{Kind: "write", Record: &EffectRecord{Repository: repository, Kind: "graphql"}, Targets: targets}
		if roots, err := MutationArguments(input.Query, record); err == nil && len(roots) == 1 && roots[0].Field == "createCommitOnBranch" {
			gate.CommitOnBranch = true
		}
		return gate, nil
	}
	if len(input.Names) == 0 {
		return nil, plainError("Claim effect call requires its client property path")
	}
	params, _, err := decodeGeneric(input.Params)
	if err != nil {
		return nil, err
	}
	body, _, err := decodeGeneric(input.Body)
	if err != nil {
		return nil, err
	}
	compiled, hasCompiled, err := decodeGeneric(input.CompiledResources)
	if err != nil {
		return nil, err
	}
	route := input.Route
	if route == "" {
		route = input.URL
	}
	call := RESTEffectCall{Names: input.Names, Method: strings.ToUpper(input.Method), Route: route, URL: input.URL, Body: body}
	call.Params, _ = params.(object)
	if list, ok := compiled.([]any); hasCompiled && ok {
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

func rpcEffectResources(ctx context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		executionRequest
		Resources  []json.RawMessage `json:"resources"`
		Operations []string          `json:"operations"`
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
		for _, raw := range input.Resources {
			value, err := decodeStrict(raw)
			if err != nil {
				return nil, err
			}
			record, ok := value.(object)
			if !ok {
				return nil, plainError("Claim effect target requires an independently resolved resource")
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

func rpcEffectAppend(_ context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Effects       []json.RawMessage `json:"effects"`
		File          string            `json:"file"`
		GraphIdentity *struct {
			Query     string          `json:"query"`
			Variables json.RawMessage `json:"variables"`
			Response  json.RawMessage `json:"response"`
		} `json:"graph_identity"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	result := map[string]any{}
	if input.GraphIdentity != nil {
		variables, _, err := decodeGeneric(input.GraphIdentity.Variables)
		if err != nil {
			return nil, err
		}
		response, _, err := decodeGeneric(input.GraphIdentity.Response)
		if err != nil {
			return nil, err
		}
		if result["id"], err = graphEffectIdentity(input.GraphIdentity.Query, variables, response); err != nil {
			return nil, err
		}
	}
	effects := make([]object, 0, len(input.Effects))
	for _, raw := range input.Effects {
		value, err := decodeStrict(raw)
		if err != nil {
			return nil, err
		}
		effect, _ := value.(object)
		effects = append(effects, effect)
	}
	file := input.File
	if file == "" {
		file = effectsFilePath(rt.Env)
	}
	lines, err := AppendClaimEffects(effects, file)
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

// executeClaimEffect runs one Claim-scoped native effect handler.
func (x *claimExecution) executeClaimEffect(ctx context.Context, request claimEffectRequest) (object, error) {
	staged := request.Staged || claimStagedMode(x.rt.Env, request.Config)
	switch request.Kind {
	case "github_rest":
		return x.executeRESTAdapter(ctx, request.Adapter, request.Message, staged)
	case "github_graphql":
		return x.executeGraphQLAdapter(ctx, request.Adapter, request.Message, staged)
	case "git_tree":
		return x.executeGitTreeAdapter(ctx, request.Adapter, request.Message, staged)
	case "sarif":
		return x.executeSARIF(ctx, request.Config, request.Message, staged)
	case "code_coverage":
		return x.executeCoverage(ctx, request.Config, request.Message, staged)
	case "upload_asset":
		return x.executeUploadAsset(ctx, request.Config, request.Message, staged)
	}
	return nil, plainError("Unsupported Claim effect handler " + quoteASCII(request.Kind))
}

func rpcEffectExecute(ctx context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		executionRequest
		Kind    string          `json:"kind"`
		Ordinal int64           `json:"ordinal"`
		Adapter json.RawMessage `json:"adapter"`
		Config  json.RawMessage `json:"config"`
		Message json.RawMessage `json:"message"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	x, err := input.open(rt)
	if err != nil {
		return nil, err
	}
	x.ordinal = input.Ordinal
	effect := claimEffectRequest{Kind: input.Kind, Staged: input.Staged}
	var values [3]any
	for index, raw := range []json.RawMessage{input.Adapter, input.Config, input.Message} {
		if values[index], _, err = decodeGeneric(raw); err != nil {
			return nil, err
		}
	}
	effect.Adapter = values[0]
	effect.Config, _ = values[1].(object)
	if effect.Config == nil {
		effect.Config = object{}
	}
	if effect.Message, _ = values[2].(object); effect.Message == nil {
		return nil, plainError("Claim effect requires an object message")
	}
	result, err := x.executeClaimEffect(ctx, effect)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": result, "effects": x.effectRecords()}, nil
}

func rpcAdapterProject(_ context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Assignment json.RawMessage `json:"assignment"`
		Type       string          `json:"type"`
		Message    json.RawMessage `json:"message"`
		Adapter    json.RawMessage `json:"adapter"`
		File       string          `json:"file"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	assignment, err := decodeStrict(input.Assignment)
	if err != nil {
		return nil, err
	}
	x, err := newClaimExecution(rt, assignment, nil)
	if err != nil {
		return nil, err
	}
	message, _, err := decodeGeneric(input.Message)
	if err != nil {
		return nil, err
	}
	adapter, _, err := decodeGeneric(input.Adapter)
	if err != nil {
		return nil, err
	}
	projected, err := x.projectClaimAdapter(message, adapter, input.Type, input.File)
	if err != nil {
		return nil, err
	}
	return map[string]any{"projected": projected}, nil
}

func rpcGitAuthorizePush(ctx context.Context, rt *Runtime, request json.RawMessage) (any, error) {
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

func rpcMemoryPrepare(_ context.Context, rt *Runtime, request json.RawMessage) (any, error) {
	var input struct {
		Message    json.RawMessage `json:"message"`
		Config     json.RawMessage `json:"config"`
		Assignment json.RawMessage `json:"assignment"`
	}
	if err := decodeRPC(request, &input); err != nil {
		return nil, err
	}
	config, _, err := decodeGeneric(input.Config)
	if err != nil {
		return nil, err
	}
	assignment, hasAssignment, err := decodeGeneric(input.Assignment)
	if err != nil {
		return nil, err
	}
	if input.Message == nil {
		input.Message = json.RawMessage("null")
	}
	return PrepareMemorySnapshot(rt.Env, input.Message, config, assignment, hasAssignment)
}

// loadPartitionedAgentOutput is loadAgentOutput({partitioning:true}) outside a
// Claim execution: every item normalized against the snapshot's Claim scope,
// failures kept as rejected items. ok=false carries the load failure text.
func loadPartitionedAgentOutput(rt *Runtime, scope *ClaimScope) ([]any, bool, string) {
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
	if strings.TrimFunc(string(data), jsWhitespace) == "" {
		rt.Info("Agent output content is empty")
		return nil, false, ""
	}
	if _, err := decodeStrict(data); err != nil {
		return nil, false, "Error parsing agent output JSON: " + err.Error()
	}
	parsed, err := decodeOrdered(data)
	if err != nil {
		return nil, false, "Error parsing agent output JSON: " + err.Error()
	}
	itemsValue, _ := orderedMember(parsed, "items")
	items, ok := itemsValue.([]any)
	if !ok {
		rt.Info("No valid items found in agent output")
		return nil, false, ""
	}
	enabled, role := queueEnabled(rt.Env), rt.Getenv("GH_AW_WORK_QUEUE_ROLE")
	result := make([]any, 0, len(items))
	for _, item := range items {
		ordered, isOrdered := item.(*orderedObject)
		if isOrdered {
			if kind, ok := ordered.values["type"].(string); ok && normalizeSafeOutputName(kind) != kind {
				ordered.set("type", normalizeSafeOutputName(kind))
			}
		}
		normalized, err := NormalizeRuntimeMessage(orderedGeneric(item), scope, "", enabled, role)
		if err == nil {
			result = append(result, orderedScoped(item, normalized))
			continue
		}
		rejected := &orderedObject{values: map[string]any{}}
		var kind any
		if isOrdered {
			kind = ordered.values["type"]
		}
		rejected.set("type", kind)
		if isOrdered {
			if handle, ok := ordered.values["claim_handle"]; ok {
				rejected.set("claim_handle", handle)
			}
		}
		rejected.set("_claimScopeError", err.Error())
		if code := ErrorCode(err); code != "" {
			rejected.set("_claimScopeErrorCode", code)
		}
		result = append(result, rejected)
	}
	return result, true, ""
}

// runPrepareClaimAdapter is the prepare job step of a Claim adapter.
func runPrepareClaimAdapter(ctx context.Context, rt *Runtime, _ *cobra.Command) error {
	if claimStagedMode(rt.Env, object{"staged": rt.Getenv("GH_AW_CLAIM_ADAPTER_STAGED")}) {
		rt.Info("Staged Claim adapter preparation skipped before execution Claims")
		return rt.SetOutput("active", "false")
	}
	payload, present, err := runEventPayload(rt)
	if err != nil {
		return err
	}
	scope, err := ReadClaimScopeContext(rt, payload, present)
	if err != nil {
		return err
	}
	if scope == nil || scope.Assignment == nil {
		return plainError("ERR_VALIDATION: Claim adapter preparation requires the authenticated immutable worker snapshot")
	}
	items, ok, failure := loadPartitionedAgentOutput(rt, scope)
	if !ok {
		if failure != "" {
			failure = ": " + failure
		}
		return plainError("ERR_VALIDATION: Claim adapter preparation cannot load agent output" + failure)
	}
	configText := rt.Getenv("GH_AW_CLAIM_ADAPTER_CONFIG")
	if configText == "" {
		configText = "{}"
	}
	adapter, err := decodeStrict([]byte(configText))
	if err != nil {
		return err
	}
	orderedAssignment := any(scope.Assignment)
	snapshotPath := rt.Getenv("GH_AW_WORK_QUEUE_SNAPSHOT")
	if snapshotPath == "" {
		snapshotPath = DefaultSnapshotPath
	}
	if data, err := os.ReadFile(snapshotPath); err == nil {
		if snapshot, err := decodeOrdered(data); err == nil {
			if worker, ok := orderedMember(snapshot, "worker"); ok {
				orderedAssignment = worker
			}
		}
	}
	client, err := rt.GitHub(TokenQueue)
	if err != nil {
		return err
	}
	result, err := prepareAdapterContext(ctx, rt, client, orderedAssignment, adapter, rt.Getenv("GH_AW_CLAIM_ADAPTER_INDEX"), rt.Getenv("GH_AW_CLAIM_ADAPTER_TYPE"), items, "")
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
	payloadText, err := jsStringify(result.Payload)
	if err != nil {
		return err
	}
	for _, output := range [][2]string{{"payload", payloadText}, {"directory", result.Directory}, {"claim_handle", result.ClaimHandle}} {
		if err := rt.SetOutput(output[0], output[1]); err != nil {
			return err
		}
	}
	return nil
}

// memoryCommand is `work-queue memory restore`.
func memoryCommand() *cobra.Command {
	command := &cobra.Command{Use: "memory", Short: "Work queue memory history (GitHub Actions only)", Args: cobra.NoArgs}
	var options MemoryRestoreOptions
	restore := &cobra.Command{
		Use: "restore", Short: "Read a memory history: the legacy branch and every Claim snapshot",
		Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := NewRuntime(cmd.OutOrStdout(), cmd.ErrOrStderr())
			client, err := rt.GitHub(TokenQueue)
			if err != nil {
				return err
			}
			history, err := RestoreMemory(cmd.Context(), client, options)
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
