//go:build !integration

package cli

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/uasdtw"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJSONSchemaCommand(t *testing.T) {
	t.Parallel()

	emptyDTW, err := uasdtw.Compare(t.Context(), nil, nil, "full", uasdtw.Options{})
	require.NoError(t, err)

	tests := []struct {
		name        string
		schemaName  string
		oneOfCount  int
		validOutput []any
	}{
		{
			name:       "audit",
			schemaName: "audit",
			oneOfCount: 6,
			validOutput: []any{
				AuditData{
					Overview:           OverviewData{},
					Metrics:            MetricsData{},
					DownloadedFiles:    []FileInfo{},
					FirewallTokenUsage: &TokenUsageSummary{AICFound: true, ByModel: map[string]*ModelTokenUsage{}},
					KeyFindings: []AuditFinding{{
						Code:        AuditFindingModelUnavailable,
						Title:       "Model unavailable",
						PlaybookURL: auditFindingPlaybookURL(AuditFindingModelUnavailable),
					}},
					MCPServerHealth: &MCPServerHealth{
						Servers: []MCPServerHealthDetail{{
							MCPServerStatsBase: MCPServerStatsBase{
								ServerName:    "github",
								ToolCallCount: 3,
								ErrorCount:    1,
							},
							RequestCount: 3,
						}},
					},
				},
				incompleteAuditOutputSchema{
					Partial: true, Complete: false, Error: "audit timed out",
					Stage: "job_logs", Overview: OverviewData{}, Suggestions: []string{"retry"},
				},
				incompleteAuditOutputSchema{
					Partial: true, Complete: false, Error: "audit timed out",
					Stage: "job_logs", Overview: OverviewData{}, Suggestions: []string{"retry"},
					DependencyEvidence: func() *[]AuditDependencyObservation {
						var evidence []AuditDependencyObservation
						return &evidence
					}(),
				},
				incompleteAuditOutputSchema{
					Partial: true, Complete: false, Error: "audit timed out",
					Stage: "job_logs", Overview: OverviewData{}, Suggestions: []string{"retry"},
					DependencyEvidence: func() *[]AuditDependencyObservation {
						evidence := []AuditDependencyObservation{}
						return &evidence
					}(),
				},
				incompleteAuditOutputSchema{
					Partial: true, Complete: false, Error: "audit timed out",
					Stage: "analysis", Overview: OverviewData{}, Suggestions: []string{"retry"},
					Jobs:         []JobData{{Name: "build"}},
					MissingTools: []MissingToolReport{{Tool: "tool", Reason: "not installed"}},
					MissingData:  []MissingDataReport{{DataType: "logs", Reason: "unavailable"}},
					MCPFailures:  []MCPFailureReport{{ServerName: "server", Status: "failed"}},
				},
				incompleteAuditOutputSchema{
					Partial: true, Complete: false, Error: "audit timed out",
					Stage: "job_logs", Overview: OverviewData{}, Suggestions: []string{"retry"},
					DependencyEvidence: func() *[]AuditDependencyObservation {
						evidence := []AuditDependencyObservation{{
							RunID: 42, Attempt: 3, JobID: 11,
							UnsupportedTool: workflow.RuntimeDiagnosticToolUV,
						}}
						return &evidence
					}(),
				},
				auditJobEvidencePayload{
					DependencyEvidence: []AuditDependencyObservation{{
						RunID: 42, Attempt: 3, JobID: 11,
						UnsupportedTool: workflow.RuntimeDiagnosticToolNPM,
					}},
				},
				auditJobEvidencePayload{},
				AuditDiff{Run1ID: 1, Run2ID: 2, DTW: &emptyDTW},
				[]AuditDiff{{Run1ID: 1, Run2ID: 2, DTW: &emptyDTW}},
				GroupedAuditReport{
					RunsAnalyzed: 1,
					Entries: []GroupedAuditEntry{{
						RunID:       42,
						Code:        AuditFindingWorkflowFailed,
						Occurrences: 2,
						RepresentativeEntry: AuditFinding{
							Code:        AuditFindingWorkflowFailed,
							Title:       "Workflow failed",
							PlaybookURL: auditFindingPlaybookURL(AuditFindingWorkflowFailed),
						},
					}},
				},
			},
		},
		{
			name:       "logs",
			schemaName: "logs",
			oneOfCount: 2,
			validOutput: []any{
				LogsData{
					Summary: LogsSummary{AICCoverage: logsAICPartial},
					Runs: []RunData{
						{RunID: 1, AICCoverage: logsAICAvailable, TokenUsageSummary: &TokenUsageSummary{AICFound: true, ByModel: map[string]*ModelTokenUsage{}}},
						{RunID: 2, AICCoverage: logsAICUnavailable},
					},
					ToolUsage: []ToolUsageSummary{{
						ToolUsageStatsBase: ToolUsageStatsBase{
							ToolName:  "github_get_issue",
							CallCount: 3,
						},
						Runs: 1,
					}},
					MCPFailures: []MCPFailureSummary{{
						ServerName: "github",
						AggregatedSummaryBase: AggregatedSummaryBase{
							Count:     1,
							Workflows: []string{"example"},
							RunIDs:    []int64{1},
						},
					}},
					AccessLog: &AccessLogSummary{
						ByWorkflow: map[string]*DomainAnalysis{
							"example": {
								AnalysisBase: AnalysisBase{
									TotalRequests:   3,
									AllowedRequests: 2,
									BlockedRequests: 1,
								},
							},
						},
					},
				},
				CrossRunAuditReport{
					MCPHealth: []MCPServerCrossRunHealth{{
						MCPServerStatsBase: MCPServerStatsBase{
							ServerName:    "github",
							ToolCallCount: 3,
							ErrorCount:    1,
						},
						RunsConnected: 1,
						TotalRuns:     1,
					}},
				},
			},
		},
		{
			name:       "logs-jsonl",
			schemaName: "logs-jsonl",
			oneOfCount: 4,
			validOutput: []any{
				cachedLogsJSONLRunItemSchema{
					SchemaVersion: cachedLogsJSONLSchemaVersion,
					Kind:          cachedLogsJSONLKindRun,
					Run: cachedLogsJSONLRunData{
						RunData: RunData{RunID: 42, AICCoverage: logsAICAvailable, TokenUsageSummary: &TokenUsageSummary{AICFound: true, ByModel: map[string]*ModelTokenUsage{}}},
						Audit: &AuditData{
							FirewallTokenUsage: &TokenUsageSummary{AICFound: true, ByModel: map[string]*ModelTokenUsage{}},
							KeyFindings: []AuditFinding{{
								Code:        AuditFindingModelAvailabilityUnknown,
								Title:       "Model availability unknown",
								PlaybookURL: auditFindingPlaybookURL(AuditFindingModelAvailabilityUnknown),
							}},
							MCPServerHealth: &MCPServerHealth{
								Servers: []MCPServerHealthDetail{{
									MCPServerStatsBase: MCPServerStatsBase{
										ServerName:    "github",
										ToolCallCount: 3,
										ErrorCount:    1,
									},
									RequestCount: 3,
								}},
							},
						},
					},
				},
				map[string]any{
					"schema_version": cachedLogsJSONLSchemaVersion,
					"kind":           cachedLogsJSONLKindWorkflowRuns,
					"request": cachedWorkflowRunsRequest{
						Host:       "github.com",
						Repository: "github/gh-aw",
						Args:       []string{"run", "list"},
					},
					"payload": []any{map[string]any{
						"databaseId": 42, "number": 7,
						"url":    "https://github.com/github/gh-aw/actions/runs/42",
						"status": "completed", "conclusion": "success", "workflowName": "Daily report",
						"createdAt": "2026-09-01T10:00:00Z", "startedAt": "2026-09-01T10:00:01Z",
						"updatedAt": "2026-09-01T10:02:00Z", "event": "schedule", "headBranch": "main",
						"headSha": "abc123", "displayTitle": "Daily report", "attempt": 1,
						"futureField": map[string]any{"nested": true},
					}},
				},
				cachedLogsJSONLRateLimitItemSchema{
					SchemaVersion: cachedLogsJSONLSchemaVersion,
					Kind:          cachedLogsJSONLKindRateLimit,
					RateLimit: GitHubAPIRateLimitReport{
						Host:  "github.com",
						Start: &GitHubAPIRateLimitState{Limit: 5000, Remaining: 4999},
					},
				},
				cachedLogsJSONLSafeOutputItemSchema{
					SchemaVersion: cachedLogsJSONLSchemaVersion,
					Kind:          cachedLogsJSONLKindSafeOutput,
					SafeOutput: cachedLogsJSONLSafeOutputRow{
						RunID: 42,
						CreatedItemReport: CreatedItemReport{
							Type:     "create_issue",
							Provider: "github",
							Number:   7,
						},
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			first, stderr, err := executeJSONSchemaCommand(tt.schemaName)
			if err != nil {
				t.Fatalf("json-schema %s failed: %v", tt.schemaName, err)
			}
			if stderr != "" {
				t.Fatalf("json-schema %s wrote to stderr: %q", tt.schemaName, stderr)
			}
			if !json.Valid([]byte(first)) {
				t.Fatalf("json-schema %s returned invalid JSON", tt.schemaName)
			}
			if !strings.HasSuffix(first, "\n") {
				t.Fatalf("json-schema %s output does not end with a newline", tt.schemaName)
			}
			if strings.Contains(first, "\x1b[") {
				t.Fatalf("json-schema %s output contains ANSI escape sequences", tt.schemaName)
			}

			var schema jsonschema.Schema
			if err := json.Unmarshal([]byte(first), &schema); err != nil {
				t.Fatalf("unmarshal %s schema: %v", tt.schemaName, err)
			}
			resolved, err := schema.Resolve(&jsonschema.ResolveOptions{})
			if err != nil {
				t.Fatalf("resolve %s schema: %v", tt.schemaName, err)
			}
			if len(schema.OneOf) != tt.oneOfCount {
				t.Errorf("%s schema has %d output shapes, want %d", tt.schemaName, len(schema.OneOf), tt.oneOfCount)
			}
			for _, output := range tt.validOutput {
				data, err := json.Marshal(output)
				if err != nil {
					t.Fatalf("marshal %T: %v", output, err)
				}
				var value any
				if err := json.Unmarshal(data, &value); err != nil {
					t.Fatalf("unmarshal %T: %v", output, err)
				}
				if err := resolved.Validate(value); err != nil {
					t.Errorf("%s schema does not validate %T output: %v", tt.schemaName, output, err)
				}
			}

			expected, err := GenerateNamedOutputSchema(tt.schemaName)
			if err != nil {
				t.Fatalf("generate expected %s schema: %v", tt.schemaName, err)
			}
			if first != string(expected) {
				t.Errorf("json-schema %s output differs from shared generator", tt.schemaName)
			}

			second, secondStderr, err := executeJSONSchemaCommand(tt.schemaName)
			if err != nil {
				t.Fatalf("second json-schema %s invocation failed: %v", tt.schemaName, err)
			}
			if secondStderr != "" {
				t.Fatalf("second json-schema %s invocation wrote to stderr: %q", tt.schemaName, secondStderr)
			}
			if first != second {
				t.Errorf("json-schema %s output is not deterministic", tt.schemaName)
			}
		})
	}
}

func TestJSONSchemaCommandRejectsInvalidArguments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing", want: "accepts 1 arg(s), received 0"},
		{name: "unknown", args: []string{"unknown"}, want: "unsupported schema: unknown"},
		{name: "extra", args: []string{"audit", "extra-argument"}, want: "accepts 1 arg(s), received 2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := executeJSONSchemaCommand(tt.args...)
			if err == nil {
				t.Fatal("expected json-schema command to fail")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
			if stdout != "" {
				t.Fatalf("failed command wrote partial output to stdout: %q", stdout)
			}
		})
	}
}

