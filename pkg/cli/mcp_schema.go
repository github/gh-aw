package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/uasdtw"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/google/jsonschema-go/jsonschema"
)

var mcpSchemaLog = logger.New("cli:mcp_schema")

// GenerateSchema generates a JSON schema from a Go struct type.
// This is used for both MCP tool input parameters (InputSchema) and output data types.
// The schema conforms to JSON Schema draft 2020-12 and draft-07.
//
// Schema generation rules:
//   - json tags define property names
//   - jsonschema tags define descriptions
//   - omitempty/omitzero mark optional fields
//   - Pointer types include null in their type array
//   - Slices allow null values (jsonschema-go v0.4.0+)
//   - PropertyOrder maintains deterministic field ordering (v0.4.0+)
//
// MCP Requirements:
//   - Tool input/output schemas must be objects (not arrays or primitives)
//   - All properties should have descriptions for better LLM understanding
//   - Required vs optional fields must be correctly specified
//
// Example:
//
//	type MyArgs struct {
//	    Name string `json:"name" jsonschema:"Name of the user"`
//	    Age  int    `json:"age,omitempty" jsonschema:"Age in years"`
//	}
//	schema, err := GenerateSchema[MyArgs]()
func GenerateSchema[T any]() (*jsonschema.Schema, error) {
	return jsonschema.For[T](nil)
}

// GenerateOutputSchema generates a JSON schema for a structured command output type.
func GenerateOutputSchema[T any]() (*jsonschema.Schema, error) {
	return GenerateSchema[T]()
}

// MarshalOutputSchema serializes a generated output schema using the CLI's
// standard indented JSON format.
func MarshalOutputSchema(schema *jsonschema.Schema) ([]byte, error) {
	data, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal output schema to JSON: %w", err)
	}
	return append(data, '\n'), nil
}

// GenerateNamedOutputSchema generates and serializes a known CLI output schema.
func GenerateNamedOutputSchema(name string) ([]byte, error) {
	var (
		schema *jsonschema.Schema
		err    error
	)
	switch name {
	case "audit":
		schema, err = generateAuditOutputSchema()
	case "uas-dtw":
		schema, err = GenerateOutputSchema[uasdtw.Result]()
		if err == nil {
			constrainUASDTW(schema)
		}
	case "logs":
		schema, err = generateLogsOutputSchema()
	case "logs-jsonl":
		schema, err = generateLogsJSONLItemSchema()
	default:
		return nil, fmt.Errorf("unsupported schema: %s", name)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to generate %s schema: %w", name, err)
	}
	fixCreatedItemIDSchema(schema)
	makeOutcomeEvidenceCompletenessOptional(schema)
	constrainSteeringDeliverySchema(schema)
	constrainDependencyEvidenceSchema(schema)
	return MarshalOutputSchema(schema)
}

func constrainDependencyEvidenceSchema(schema *jsonschema.Schema) {
	if schema == nil {
		return
	}
	if unsupportedTool, ok := schema.Properties["unsupported_tool"]; ok {
		unsupportedTool.Enum = []any{
			string(workflow.RuntimeDiagnosticToolNPM),
			string(workflow.RuntimeDiagnosticToolUV),
			string(workflow.RuntimeDiagnosticToolNuGet),
			string(workflow.RuntimeDiagnosticToolPip),
			string(workflow.RuntimeDiagnosticToolYarn),
			string(workflow.RuntimeDiagnosticToolPNPM),
			string(workflow.RuntimeDiagnosticToolBun),
		}
	}
	for _, child := range schema.Properties {
		constrainDependencyEvidenceSchema(child)
	}
	if schema.Items != nil {
		constrainDependencyEvidenceSchema(schema.Items)
	}
	for _, child := range schema.ItemsArray {
		constrainDependencyEvidenceSchema(child)
	}
	if schema.AdditionalProperties != nil {
		constrainDependencyEvidenceSchema(schema.AdditionalProperties)
	}
	for _, child := range schema.OneOf {
		constrainDependencyEvidenceSchema(child)
	}
	for _, child := range schema.AnyOf {
		constrainDependencyEvidenceSchema(child)
	}
	for _, child := range schema.AllOf {
		constrainDependencyEvidenceSchema(child)
	}
}

