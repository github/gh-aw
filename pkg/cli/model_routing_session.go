package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type sessionWorkflowInfo struct {
	EngineID           string                        `json:"engineId"`
	Model              string                        `json:"model"`
	RequestedModel     string                        `json:"requestedModel"`
	FallbackModel      string                        `json:"fallbackModel"`
	CLIVersion         string                        `json:"cliVersion"`
	AWFVersion         string                        `json:"awfVersion"`
	MCPGVersion        string                        `json:"mcpgVersion"`
	AgentVersion       string                        `json:"agentVersion"`
	TriggerType        string                        `json:"triggerType"`
	Workflow           string                        `json:"workflow"`
	CallerWorkflowRef  string                        `json:"callerWorkflowRef"`
	WorkflowRef        string                        `json:"workflowRef"`
	WorkflowSHA        string                        `json:"workflowSha"`
	SplitSignature     string                        `json:"splitSignature"`
	SplitFormatVersion int                           `json:"splitFormatVersion"`
	SplitCalleeVersion string                        `json:"splitCalleeVersion"`
	Repository         string                        `json:"repository"`
	RunID              NumericID                     `json:"runId"`
	DryRun             bool                          `json:"dryRun"`
	ModelRouting       *sessionModelRoutingPayload   `json:"modelRouting"`
	ModelSelection     *sessionModelSelectionPayload `json:"modelSelection"`
}

type sessionModelSelectionPayload struct {
	Status          string `json:"status"`
	ConfiguredModel string `json:"configuredModel"`
	ResolvedModel   string `json:"resolvedModel"`
	EffectiveModel  string `json:"effectiveModel"`
}

func (selection *sessionModelSelectionPayload) awInfo() *AwInfoModelSelection {
	if selection == nil {
		return nil
	}
	return &AwInfoModelSelection{
		Status: selection.Status, ConfiguredModel: selection.ConfiguredModel,
		ResolvedModel: selection.ResolvedModel, EffectiveModel: selection.EffectiveModel,
	}
}

type sessionModelRoutingPayload struct {
	Status            string `json:"status"`
	Source            string `json:"source"`
	Provider          string `json:"provider"`
	WireModel         string `json:"wireModel"`
	Model             string `json:"model"`
	Effort            string `json:"effort"`
	AppliedEffort     string `json:"appliedEffort"`
	EffectiveEndpoint string `json:"effectiveEndpoint"`
	SelectedEndpoint  string `json:"selectedEndpoint"`
	Mode              string `json:"mode"`
	SelectedID        string `json:"selectedId"`
	RouterVersion     string `json:"routerVersion"`
	SelectionSource   string `json:"selectionSource"`
	FallbackReason    string `json:"fallbackReason"`
	FallbackTier      string `json:"fallbackTier"`
	FailureCode       string `json:"failureCode"`
}

