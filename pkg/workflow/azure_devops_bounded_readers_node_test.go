//go:build !integration

package workflow

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestAzureBoundedReadersBundledNode(t *testing.T) {
	plan := azureBoundedReaderPlan(t)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	var cases []map[string]any
	for _, fixture := range azureBoundedReaderFixtures(t) {
		result, _, _, err := azureBoundedReaderExecute(t, plan, fixture, fixture.Response)
		require.NoError(t, err)
		var expected any
		require.NoError(t, json.Unmarshal(result.Data, &expected))
		inputs, err := plan.Inputs("mcp", fixture.Operation)
		require.NoError(t, err)
		cases = append(cases, map[string]any{
			"fixture": fixture, "expected": expected, "inputs": inputs,
			"invalid": azureBoundedReaderInvalidResponses(t, fixture), "badArgs": azureBoundedReaderBadArguments(fixture),
		})
	}

	runAzureDevOpsNode(t, nodejstest.Fixture(t, "azure_devops_bounded_readers_node_azure_bounded_readers_bundled_node.cjs"), map[string]any{"plan": encoded, "cases": cases})
}

func TestAzureBoundedReadersExplicitPagination(t *testing.T) {
	plan := azureBoundedReaderPlan(t)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	var cases []azureBoundedReaderFixture
	for _, fixture := range azureBoundedReaderFixtures(t) {
		fixture.Args = maps.Clone(fixture.Args)
		fixture.Query = maps.Clone(fixture.Query)
		switch fixture.Operation {
		case "list-pipeline-definitions", "list-pipeline-runs":
			fixture.Args["continuation-token"] = "explicit-page-2"
			fixture.Query["continuationToken"] = "explicit-page-2"
		case "list-pull-requests":
			fixture.Args["skip"] = 20
			fixture.Query["$skip"] = "20"
		default:
			continue
		}
		_, calls, _, err := azureBoundedReaderExecute(t, plan, fixture, fixture.Response)
		require.NoError(t, err)
		require.Equal(t, 1, calls)
		cases = append(cases, fixture)
	}
	runAzureDevOpsNode(t, nodejstest.Fixture(t, "azure_devops_bounded_readers_node_azure_bounded_readers_explicit_pagination.cjs"), map[string]any{"plan": encoded, "cases": cases})

}