func makeOutcomeEvidenceCompletenessOptional(schema *jsonschema.Schema) {
	if schema == nil {
		return
	}
	if _, ok := schema.Properties["zero_touch_evidence_complete"]; ok {
		required := schema.Required[:0]
		for _, name := range schema.Required {
			if name != "zero_touch_evidence_complete" {
				required = append(required, name)
			}
		}
		schema.Required = required
	}
	for _, child := range schema.Properties {
		makeOutcomeEvidenceCompletenessOptional(child)
	}
	if schema.Items != nil {
		makeOutcomeEvidenceCompletenessOptional(schema.Items)
	}
	for _, child := range schema.ItemsArray {
		makeOutcomeEvidenceCompletenessOptional(child)
	}
	if schema.AdditionalProperties != nil {
		makeOutcomeEvidenceCompletenessOptional(schema.AdditionalProperties)
	}
	for _, child := range schema.OneOf {
		makeOutcomeEvidenceCompletenessOptional(child)
	}
	for _, child := range schema.AnyOf {
		makeOutcomeEvidenceCompletenessOptional(child)
	}
	for _, child := range schema.AllOf {
		makeOutcomeEvidenceCompletenessOptional(child)
	}
}

// fixCreatedItemIDSchema walks the generated schema tree and narrows any
// "id" property that was inferred as an unconstrained schema (from a Go
// `any` field, e.g. CreatedItemReport.ID) down to the set of concrete types
// that safe-output handlers actually populate: a numeric database ID
// (GitHub) or a string identifier (Jira, Linear, etc.).
func fixCreatedItemIDSchema(schema *jsonschema.Schema) {
	if schema == nil {
		return
	}
	if id, ok := schema.Properties["id"]; ok && isUnconstrainedSchema(id) {
		id.Types = []string{"string", "integer"}
	}
	for name, child := range schema.Properties {
		if name == "id" {
			continue
		}
		fixCreatedItemIDSchema(child)
	}
	if schema.Items != nil {
		fixCreatedItemIDSchema(schema.Items)
	}
	for _, child := range schema.ItemsArray {
		fixCreatedItemIDSchema(child)
	}
	if schema.AdditionalProperties != nil {
		fixCreatedItemIDSchema(schema.AdditionalProperties)
	}
	for _, child := range schema.OneOf {
		fixCreatedItemIDSchema(child)
	}
	for _, child := range schema.AnyOf {
		fixCreatedItemIDSchema(child)
	}
	for _, child := range schema.AllOf {
		fixCreatedItemIDSchema(child)
	}
}

// constrainSteeringDeliverySchema walks the generated schema tree and pairs
// each steering_deliveries item's trigger with its threshold, matching
// TokenUsageSteeringDelivery decoding: a threshold trigger carries 80, 90, 95
// or 99 and a little_left trigger carries a null threshold.
func constrainSteeringDeliverySchema(schema *jsonschema.Schema) {
	if schema == nil {
		return
	}
	if deliveries, ok := schema.Properties["steering_deliveries"]; ok && deliveries.Items != nil {
		item := deliveries.Items
		if steeringType, hasType := item.Properties["type"]; hasType {
			steeringType.Enum = []any{"ai_credit", "timeout"}
		}
		if conversation, hasConversation := item.Properties["conversation"]; hasConversation {
			conversation.Pattern = "^[0-9a-f]{12}$"
		}
		if _, hasTrigger := item.Properties["trigger"]; hasTrigger {
			if _, hasThreshold := item.Properties["threshold"]; hasThreshold {
				item.OneOf = []*jsonschema.Schema{
					steeringDeliveryTriggerSchema(steeringTriggerThreshold, &jsonschema.Schema{Type: "integer", Enum: []any{80, 90, 95, 99}}),
					steeringDeliveryTriggerSchema(steeringTriggerLittleLeft, &jsonschema.Schema{Type: "null"}),
				}
			}
		}
	}
	for _, child := range schema.Properties {
		constrainSteeringDeliverySchema(child)
	}
	if schema.Items != nil {
		constrainSteeringDeliverySchema(schema.Items)
	}
	for _, child := range schema.ItemsArray {
		constrainSteeringDeliverySchema(child)
	}
	if schema.AdditionalProperties != nil {
		constrainSteeringDeliverySchema(schema.AdditionalProperties)
	}
	for _, child := range schema.OneOf {
		constrainSteeringDeliverySchema(child)
	}
	for _, child := range schema.AnyOf {
		constrainSteeringDeliverySchema(child)
	}
	for _, child := range schema.AllOf {
		constrainSteeringDeliverySchema(child)
	}
}