func TestJSONSchemaCommandDocumentsUASDTWSchema(t *testing.T) {
	t.Parallel()

	cmd := NewJSONSchemaCommand()
	require.Contains(t, cmd.Long, "uas-dtw")
	require.Contains(t, cmd.Example, "json-schema uas-dtw")
}

func TestJSONSchemaRemovedEpisodeOutcomes(t *testing.T) {
	t.Parallel()
	stdout, _, err := executeJSONSchemaCommand("outcomes-episodes")
	if err == nil || !strings.Contains(err.Error(), "unsupported schema: outcomes-episodes") {
		t.Fatalf("expected removed schema to be unsupported, got %v", err)
	}
	if stdout != "" {
		t.Fatalf("removed schema wrote output: %q", stdout)
	}
}

func TestGeneratedOutputSchemasAreCurrent(t *testing.T) {
	t.Parallel()

	for _, schemaName := range []string{"audit", "uas-dtw", "logs", "logs-jsonl"} {
		t.Run(schemaName, func(t *testing.T) {
			t.Parallel()

			expected, err := GenerateNamedOutputSchema(schemaName)
			if err != nil {
				t.Fatalf("generate %s schema: %v", schemaName, err)
			}
			path := filepath.Join("..", "..", "schemas", schemaName+".schema.json")
			actual, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read generated schema %s: %v", path, err)
			}
			if !bytes.Equal(actual, expected) {
				t.Errorf("%s is stale; run make recompile", path)
			}
		})
	}
}

