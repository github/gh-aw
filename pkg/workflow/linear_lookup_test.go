//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

const (
	lookupIssue   = "22222222-2222-4222-8222-222222222222"
	lookupTeam    = "33333333-3333-4333-8333-333333333333"
	lookupProject = "44444444-4444-4444-8444-444444444444"
	lookupOther   = "55555555-5555-4555-8555-555555555555"
)

const linearLookupImport = linearConnectorImport + `      issue-references: [ENG-123]
      team-references: [ENG, Engineering]
`

func lookupIssueEvidence() map[string]any {
	return map[string]any{"data": map[string]any{
		"organization": map[string]any{"id": "11111111-1111-4111-8111-111111111111"},
		"issue": map[string]any{"id": lookupIssue, "identifier": "ENG-123", "title": "A reviewed connector title",
			"team": map[string]any{"id": lookupTeam}, "project": map[string]any{"id": lookupProject}},
	}}
}

func lookupTeamEvidence() map[string]any {
	return map[string]any{"data": map[string]any{
		"organization": map[string]any{"id": "11111111-1111-4111-8111-111111111111"},
		"teams":        map[string]any{"nodes": []any{map[string]any{"id": lookupTeam, "key": "ENG", "name": "Engineering"}}, "pageInfo": map[string]any{"hasNextPage": false}},
	}}
}

func lookupProjectEvidence() map[string]any {
	return map[string]any{"data": map[string]any{
		"organization": map[string]any{"id": "11111111-1111-4111-8111-111111111111"},
		"projects":     map[string]any{"nodes": []any{map[string]any{"id": lookupProject, "slugId": "abcdef123456"}}, "pageInfo": map[string]any{"hasNextPage": false}},
	}}
}

func lookupScopeEvidence() map[string]any {
	return map[string]any{"data": map[string]any{
		"organization": map[string]any{"id": "11111111-1111-4111-8111-111111111111"},
		"team":         map[string]any{"id": lookupTeam},
		"project": map[string]any{"id": lookupProject, "teams": map[string]any{
			"nodes": []any{map[string]any{"id": lookupTeam}}, "pageInfo": map[string]any{"hasNextPage": false}}},
	}}
}

func lookupEffectEvidence(operation string) map[string]any {
	if operation == "add-comment" {
		return map[string]any{"data": map[string]any{"commentCreate": map[string]any{
			"success": true, "comment": map[string]any{"id": "comment-id", "issue": map[string]any{"id": lookupIssue}},
		}}}
	}
	field := "issueUpdate"
	if operation == "create-issue" {
		field = "issueCreate"
	}
	return map[string]any{"data": map[string]any{field: map[string]any{
		"success": true, "issue": map[string]any{"id": lookupIssue, "identifier": "ENG-123",
			"team": map[string]any{"id": lookupTeam}, "project": map[string]any{"id": lookupProject}},
	}}}
}

type lookupExchange struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type lookupHostOutcome struct {
	Error   string           `json:"error"`
	Calls   []lookupExchange `json:"calls"`
	Secrets []string         `json:"secrets"`
	Data    map[string]any   `json:"data"`
}