func steeringDeliveryTriggerSchema(trigger string, threshold *jsonschema.Schema) *jsonschema.Schema {
	var value any = trigger
	return &jsonschema.Schema{
		Properties: map[string]*jsonschema.Schema{
			"trigger":   {Const: &value},
			"threshold": threshold,
		},
		Required: []string{"trigger", "threshold"},
	}
}

// isUnconstrainedSchema reports whether a schema imposes no type constraint,
// which is how jsonschema-go represents a Go `any`/`interface{}` field.
func isUnconstrainedSchema(schema *jsonschema.Schema) bool {
	return schema != nil && schema.Type == "" && schema.Types == nil
}

type cachedLogsJSONLRunItemSchema struct {
	SchemaVersion int                    `json:"schema_version"`
	Kind          string                 `json:"kind"`
	Run           cachedLogsJSONLRunData `json:"run"`
}

type cachedWorkflowRunListItemSchema struct {
	DatabaseID   int64     `json:"databaseId"`
	Number       int       `json:"number"`
	URL          string    `json:"url"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	WorkflowName string    `json:"workflowName"`
	CreatedAt    time.Time `json:"createdAt"`
	StartedAt    time.Time `json:"startedAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Event        string    `json:"event"`
	HeadBranch   string    `json:"headBranch"`
	HeadSha      string    `json:"headSha"`
	DisplayTitle string    `json:"displayTitle"`
	Attempt      int       `json:"attempt"`
}

type cachedLogsJSONLWorkflowRunsItemSchema struct {
	SchemaVersion int                               `json:"schema_version"`
	Kind          string                            `json:"kind"`
	Request       cachedWorkflowRunsRequest         `json:"request"`
	Payload       []cachedWorkflowRunListItemSchema `json:"payload"`
}

type cachedLogsJSONLRateLimitItemSchema struct {
	SchemaVersion int                      `json:"schema_version"`
	Kind          string                   `json:"kind"`
	RateLimit     GitHubAPIRateLimitReport `json:"rate_limit"`
}

type cachedLogsJSONLSafeOutputItemSchema struct {
	SchemaVersion int                          `json:"schema_version"`
	Kind          string                       `json:"kind"`
	SafeOutput    cachedLogsJSONLSafeOutputRow `json:"safe_output"`
}

func generateLogsJSONLItemSchema() (*jsonschema.Schema, error) {
	run, err := GenerateOutputSchema[cachedLogsJSONLRunItemSchema]()
	if err != nil {
		return nil, err
	}
	run.Properties["schema_version"].Enum = []any{cachedLogsJSONLSchemaVersion}
	run.Properties["kind"].Enum = []any{cachedLogsJSONLKindRun}
	run.Properties["run"].Properties["aic_coverage"].Enum = []any{logsAICAvailable, logsAICUnavailable}
	auditData, err := generateAuditDataOutputSchema()
	if err != nil {
		return nil, err
	}
	if err := replacePropertySchema(run, []string{"run", "audit"}, auditData); err != nil {
		return nil, err
	}
	workflowRuns, err := GenerateOutputSchema[cachedLogsJSONLWorkflowRunsItemSchema]()
	if err != nil {
		return nil, err
	}
	workflowRuns.Properties["schema_version"].Enum = []any{cachedLogsJSONLSchemaVersion}
	workflowRuns.Properties["kind"].Enum = []any{cachedLogsJSONLKindWorkflowRuns}
	workflowRuns.Properties["payload"].Types = nil
	workflowRuns.Properties["payload"].Type = "array"
	workflowRuns.Properties["payload"].Items.AdditionalProperties = &jsonschema.Schema{}
	rateLimit, err := GenerateOutputSchema[cachedLogsJSONLRateLimitItemSchema]()
	if err != nil {
		return nil, err
	}
	rateLimit.Properties["schema_version"].Enum = []any{cachedLogsJSONLSchemaVersion}
	rateLimit.Properties["kind"].Enum = []any{cachedLogsJSONLKindRateLimit}
	safeOutput, err := GenerateOutputSchema[cachedLogsJSONLSafeOutputItemSchema]()
	if err != nil {
		return nil, err
	}
	safeOutput.Properties["schema_version"].Enum = []any{cachedLogsJSONLSchemaVersion}
	safeOutput.Properties["kind"].Enum = []any{cachedLogsJSONLKindSafeOutput}
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{run, workflowRuns, rateLimit, safeOutput}}, nil
}