func TestLogsSchemaAICCoverage(t *testing.T) {
	tests := []struct {
		name       string
		schemaName string
		output     any
		mutate     func(map[string]any, string)
		valid      []string
		invalid    []string
	}{
		{
			name: "summary", schemaName: "logs",
			output: LogsData{Summary: LogsSummary{AICCoverage: logsAICAvailable}},
			mutate: func(v map[string]any, coverage string) { v["summary"].(map[string]any)["aic_coverage"] = coverage },
			valid:  []string{logsAICAvailable, logsAICPartial, logsAICUnavailable}, invalid: []string{"", "unknown"},
		},
		{
			name: "run", schemaName: "logs",
			output: LogsData{Summary: LogsSummary{AICCoverage: logsAICAvailable}, Runs: []RunData{{AICCoverage: logsAICAvailable}}},
			mutate: func(v map[string]any, coverage string) {
				v["runs"].([]any)[0].(map[string]any)["aic_coverage"] = coverage
			},
			valid: []string{logsAICAvailable, logsAICUnavailable}, invalid: []string{"", logsAICPartial},
		},
		{
			name: "cached run", schemaName: "logs-jsonl",
			output: cachedLogsJSONLRunItemSchema{SchemaVersion: cachedLogsJSONLSchemaVersion, Kind: cachedLogsJSONLKindRun, Run: cachedLogsJSONLRunData{RunData: RunData{AICCoverage: logsAICAvailable}}},
			mutate: func(v map[string]any, coverage string) { v["run"].(map[string]any)["aic_coverage"] = coverage },
			valid:  []string{logsAICAvailable, logsAICUnavailable}, invalid: []string{"", logsAICPartial},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := GenerateNamedOutputSchema(tt.schemaName)
			require.NoError(t, err, "generate %s schema", tt.schemaName)
			var schema jsonschema.Schema
			require.NoError(t, json.Unmarshal(data, &schema), "unmarshal %s schema", tt.schemaName)
			resolved, err := schema.Resolve(nil)
			require.NoError(t, err, "resolve %s schema", tt.schemaName)
			data, err = json.Marshal(tt.output)
			require.NoError(t, err, "marshal %s output", tt.schemaName)
			var value map[string]any
			require.NoError(t, json.Unmarshal(data, &value), "unmarshal %s output", tt.schemaName)
			for _, coverage := range tt.valid {
				tt.mutate(value, coverage)
				require.NoError(t, resolved.Validate(value), "valid coverage %q should be accepted", coverage)
			}
			for _, coverage := range tt.invalid {
				tt.mutate(value, coverage)
				assert.Error(t, resolved.Validate(value), "invalid coverage %q should be rejected", coverage)
			}
		})
	}
}