func runGoLinearLookup(t *testing.T, plan *connectors.Plan, capability, operation string, args map[string]any, responses []any, status int) lookupHostOutcome {
	t.Helper()
	outcome := lookupHostOutcome{Calls: []lookupExchange{}, Secrets: []string{}}
	phase := "safe-output"
	if capability == "mcp" {
		phase = "agent"
	}
	runtime := connectors.Runtime{Phase: phase, AllowWrites: phase == "safe-output", AllowedOrigins: plan.Origins(),
		ResolveSecret: func(_ context.Context, actualPhase, name string) (string, error) {
			require.Equal(t, phase, actualPhase)
			outcome.Secrets = append(outcome.Secrets, name)
			return "fixture-key", nil
		},
		Client: &http.Client{Transport: connectorSmokeTransport(func(request *http.Request) (*http.Response, error) {
			require.Equal(t, "https://api.linear.app/graphql", request.URL.String())
			require.Equal(t, "fixture-key", request.Header.Get("Authorization"))
			var exchange lookupExchange
			require.NoError(t, json.NewDecoder(request.Body).Decode(&exchange))
			index := len(outcome.Calls)
			outcome.Calls = append(outcome.Calls, exchange)
			if status == -1 {
				return nil, errors.New("uncertain transport failure")
			}
			require.Less(t, index, len(responses), "no undeclared requests or retries")
			data, err := json.Marshal(responses[index])
			require.NoError(t, err)
			if raw, ok := responses[index].(string); ok {
				data = []byte(raw)
			}
			return &http.Response{StatusCode: status, Header: http.Header{}, Request: request, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
		})},
	}
	result, err := plan.Execute(t.Context(), runtime, capability, operation, args)
	if err != nil {
		outcome.Error = err.Error()
	} else {
		require.NoError(t, json.Unmarshal(result.Data, &outcome.Data))
	}
	return outcome
}

func runNodeLinearLookup(t *testing.T, plan *connectors.Plan, capability, operation string, args map[string]any, responses []any, status int) lookupHostOutcome {
	t.Helper()
	encoded, err := plan.Encode()
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]any{"plan": encoded, "capability": capability, "operation": operation, "args": args, "responses": responses, "status": status})
	require.NoError(t, err)
	runtimePath, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "linear_lookup_run_node_linear_lookup.cjs"), runtimePath)
	command.Env = []string{}
	command.Stdin = strings.NewReader(string(payload))
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var outcome lookupHostOutcome
	require.NoError(t, json.Unmarshal(output, &outcome), "%s", output)
	return outcome
}

func TestLinearTeamIssueReadersFrozenHosts(t *testing.T) {
	const org = "11111111-1111-4111-8111-111111111111"
	imports := strings.Replace(linearConnectorImport, "      issues: ["+lookupIssue+"]\n", "      issues: ["+lookupIssue+", "+lookupOther+", \"ENG-123\"]\n", 1)
	imports = strings.Replace(imports, "      teams: ["+lookupTeam+"]", "      teams: ["+lookupTeam+", "+lookupOther+"]", 1)
	imports = strings.Replace(imports, "      organizations: ["+org+"]", "      organizations: ["+org+", "+lookupOther+"]", 1)
	for _, operation := range []string{"get-team-issue", "list-team-issue-comments"} {
		t.Run(operation, func(t *testing.T) {
			selection := "tools:\n  linear: [" + operation + "]\n"
			compiler, data, path, err := parseLinearConnectorWorkflow(t, imports, selection)
			require.NoError(t, err)
			_, err = compiler.CompileToYAML(data, path)
			require.NoError(t, err)
			for _, grant := range []string{
				"      issues: [" + lookupIssue + ", " + lookupOther + ", \"ENG-123\"]\n",
				"      organizations: [" + org + ", " + lookupOther + "]\n",
				"      teams: [" + lookupTeam + ", " + lookupOther + "]\n",
			} {
				missing := strings.Replace(imports, grant, "", 1)
				_, _, _, err := parseLinearConnectorWorkflow(t, missing, selection)
				require.ErrorContains(t, err, "allowlist")
			}
			plan := data.Connectors.Resolved["linear"].Agent
			for _, scenario := range []string{"key", "uuid", "wrong-key", "wrong-uuid", "other-granted-team", "other-granted-organization", "missing-team", "missing-identifier", "invalid-identifier-type", "graphql-errors", "invalid-key", "ungranted-team"} {
				t.Run(scenario, func(t *testing.T) {
					args := map[string]any{"issue-id": "ENG-123", "team-id": lookupTeam, "organization-id": org}
					if operation == "list-team-issue-comments" {
						args["first"] = 25
					}
					issue := map[string]any{"id": lookupIssue, "identifier": "ENG-123", "title": "Issue", "team": map[string]any{"id": lookupTeam, "organization": map[string]any{"id": org}},
						"comments": map[string]any{"nodes": []any{map[string]any{"id": "comment", "body": "text", "url": "https://linear.app/comment"}}, "pageInfo": map[string]any{"hasNextPage": false}}}
					response := map[string]any{"data": map[string]any{"issue": issue}}
					success, calls := false, 1
					switch scenario {
					case "key":
						success = true
					case "uuid":
						args["issue-id"], success = lookupIssue, true
					case "wrong-key":
						issue["identifier"] = "ENG-999"
					case "wrong-uuid":
						args["issue-id"] = lookupOther
					case "other-granted-team":
						issue["team"].(map[string]any)["id"] = lookupOther
					case "other-granted-organization":
						issue["team"].(map[string]any)["organization"] = map[string]any{"id": lookupOther}
					case "missing-team":
						delete(issue, "team")
					case "missing-identifier":
						delete(issue, "identifier")
					case "invalid-identifier-type":
						issue["identifier"] = 123
					case "graphql-errors":
						response["errors"] = []any{map[string]any{"message": "partial response"}}
					case "invalid-key":
						args["issue-id"], calls = "eng-123", 0
					case "ungranted-team":
						args["team-id"], calls = "66666666-6666-4666-8666-666666666666", 0
					}
					goOutcome := runGoLinearLookup(t, plan, "mcp", operation, args, []any{response}, 200)
					nodeOutcome := runNodeLinearLookup(t, plan, "mcp", operation, args, []any{response}, 200)
					require.Equal(t, success, goOutcome.Error == "", goOutcome.Error)
					require.Equal(t, success, nodeOutcome.Error == "", nodeOutcome.Error)
					require.Len(t, goOutcome.Calls, calls)
					require.Equal(t, goOutcome.Calls, nodeOutcome.Calls)
					require.Equal(t, goOutcome.Secrets, nodeOutcome.Secrets)
					require.Equal(t, goOutcome.Data, nodeOutcome.Data)
					if success {
						if operation == "get-team-issue" {
							require.Equal(t, map[string]any{"issue": issue}, goOutcome.Data)
						} else {
							require.Equal(t, map[string]any{"comments": issue["comments"]}, goOutcome.Data)
						}
					} else {
						require.Empty(t, goOutcome.Data)
					}
					if calls == 0 {
						require.Empty(t, goOutcome.Secrets)
					}
				})
			}
		})
	}
}