func constrainUASDTW(schema *jsonschema.Schema) {
	schema.Types = nil
	schema.Type = "object"
	schema.Properties["algorithm"].Enum = []any{"uas-dtw"}
	schema.Properties["schemaVersion"].Enum = []any{1}
	schema.Properties["profileVersion"].Enum = []any{1, 2}
	schema.Properties["strategy"].Enum = []any{"independent", "shared"}
	for _, profile := range uasdtw.Profiles() {
		schema.Properties["profile"].Enum = append(schema.Properties["profile"].Enum, profile)
	}
	statuses := []any{uasdtw.Available, uasdtw.Empty, uasdtw.Missing, uasdtw.Partial, uasdtw.Redacted, uasdtw.Unsupported, uasdtw.Incompatible, uasdtw.BudgetExceeded}
	for _, side := range []string{"left", "right"} {
		schema.Properties[side].Properties["networkStatus"].Enum = statuses
		schema.Properties[side].Properties["securityStatus"].Enum = statuses
	}
	for _, channels := range []*jsonschema.Schema{schema.Properties["channels"], schema.Properties["branches"].Items.Properties["channels"]} {
		fields := channels.AdditionalProperties.Properties
		fields["version"].Enum = []any{1, 2}
		fields["normalization"].Enum = []any{"sum-lengths-v1", "shared-mean-v1", "ordered-equality-v1"}
		for _, key := range []string{"status", "leftStatus", "rightStatus"} {
			fields[key].Enum = statuses
		}
	}
}

func generateAuditOutputSchema() (*jsonschema.Schema, error) {
	auditData, err := generateAuditDataOutputSchema()
	if err != nil {
		return nil, err
	}
	auditDiff, err := GenerateOutputSchema[AuditDiff]()
	if err != nil {
		return nil, err
	}
	auditDiffs, err := GenerateOutputSchema[[]AuditDiff]()
	if err != nil {
		return nil, err
	}
	constrainUASDTW(auditDiff.Properties["dtw"])
	constrainUASDTW(auditDiffs.Items.Properties["dtw"])
	groupedAudit, err := GenerateOutputSchema[GroupedAuditReport]()
	if err != nil {
		return nil, err
	}
	incompleteAudit, err := GenerateOutputSchema[incompleteAuditOutputSchema]()
	if err != nil {
		return nil, err
	}
	jobEvidence, err := GenerateOutputSchema[auditJobEvidencePayload]()
	if err != nil {
		return nil, err
	}
	incompleteAudit.Properties["partial"].Const = boolSchemaConst(true)
	incompleteAudit.Properties["complete"].Const = boolSchemaConst(false)
	incompleteAudit.Properties["stage"].Enum = []any{"metadata", "artifacts", "analysis", "report", "job_logs", "cached_report"}
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{auditData, auditDiff, auditDiffs, groupedAudit, incompleteAudit, jobEvidence}}, nil
}

type incompleteAuditOutputSchema struct {
	Partial            bool                          `json:"partial"`
	Complete           bool                          `json:"complete"`
	Error              string                        `json:"error"`
	Stage              string                        `json:"stage"`
	Overview           OverviewData                  `json:"overview"`
	Suggestions        []string                      `json:"suggestions"`
	DependencyEvidence *[]AuditDependencyObservation `json:"dependency_evidence,omitempty"`
	Jobs               []JobData                     `json:"jobs,omitempty"`
	MissingTools       []MissingToolReport           `json:"missing_tools,omitempty"`
	MissingData        []MissingDataReport           `json:"missing_data,omitempty"`
	MCPFailures        []MCPFailureReport            `json:"mcp_failures,omitempty"`
}