func TestLogsSchemaAICNullable(t *testing.T) {
	tests := []struct {
		name       string
		schemaName string
		output     any
		target     func(map[string]any) map[string]any
		field      string
	}{
		{"summary", "logs", LogsData{Summary: LogsSummary{AICCoverage: logsAICUnavailable}}, func(v map[string]any) map[string]any { return v["summary"].(map[string]any) }, "total_aic"},
		{"run", "logs", LogsData{Summary: LogsSummary{AICCoverage: logsAICUnavailable}, Runs: []RunData{{AICCoverage: logsAICUnavailable}}}, func(v map[string]any) map[string]any { return v["runs"].([]any)[0].(map[string]any) }, "aic"},
		{"cached run", "logs-jsonl", cachedLogsJSONLRunItemSchema{SchemaVersion: cachedLogsJSONLSchemaVersion, Kind: cachedLogsJSONLKindRun, Run: cachedLogsJSONLRunData{RunData: RunData{AICCoverage: logsAICUnavailable}}}, func(v map[string]any) map[string]any { return v["run"].(map[string]any) }, "aic"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := GenerateNamedOutputSchema(tt.schemaName)
			require.NoError(t, err)
			var schema jsonschema.Schema
			require.NoError(t, json.Unmarshal(data, &schema))
			resolved, err := schema.Resolve(nil)
			require.NoError(t, err)
			data, err = json.Marshal(tt.output)
			require.NoError(t, err)
			var value map[string]any
			require.NoError(t, json.Unmarshal(data, &value))
			for _, cost := range []any{nil, float64(0), float64(1.5)} {
				tt.target(value)[tt.field] = cost
				require.NoError(t, resolved.Validate(value))
			}
			tt.target(value)[tt.field] = "unknown"
			require.Error(t, resolved.Validate(value))
		})
	}
}