type sessionFirewallModelRoutingSelection struct {
	Stage     string `json:"stage"`
	Schema    string `json:"schema"`
	Objective *struct {
		Goal string `json:"goal"`
		Mode string `json:"mode"`
	} `json:"objective"`
	Provider               string              `json:"provider"`
	Labels                 *ModelRoutingLabels `json:"labels"`
	Mode                   string              `json:"mode"`
	ClassifierModel        string              `json:"classifierModel"`
	ClassifierEffort       string              `json:"classifierEffort"`
	ClassifierAttempts     int                 `json:"classifierAttempts"`
	DegradedClassification bool                `json:"degradedClassification"`
	DegradedReason         string              `json:"degradedReason"`
	SelectedID             string              `json:"selectedId"`
	SelectedProvider       string              `json:"selectedProvider"`
	SelectedModel          string              `json:"selectedModel"`
	SelectedEffort         string              `json:"selectedEffort"`
	WireModel              string              `json:"wireModel"`
	Endpoint               string              `json:"endpoint"`
	SelectionSource        string              `json:"selectionSource"`
	FallbackReason         string              `json:"fallbackReason"`
	FallbackTier           string              `json:"fallbackTier"`
	Router                 *struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"router"`
	RankedChoices []json.RawMessage `json:"rankedChoices"`
	LatencyMs     int               `json:"latencyMs"`
}

type sessionModelRoutingOutcome struct {
	Status            string `json:"status"`
	WireModel         string `json:"wireModel"`
	EffectiveEndpoint string `json:"effectiveEndpoint"`
	SelectedEndpoint  string `json:"selectedEndpoint"`
	Effort            string `json:"effort"`
	AppliedEffort     string `json:"appliedEffort"`
	FailureCode       string `json:"failureCode"`
}

type sessionModelRoutingEvent struct {
	Type       string          `json:"type"`
	Data       json.RawMessage `json:"data"`
	Provenance struct {
		Component        string `json:"component"`
		Phase            string `json:"phase"`
		Path             string `json:"path"`
		Index            *int   `json:"index"`
		AttemptID        string `json:"attemptId"`
		StartupAttemptID string `json:"startupAttemptId"`
	} `json:"provenance"`
}

type sessionModelRoutingAttribution struct {
	WorkflowInfo              *sessionWorkflowInfo
	ModelConfig               *AwInfoModelConfig
	MainModelResolution       *sessionModelResolutionRecord
	FirewallSelection         *sessionFirewallModelRoutingSelection
	FirewallFailure           *ModelRoutingFailure
	FirewallRequests          []modelRoutingRecord
	Outcome                   *sessionModelRoutingOutcome
	Mismatches                []ModelEndpointMismatch
	UnavailableSubagentModels []sessionSubagentModelUnavailable
	RetryEvents               []sessionModelRoutingEvent
	Observation               *RoutingObservation
}

// ModelEndpointMismatch describes a model/API incompatibility reported by the unified session.
type ModelEndpointMismatch struct {
	Category           string   `json:"category"`
	Phase              string   `json:"phase"`
	ConfiguredModel    string   `json:"configured_model"`
	ResolvedModel      string   `json:"resolved_model"`
	WireAPI            string   `json:"wire_api"`
	WireAPISource      string   `json:"wire_api_source"`
	SupportedEndpoints []string `json:"supported_endpoints"`
	Detail             string   `json:"detail"`
	Fix                string   `json:"fix"`
	Model              string   `json:"model,omitempty"`
	Endpoint           string   `json:"endpoint,omitempty"`
}

// isTrustedWorkflowInfo reports whether a workflow metadata event comes from a
// runner-written aw_info.json rather than from agent-writable files.
func (event sessionModelRoutingEvent) isTrustedWorkflowInfo() bool {
	return event.Provenance.Component == "workflow" &&
		(event.Provenance.Path == "aw_info.json" ||
			(event.Provenance.Path == "runtime/aw_info.json" && event.Provenance.Phase == "agent") ||
			event.Provenance.Path == "activation/aw_info.json" ||
			event.Provenance.Path == "usage/aw_info.json")
}

func readSessionModelEndpointMismatches(runDir string) []ModelEndpointMismatch {
	attribution, _, err := readSessionModelRouting(runDir)
	if err != nil {
		auditReportLog.Printf("Failed to read model endpoint mismatch diagnostics from unified session: %v", err)
		return nil
	}
	if attribution == nil {
		return nil
	}
	return attribution.Mismatches
}

type sessionSubagentModelUnavailable struct {
	AgentName     string `json:"agentName"`
	DeclaredModel string `json:"declaredModel"`
	Model         string `json:"model"`
}

func readSessionModelRouting(runDir string) (*sessionModelRoutingAttribution, bool, error) {
	if runDir == "" {
		return nil, false, nil
	}
	for _, relative := range []string{"usage/aw_session.jsonl", "aw_session.jsonl"} {
		path := filepath.Join(runDir, filepath.FromSlash(relative))
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, false, fmt.Errorf("%s: %w", relative, err)
		}
		if err := validateSubagentSessionSource(path); err != nil {
			return nil, false, fmt.Errorf("%s: %w", relative, err)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", relative, err)
		}
		attribution, err := readSessionModelRoutingEvents(file)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", relative, err)
		}
		found := attribution.WorkflowInfo != nil
		return attribution, found, nil
	}
	return nil, false, nil
}

func readSessionModelRoutingEvents(file *os.File) (result *sessionModelRoutingAttribution, err error) {
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	attribution := &sessionModelRoutingAttribution{}
	reader := bufio.NewReader(file)
	for lineNumber := 1; ; lineNumber++ {
		line, oversized, readErr := readUnifiedSessionLine(reader)
		if oversized {
			return nil, fmt.Errorf("oversized session record on line %d", lineNumber)
		}
		if line = bytes.TrimSpace(line); len(line) > 0 {
			if err := decodeSessionModelRoutingEvent(line, lineNumber, attribution); err != nil {
				return nil, err
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return attribution, nil
			}
			return nil, fmt.Errorf("failed to read session: %w", readErr)
		}
	}
}

func decodeSessionModelRoutingEvent(line []byte, lineNumber int, attribution *sessionModelRoutingAttribution) error {
	var event sessionModelRoutingEvent
	if err := json.Unmarshal(line, &event); err != nil {
		return fmt.Errorf("invalid session event on line %d: %w", lineNumber, err)
	}
	switch {
	case (event.Type == "harness.attempt" || event.Type == "harness.retry" || event.Type == "harness.decision") && event.Provenance.Component == "harness":
		attribution.RetryEvents = append(attribution.RetryEvents, event)
	case event.Type == "engine.retry" && event.Provenance.Component == "agent":
		attribution.RetryEvents = append(attribution.RetryEvents, event)
	case event.Type == "session.result" && event.Provenance.Component == "agent":
		var payload struct {
			EngineRetry json.RawMessage `json:"engineRetry"`
		}
		if json.Unmarshal(event.Data, &payload) == nil && len(payload.EngineRetry) > 0 {
			attribution.RetryEvents = append(attribution.RetryEvents, event)
		}
	case event.Type == "workflow.info" && event.isTrustedWorkflowInfo():
		var info sessionWorkflowInfo
		if err := json.Unmarshal(event.Data, &info); err != nil {
			return fmt.Errorf("invalid workflow.info on line %d: %w", lineNumber, err)
		}
		attribution.WorkflowInfo = &info
	case event.Type == "model.config" && event.isTrustedWorkflowInfo():
		// The collector projects aw_info.model_config next to workflow.info with the
		// same provenance; it records the requested router value, such as router/economy.
		var config AwInfoModelConfig
		if err := json.Unmarshal(event.Data, &config); err != nil {
			return fmt.Errorf("invalid model.config on line %d: %w", lineNumber, err)
		}
		attribution.ModelConfig = &config
	case event.Type == "model_routing.outcome" && event.Provenance.Component == "agent" && event.Provenance.Phase == "agent":
		var outcome sessionModelRoutingOutcome
		if err := json.Unmarshal(event.Data, &outcome); err != nil {
			return fmt.Errorf("invalid model_routing.outcome on line %d: %w", lineNumber, err)
		}
		attribution.Outcome = &outcome
	case event.Type == "model.resolution":
		if event.Provenance.Component != "model_resolution" ||
			event.Provenance.Phase != "agent" ||
			event.Provenance.Path != "agent/model-resolution.json" {
			return nil
		}
		record, valid := decodeModelResolution(event.Data)
		if !valid {
			auditReportLog.Printf("Ignoring invalid model.resolution on line %d", lineNumber)
			return nil
		}
		if record.Role == "main" {
			attribution.MainModelResolution = &record
		}
	case event.Type == "model_endpoint.mismatch":
		if event.Provenance.Component != "model_endpoint" ||
			event.Provenance.Path != "agent/model-endpoint-mismatch.json" {
			return nil
		}
		var mismatch ModelEndpointMismatch
		if err := json.Unmarshal(event.Data, &mismatch); err != nil ||
			!validModelEndpointMismatchData(event.Data) ||
			event.Provenance.Phase != mismatch.Phase {
			auditReportLog.Printf("Ignoring invalid model_endpoint.mismatch on line %d", lineNumber)
			return nil
		}
		attribution.Mismatches = append(attribution.Mismatches, mismatch)
	case event.Type == "subagent.model_unavailable" && event.Provenance.Component == "agent" && event.Provenance.Phase == "agent":
		var unavailable sessionSubagentModelUnavailable
		if json.Unmarshal(event.Data, &unavailable) == nil &&
			unavailable.AgentName != "" && unavailable.DeclaredModel != "" && unavailable.Model != "" {
			attribution.UnavailableSubagentModels = append(attribution.UnavailableSubagentModels, unavailable)
		}
	case event.Type == "firewall.model_routing" && event.Provenance.Component == "firewall" && event.Provenance.Phase == "agent":
		var selection sessionFirewallModelRoutingSelection
		if err := json.Unmarshal(event.Data, &selection); err != nil {
			auditReportLog.Printf("Ignoring invalid firewall.model_routing on line %d: %v", lineNumber, err)
			return nil
		}
		switch selection.Stage {
		case "selection":
			selection.SelectionSource = sanitizeModelRoutingSelectionSource(selection.SelectionSource)
			selection.FallbackReason = sanitizeModelRoutingFallbackReason(selection.FallbackReason)
			selection.FallbackTier = sanitizeModelRoutingFallbackTier(selection.FallbackTier)
			attribution.FirewallSelection = &selection
			attribution.FirewallFailure = nil
		case "failure":
			var failure struct {
				Code   string `json:"code"`
				Detail string `json:"detail"`
			}
			if json.Unmarshal(event.Data, &failure) == nil && (failure.Code != "" || failure.Detail != "") {
				attribution.FirewallFailure = &ModelRoutingFailure{Code: failure.Code, Detail: failure.Detail}
			}
		case "request":
			var req struct {
				Schema          string   `json:"schema"`
				LegacySchema    string   `json:"_schema"`
				RequestID       string   `json:"requestId"`
				LegacyRequestID string   `json:"request_id"`
				Routed          string   `json:"routed"`
				Deviations      []string `json:"deviations"`
				RequestedModel  string   `json:"requestedModel"`
				LegacyReqModel  string   `json:"requested_model"`
				RequestedEffort string   `json:"requestedEffort"`
				LegacyReqEffort string   `json:"requested_effort"`
				Outcome         string   `json:"outcome"`
			}
			if json.Unmarshal(event.Data, &req) == nil {
				attribution.FirewallRequests = append(attribution.FirewallRequests, modelRoutingRecord{
					Schema:          firstNonEmpty(req.Schema, req.LegacySchema),
					Stage:           "request",
					RequestID:       firstNonEmpty(req.RequestID, req.LegacyRequestID),
					Routed:          req.Routed,
					Deviations:      req.Deviations,
					RequestedModel:  firstNonEmpty(req.RequestedModel, req.LegacyReqModel),
					RequestedEffort: firstNonEmpty(req.RequestedEffort, req.LegacyReqEffort),
					Outcome:         req.Outcome,
				})
			}
		}
	case event.Type == "routing.observation" && event.Provenance.Component == "collector" && event.Provenance.Phase == "conclusion":
		attribution.Observation = parseRoutingObservation(event.Data, lineNumber)
	}
	return nil
}

func sanitizeModelRoutingSelectionSource(value string) string {
	switch value {
	case "router", "fallback":
		return value
	default:
		return ""
	}
}

func sanitizeModelRoutingFallbackTier(value string) string {
	switch value {
	case "standard", "premium", "unclassified", "lightweight", "none":
		return value
	default:
		return ""
	}
}

func sanitizeModelRoutingFallbackReason(value string) string {
	if value == "" || len(value) > 64 {
		return ""
	}
	for i := range len(value) {
		c := value[i]
		isIdent := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == ':' || c == '-'
		if !isIdent {
			return ""
		}
	}
	return value
}

// parseRoutingObservation returns the verdict when it uses T-UAS-094's
// vocabulary: a known reason, and only with skip.
func parseRoutingObservation(data json.RawMessage, lineNumber int) *RoutingObservation {
	var observation RoutingObservation
	if json.Unmarshal(data, &observation) == nil {
		switch observation.Outcome {
		case "success", "failure":
			if observation.Reason == "" {
				return &observation
			}
		case "skip":
			switch observation.Reason {
			case "cancelled", "infrastructure", "rate_limited", "pair_mismatch", "unknown_evidence":
				return &observation
			}
		}
	}
	auditReportLog.Printf("Ignoring invalid routing.observation on line %d", lineNumber)
	return nil
}

func validModelEndpointMismatchData(data json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return false
	}
	for _, key := range []string{"category", "phase", "configured_model", "resolved_model", "wire_api", "wire_api_source", "detail", "fix", "model", "endpoint"} {
		value, present := fields[key]
		if !present && (key == "model" || key == "endpoint") {
			continue
		}
		var text string
		if !present || bytes.Equal(bytes.TrimSpace(value), []byte("null")) || json.Unmarshal(value, &text) != nil {
			return false
		}
		if key == "category" && text != "model_endpoint_mismatch" ||
			key == "phase" && text != "startup" && text != "runtime" {
			return false
		}
	}
	var endpoints []json.RawMessage
	if json.Unmarshal(fields["supported_endpoints"], &endpoints) != nil || endpoints == nil {
		return false
	}
	for _, endpoint := range endpoints {
		var text string
		if bytes.Equal(bytes.TrimSpace(endpoint), []byte("null")) || json.Unmarshal(endpoint, &text) != nil {
			return false
		}
	}
	return true
}

func (attribution *sessionModelRoutingAttribution) modelRouting() *AwInfoModelRouting {
	if attribution == nil {
		return nil
	}
	var routing AwInfoModelRouting
	found := false
	if info := attribution.WorkflowInfo; info != nil && info.ModelRouting != nil {
		data := info.ModelRouting
		routing = AwInfoModelRouting{
			Status: data.Status, Source: data.Source, Provider: data.Provider,
			Model: data.Model, WireModel: data.WireModel, Effort: data.Effort,
			AppliedEffort: data.AppliedEffort, Endpoint: data.EffectiveEndpoint,
			SelectedEndpoint: data.SelectedEndpoint, Mode: data.Mode,
			SelectedID: data.SelectedID, RouterVersion: data.RouterVersion,
			SelectionSource: sanitizeModelRoutingSelectionSource(data.SelectionSource),
			FallbackReason:  sanitizeModelRoutingFallbackReason(data.FallbackReason),
			FallbackTier:    sanitizeModelRoutingFallbackTier(data.FallbackTier),
			FailureCode:     data.FailureCode,
		}
		found = true
	}
	if !found {
		return nil
	}
	return &routing
}

func (attribution *sessionModelRoutingAttribution) outcomeDisagreesWith(routing *AwInfoModelRouting) bool {
	if attribution == nil || attribution.Outcome == nil || routing == nil {
		return false
	}
	outcome := attribution.Outcome
	return (outcome.Status != "" && routing.Status != "" && outcome.Status != routing.Status) ||
		(outcome.WireModel != "" && routing.WireModel != "" && outcome.WireModel != routing.WireModel) ||
		(outcome.EffectiveEndpoint != "" && routing.Endpoint != "" && outcome.EffectiveEndpoint != routing.Endpoint) ||
		(outcome.SelectedEndpoint != "" && routing.SelectedEndpoint != "" && outcome.SelectedEndpoint != routing.SelectedEndpoint) ||
		(outcome.Effort != "" && routing.Effort != "" && outcome.Effort != routing.Effort) ||
		(outcome.AppliedEffort != "" && routing.AppliedEffort != "" && outcome.AppliedEffort != routing.AppliedEffort) ||
		(outcome.FailureCode != "" && routing.FailureCode != "" && outcome.FailureCode != routing.FailureCode)
}

func (attribution *sessionModelRoutingAttribution) awInfo() *AwInfo {
	if attribution == nil || attribution.WorkflowInfo == nil {
		return nil
	}
	workflow := attribution.WorkflowInfo
	return &AwInfo{
		EngineID:           workflow.EngineID,
		Model:              workflow.Model,
		RequestedModel:     workflow.RequestedModel,
		FallbackModel:      workflow.FallbackModel,
		CLIVersion:         workflow.CLIVersion,
		AwfVersion:         workflow.AWFVersion,
		AwmgVersion:        workflow.MCPGVersion,
		Version:            workflow.AgentVersion,
		WorkflowName:       workflow.Workflow,
		CallerWorkflowRef:  workflow.CallerWorkflowRef,
		WorkflowRef:        workflow.WorkflowRef,
		WorkflowSHA:        workflow.WorkflowSHA,
		SplitSignature:     workflow.SplitSignature,
		SplitFormatVersion: workflow.SplitFormatVersion,
		SplitCalleeVersion: workflow.SplitCalleeVersion,
		Repository:         workflow.Repository,
		RunID:              workflow.RunID,
		DryRun:             workflow.DryRun,
		EventName:          workflow.TriggerType,
		ModelRouting:       attribution.modelRouting(),
		ModelSelection:     workflow.ModelSelection.awInfo(),
		ModelConfig:        attribution.ModelConfig,
	}
}