func boolSchemaConst(value bool) *any {
	var constraint any = value
	return &constraint
}

func generateLogsOutputSchema() (*jsonschema.Schema, error) {
	logsData, err := generateLogsDataOutputSchema()
	if err != nil {
		return nil, err
	}
	crossRun, err := generateCrossRunAuditOutputSchema()
	if err != nil {
		return nil, err
	}
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{logsData, crossRun}}, nil
}

// These wire types mirror custom MarshalJSON output, which reflection cannot infer.
type toolUsageSummaryWire struct {
	Name          string `json:"name"`
	TotalCalls    int    `json:"total_calls"`
	Runs          int    `json:"runs"`
	MaxOutputSize int    `json:"max_output_size,omitempty"`
	MaxDuration   string `json:"max_duration,omitempty"`
}

type mcpServerHealthDetailWire struct {
	ServerName   string  `json:"server_name"`
	RequestCount int     `json:"request_count"`
	ToolCalls    int     `json:"tool_calls"`
	ErrorCount   int     `json:"error_count"`
	ErrorRate    float64 `json:"error_rate"`
	ErrorRateStr string  `json:"error_rate_str"`
	AvgLatency   string  `json:"avg_latency"`
	Status       string  `json:"status"`
}

type mcpServerCrossRunHealthWire struct {
	ServerName    string  `json:"server_name"`
	RunsConnected int     `json:"runs_connected"`
	TotalRuns     int     `json:"total_runs"`
	TotalCalls    int     `json:"total_calls"`
	TotalErrors   int     `json:"total_errors"`
	ErrorRate     float64 `json:"error_rate"`
	Unreliable    bool    `json:"unreliable"`
}

type mcpFailureSummaryWire struct {
	ServerName string   `json:"server_name"`
	Count      int      `json:"count"`
	Workflows  []string `json:"workflows"`
	RunIDs     []int64  `json:"run_ids"`
}

type domainAnalysisWireSchema struct {
	TotalRequests  int      `json:"total_requests"`
	AllowedCount   int      `json:"allowed_count"`
	BlockedCount   int      `json:"blocked_count"`
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
}

func generateAuditDataOutputSchema() (*jsonschema.Schema, error) {
	schema, err := GenerateOutputSchema[AuditData]()
	if err != nil {
		return nil, err
	}
	wire, err := GenerateOutputSchema[mcpServerHealthDetailWire]()
	if err != nil {
		return nil, err
	}
	if err := replaceArrayItemSchema(schema, []string{"mcp_server_health", "servers"}, wire); err != nil {
		return nil, err
	}
	return schema, nil
}

func generateLogsDataOutputSchema() (*jsonschema.Schema, error) {
	schema, err := GenerateOutputSchema[LogsData]()
	if err != nil {
		return nil, err
	}
	schema.Properties["summary"].Properties["aic_coverage"].Enum = []any{logsAICAvailable, logsAICPartial, logsAICUnavailable}
	schema.Properties["runs"].Items.Properties["aic_coverage"].Enum = []any{logsAICAvailable, logsAICUnavailable}
	wire, err := GenerateOutputSchema[toolUsageSummaryWire]()
	if err != nil {
		return nil, err
	}
	if err := replaceArrayItemSchema(schema, []string{"tool_usage"}, wire); err != nil {
		return nil, err
	}
	mcpFailures, err := GenerateOutputSchema[mcpFailureSummaryWire]()
	if err != nil {
		return nil, err
	}
	if err := replaceArrayItemSchema(schema, []string{"mcp_failures"}, mcpFailures); err != nil {
		return nil, err
	}
	accessAnalysis, err := GenerateOutputSchema[domainAnalysisWireSchema]()
	if err != nil {
		return nil, err
	}
	if err := replaceMapValueSchema(schema, []string{"access_log", "by_workflow"}, accessAnalysis); err != nil {
		return nil, err
	}
	return schema, nil
}