func TestGeneratedOutputSchemasPairSteeringTriggerAndThreshold(t *testing.T) {
	t.Parallel()

	threshold := 80
	placeholder := []SteeringDelivery{{Type: "ai_credit", Trigger: steeringTriggerThreshold, Threshold: &threshold, First: true}}
	outputs := map[string]any{
		"audit": AuditData{Overview: OverviewData{}, Metrics: MetricsData{}, DownloadedFiles: []FileInfo{}, SteeringDeliveries: placeholder},
		"logs":  LogsData{Summary: LogsSummary{AICCoverage: logsAICAvailable}, Runs: []RunData{{RunID: 42, AICCoverage: logsAICAvailable, SteeringDeliveries: placeholder}}},
		"logs-jsonl": cachedLogsJSONLRunItemSchema{
			SchemaVersion: cachedLogsJSONLSchemaVersion,
			Kind:          cachedLogsJSONLKindRun,
			Run: cachedLogsJSONLRunData{
				RunData: RunData{RunID: 42, AICCoverage: logsAICAvailable, SteeringDeliveries: placeholder},
				Audit:   &AuditData{SteeringDeliveries: placeholder},
			},
		},
	}
	deliveries := []struct {
		name      string
		trigger   string
		threshold any
		fields    map[string]any
		valid     bool
	}{
		{name: "threshold with percentage", trigger: "threshold", threshold: 95, valid: true},
		{name: "little_left with null", trigger: "little_left", threshold: nil, valid: true},
		{name: "threshold with null", trigger: "threshold", threshold: nil},
		{name: "threshold with unknown percentage", trigger: "threshold", threshold: 85},
		{name: "little_left with percentage", trigger: "little_left", threshold: 80},
		{name: "unknown type", trigger: "threshold", threshold: 95, fields: map[string]any{"type": "token"}},
		{name: "malformed conversation", trigger: "threshold", threshold: 95, fields: map[string]any{"conversation": "NOT-A-KEY"}},
		{name: "null conversation", trigger: "threshold", threshold: 95, fields: map[string]any{"conversation": nil}, valid: true},
	}

	for schemaName, output := range outputs {
		data, err := GenerateNamedOutputSchema(schemaName)
		if err != nil {
			t.Fatalf("generate %s schema: %v", schemaName, err)
		}
		var schema jsonschema.Schema
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatalf("unmarshal %s schema: %v", schemaName, err)
		}
		resolved, err := schema.Resolve(&jsonschema.ResolveOptions{})
		if err != nil {
			t.Fatalf("resolve %s schema: %v", schemaName, err)
		}
		encoded, err := json.Marshal(output)
		if err != nil {
			t.Fatalf("marshal %s output: %v", schemaName, err)
		}
		for _, delivery := range deliveries {
			t.Run(schemaName+"/"+delivery.name, func(t *testing.T) {
				var value any
				if err := json.Unmarshal(encoded, &value); err != nil {
					t.Fatalf("unmarshal %s output: %v", schemaName, err)
				}
				candidate := map[string]any{"type": "ai_credit", "trigger": delivery.trigger, "threshold": delivery.threshold, "conversation": "0123456789ab", "first": true}
				maps.Copy(candidate, delivery.fields)
				if replaced := replaceSteeringDeliveries(value, candidate); replaced == 0 {
					t.Fatalf("%s output has no steering_deliveries", schemaName)
				}
				err := resolved.Validate(value)
				if delivery.valid && err != nil {
					t.Errorf("%s schema rejected %s delivery: %v", schemaName, delivery.name, err)
				}
				if !delivery.valid && err == nil {
					t.Errorf("%s schema accepted %s delivery", schemaName, delivery.name)
				}
			})
		}
	}
}

// replaceSteeringDeliveries replaces every steering_deliveries array in value
// with a single candidate delivery and returns the number of arrays replaced.
func replaceSteeringDeliveries(value any, candidate map[string]any) int {
	replaced := 0
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if key == "steering_deliveries" {
				typed[key] = []any{candidate}
				replaced++
				continue
			}
			replaced += replaceSteeringDeliveries(child, candidate)
		}
	case []any:
		for _, child := range typed {
			replaced += replaceSteeringDeliveries(child, candidate)
		}
	}
	return replaced
}

func executeJSONSchemaCommand(args ...string) (stdout string, stderr string, err error) {
	var stdoutBuffer bytes.Buffer
	var stderrBuffer bytes.Buffer
	cmd := newJSONSchemaCommand(&stdoutBuffer)
	cmd.SetErr(&stderrBuffer)
	cmd.SetArgs(args)
	err = cmd.Execute()
	return stdoutBuffer.String(), stderrBuffer.String(), err
}