func TestLinearAutomaticLookupFrozenHosts(t *testing.T) {
	for _, scenario := range []string{
		"comment", "update", "read", "create-key", "create-name", "create-team-only", "create-project-only", "direct",
		"ungranted-alias", "ungranted-uuid", "missing-boundary", "wrong-identifier", "wrong-organization", "unapproved-result",
		"null-project", "ambiguous-team", "paginated-team", "empty-team", "wrong-team-name", "wrong-project-slug",
		"ambiguous-project", "paginated-project", "wrong-membership", "wrong-project-identity", "paginated-membership", "oversized-membership",
		"wrong-final-issue", "wrong-final-project", "graphql-errors", "malformed-response", "oversized-response", "authorization", "redirect", "transport",
	} {
		t.Run(scenario, func(t *testing.T) {
			imports, capability, operation := linearLookupImport, "safe-output", "add-comment"
			args := map[string]any{"issue-id": "ENG-123", "body": "Untrusted prose $(not-code)"}
			responses := []any{lookupIssueEvidence(), lookupEffectEvidence(operation)}
			status, expectedCalls, success := 200, 1, false
			switch scenario {
			case "comment", "update", "read":
				success, expectedCalls = true, 2
				if scenario == "update" {
					operation, args["title"] = "update-issue", "A reviewed connector title"
					responses[1] = lookupEffectEvidence(operation)
				}
				if scenario == "read" {
					capability, operation = "mcp", "get-issue"
					delete(args, "body")
					responses[1] = lookupIssueEvidence()
				}
			case "direct":
				args["issue-id"], responses = lookupIssue, []any{lookupEffectEvidence(operation)}
				imports = strings.ReplaceAll(imports, "      issue-references: [ENG-123]\n", "")
				success = true
			case "ungranted-alias":
				args["issue-id"], expectedCalls = "ENG-999", 0
			case "ungranted-uuid":
				args["issue-id"], expectedCalls = lookupOther, 0
			case "missing-boundary":
				imports = strings.Replace(imports, "      projects: ["+lookupProject+"]\n", "", 1)
				expectedCalls = 0
			case "wrong-identifier":
				responses[0].(map[string]any)["data"].(map[string]any)["issue"].(map[string]any)["identifier"] = "ENG-999"
			case "wrong-organization":
				responses[0].(map[string]any)["data"].(map[string]any)["organization"] = map[string]any{"id": lookupOther}
			case "unapproved-result":
				responses[0].(map[string]any)["data"].(map[string]any)["issue"].(map[string]any)["id"] = lookupOther
			case "null-project":
				responses[0].(map[string]any)["data"].(map[string]any)["issue"].(map[string]any)["project"] = nil
			case "wrong-final-issue":
				imports = strings.Replace(imports, "issues: ["+lookupIssue+"]", "issues: ["+lookupIssue+", "+lookupOther+"]", 1)
				responses[1].(map[string]any)["data"].(map[string]any)["commentCreate"].(map[string]any)["comment"].(map[string]any)["issue"] = map[string]any{"id": lookupOther}
				expectedCalls = 2
			case "graphql-errors":
				responses[0].(map[string]any)["errors"] = []any{map[string]any{"message": "partial failure"}}
			case "malformed-response":
				responses[0] = "{"
			case "oversized-response":
				responses[0] = strings.Repeat("x", 16385)
			case "authorization":
				status = 401
			case "redirect":
				status = 302
			case "transport":
				status = -1
			default:
				operation = "create-issue"
				args = map[string]any{"team-id": "ENG", "project-id": "abcdef123456", "title": "A reviewed connector title", "body": "Untrusted prose $(not-code)"}
				responses = []any{lookupTeamEvidence(), lookupProjectEvidence(), lookupScopeEvidence(), lookupEffectEvidence(operation)}
				team := responses[0].(map[string]any)["data"].(map[string]any)["teams"].(map[string]any)
				project := responses[1].(map[string]any)["data"].(map[string]any)["projects"].(map[string]any)
				scope := responses[2].(map[string]any)["data"].(map[string]any)["project"].(map[string]any)
				switch scenario {
				case "create-key", "create-name", "create-team-only", "create-project-only":
					success, expectedCalls = true, 4
					if scenario == "create-name" {
						args["team-id"] = "Engineering"
					}
					if scenario == "create-team-only" {
						args["project-id"], responses, expectedCalls = lookupProject, []any{responses[0], responses[2], responses[3]}, 3
					}
					if scenario == "create-project-only" {
						args["team-id"], responses, expectedCalls = lookupTeam, responses[1:], 3
					}
				case "ambiguous-team":
					team["nodes"] = append(team["nodes"].([]any), team["nodes"].([]any)[0])
				case "paginated-team":
					team["pageInfo"] = map[string]any{"hasNextPage": true}
				case "empty-team":
					team["nodes"] = []any{}
				case "wrong-team-name":
					team["nodes"].([]any)[0].(map[string]any)["key"] = "OTHER"
				case "wrong-project-slug":
					project["nodes"].([]any)[0].(map[string]any)["slugId"] = "123456abcdef"
					expectedCalls = 2
				case "ambiguous-project":
					project["nodes"] = append(project["nodes"].([]any), project["nodes"].([]any)[0])
					expectedCalls = 2
				case "paginated-project":
					project["pageInfo"] = map[string]any{"hasNextPage": true}
					expectedCalls = 2
				case "wrong-membership":
					scope["teams"].(map[string]any)["nodes"] = []any{map[string]any{"id": lookupOther}}
					expectedCalls = 3
				case "wrong-project-identity":
					scope["id"], expectedCalls = lookupOther, 3
				case "paginated-membership":
					scope["teams"].(map[string]any)["pageInfo"] = map[string]any{"hasNextPage": true}
					expectedCalls = 3
				case "oversized-membership":
					nodes := []any{}
					for range 101 {
						nodes = append(nodes, map[string]any{"id": lookupTeam})
					}
					scope["teams"].(map[string]any)["nodes"], expectedCalls = nodes, 3
				case "wrong-final-project":
					imports = strings.Replace(imports, "projects: ["+lookupProject+"]", "projects: ["+lookupProject+", "+lookupOther+"]", 1)
					responses[3].(map[string]any)["data"].(map[string]any)["issueCreate"].(map[string]any)["issue"].(map[string]any)["project"] = map[string]any{"id": lookupOther}
					expectedCalls = 4
				default:
					t.Fatalf("unhandled scenario %s", scenario)
				}
			}
			selection := "safe-outputs:\n  linear-" + operation + ":\n"
			if capability == "mcp" {
				selection = "tools:\n  linear: [" + operation + "]\n"
			}
			_, data, _, err := parseLinearConnectorWorkflow(t, imports, selection)
			require.NoError(t, err)
			plan := data.Connectors.Resolved["linear"].SafeOutputs
			if capability == "mcp" {
				plan = data.Connectors.Resolved["linear"].Agent
			}
			encoded, err := plan.Encode()
			require.NoError(t, err)
			plan, err = connectors.DecodePlan(encoded)
			require.NoError(t, err)
			goOutcome := runGoLinearLookup(t, plan, capability, operation, args, responses, status)
			nodeOutcome := runNodeLinearLookup(t, plan, capability, operation, args, responses, status)
			require.Equal(t, success, goOutcome.Error == "", goOutcome.Error)
			require.Equal(t, success, nodeOutcome.Error == "", nodeOutcome.Error)
			require.Len(t, goOutcome.Calls, expectedCalls)
			require.Equal(t, goOutcome.Calls, nodeOutcome.Calls)
			require.Equal(t, goOutcome.Secrets, nodeOutcome.Secrets)
			if success {
				final := goOutcome.Calls[len(goOutcome.Calls)-1].Variables
				if operation == "create-issue" {
					require.Equal(t, lookupTeam, final["team"])
					require.Equal(t, lookupProject, final["project"])
				} else {
					require.Equal(t, lookupIssue, final["id"])
				}
			}
		})
	}
}