func generateCrossRunAuditOutputSchema() (*jsonschema.Schema, error) {
	schema, err := GenerateOutputSchema[CrossRunAuditReport]()
	if err != nil {
		return nil, err
	}
	wire, err := GenerateOutputSchema[mcpServerCrossRunHealthWire]()
	if err != nil {
		return nil, err
	}
	if err := replaceArrayItemSchema(schema, []string{"mcp_health"}, wire); err != nil {
		return nil, err
	}
	return schema, nil
}

func replaceArrayItemSchema(schema *jsonschema.Schema, path []string, replacement *jsonschema.Schema) error {
	lastProperty, err := lastSchemaPathProperty(path)
	if err != nil {
		return err
	}
	target := schema
	for _, property := range path {
		var ok bool
		target, ok = target.Properties[property]
		if !ok {
			return fmt.Errorf("schema property %q not found", property)
		}
	}
	if target.Items == nil {
		return fmt.Errorf("schema property %q is not an array", lastProperty)
	}
	target.Items = replacement
	return nil
}

func replacePropertySchema(schema *jsonschema.Schema, path []string, replacement *jsonschema.Schema) error {
	lastProperty, err := lastSchemaPathProperty(path)
	if err != nil {
		return err
	}
	target := schema
	remaining := len(path)
	for _, property := range path {
		remaining--
		if remaining == 0 {
			break
		}
		var ok bool
		target, ok = target.Properties[property]
		if !ok {
			return fmt.Errorf("schema property %q not found", property)
		}
	}
	if _, ok := target.Properties[lastProperty]; !ok {
		return fmt.Errorf("schema property %q not found", lastProperty)
	}
	target.Properties[lastProperty] = replacement
	return nil
}

func replaceMapValueSchema(schema *jsonschema.Schema, path []string, replacement *jsonschema.Schema) error {
	lastProperty, err := lastSchemaPathProperty(path)
	if err != nil {
		return err
	}
	target := schema
	for _, property := range path {
		var ok bool
		target, ok = target.Properties[property]
		if !ok {
			return fmt.Errorf("schema property %q not found", property)
		}
	}
	if target.AdditionalProperties == nil {
		return fmt.Errorf("schema property %q is not a map", lastProperty)
	}
	target.AdditionalProperties = replacement
	return nil
}

func lastSchemaPathProperty(path []string) (string, error) {
	var last string
	ok := false
	for _, property := range path {
		last = property
		ok = true
	}
	if !ok {
		return "", errors.New("schema property path must not be empty")
	}
	return last, nil
}

func generateSchemaWithDefaults[T any](defaults map[string]any) (*jsonschema.Schema, error) {
	schema, err := GenerateSchema[T]()
	if err != nil {
		return nil, err
	}

	for propertyName, value := range defaults {
		if err := AddSchemaDefault(schema, propertyName, value); err != nil {
			mcpSchemaLog.Printf("Failed to add default for %s: %v", propertyName, err)
		}
	}

	return schema, nil
}

// AddSchemaDefault adds a default value to a property in a JSON schema.
// This is useful for elicitation defaults (SEP-1024) that improve UX by
// suggesting sensible starting values to MCP clients.
//
// The value must be JSON-marshallable and appropriate for the property type.
//
// Example:
//
//	schema, err := GenerateSchema[MyArgs]()
//	AddSchemaDefault(schema, "count", 100)          // number default
//	AddSchemaDefault(schema, "enabled", true)       // boolean default
//	AddSchemaDefault(schema, "name", "default")     // string default
func AddSchemaDefault(schema *jsonschema.Schema, propertyName string, value any) error {
	if schema == nil || schema.Properties == nil {
		// Defaults are meaningful only for object schemas with generated properties.
		return nil
	}

	prop, ok := schema.Properties[propertyName]
	if !ok {
		return fmt.Errorf("schema property %q not found", propertyName)
	}

	// Marshal the value to JSON
	defaultBytes, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to marshal default value for %s: %w", propertyName, err)
	}

	mcpSchemaLog.Printf("Setting default value for schema property: %s", propertyName)
	prop.Default = json.RawMessage(defaultBytes)
	return nil
}