func TestLinearShorthandStagingAndSchemas(t *testing.T) {
	_, data, _, err := parseLinearConnectorWorkflow(t, linearLookupImport, "tools:\n  linear: [get-issue]\nsafe-outputs:\n  staged: true\n  linear-create-issue:\n  linear-add-comment:\n")
	require.NoError(t, err)
	plan := data.Connectors.Resolved["linear"].SafeOutputs
	for operation, args := range map[string]map[string]any{
		"add-comment":  {"issue-id": "ENG-123", "body": "Body"},
		"create-issue": {"team-id": "Engineering", "project-id": "abcdef123456", "title": "A reviewed connector title", "body": "Body"},
	} {
		intent, err := plan.PrepareSafeOutputIntent(operation, args)
		require.NoError(t, err)
		require.NotEmpty(t, intent.UnresolvedInputs)
		require.Equal(t, args, intent.Arguments, "staging must not claim aliases resolved")
		runtimePath, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
		require.NoError(t, err)
		checkLinearBundledIntent(t, runtimePath, plan, operation, args)
		schema, err := plan.InputSchema("safe-output", operation)
		require.NoError(t, err)
		properties := schema["properties"].(map[string]any)
		for _, input := range intent.UnresolvedInputs {
			pattern := properties[input].(map[string]any)["pattern"].(string)
			require.Contains(t, pattern, "|")
		}
	}
	// No persisted grant expansion: the original plan still rejects another UUID.
	args := map[string]any{"issue-id": lookupOther, "body": "Body"}
	_, err = plan.PrepareSafeOutputIntent("add-comment", args)
	require.Error(t, err)
	original, err := plan.PrepareSafeOutputIntent("add-comment", map[string]any{"issue-id": "ENG-123", "body": "Body"})
	require.NoError(t, err)
	modified := *original
	modified.Arguments = maps.Clone(original.Arguments)
	modified.Arguments["issue-id"] = lookupIssue
	_, err = plan.ExecuteSafeOutput(t.Context(), connectors.Runtime{}, modified)
	require.ErrorContains(t, err, "unresolved inputs")
}

func TestLinearShorthandBundledReadToolSchema(t *testing.T) {
	_, data, _, err := parseLinearConnectorWorkflow(t, linearLookupImport, "tools:\n  linear: [get-issue]\n")
	require.NoError(t, err)
	encoded, err := data.Connectors.Resolved["linear"].Agent.Encode()
	require.NoError(t, err)
	runtimePath, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "linear_lookup_linear_shorthand_bundled_read_tool_schema.cjs"), runtimePath)
	command.Env = []string{}
	command.Stdin = strings.NewReader(encoded)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	var response struct {
		Result struct {
			Tools []struct {
				Name        string         `json:"name"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(output, &response))
	require.Len(t, response.Result.Tools, 1)
	require.Equal(t, "get-issue", response.Result.Tools[0].Name)
	goSchema, err := data.Connectors.Resolved["linear"].Agent.InputSchema("mcp", "get-issue")
	require.NoError(t, err)
	goField := goSchema["properties"].(map[string]any)["issue-id"].(map[string]any)
	nodeField := response.Result.Tools[0].InputSchema["properties"].(map[string]any)["issue-id"].(map[string]any)
	require.Equal(t, goField["pattern"], nodeField["pattern"])
	require.Contains(t, nodeField["pattern"], "|")
}
