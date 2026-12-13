//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestAzureWorkItemParityBundledNodeEffects(t *testing.T) {
	plan := azureWorkItemParityPlan(t)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	var cases []map[string]any
	for _, test := range []struct {
		operation, input, value, field, patchOp string
	}{
		{"set-work-item-description", "body", "Only the **description** changes.", "System.Description", "add"},
		{"set-work-item-repro-steps", "body", "Only the **repro steps** change.", "Microsoft.VSTS.TCM.ReproSteps", "add"},
		{"set-work-item-state", "state", "Closed", "System.State", "add"},
		{"replace-work-item-tags", "tags", "triaged; backend", "System.Tags", "replace"},
		{"set-work-item-area-path", "area-path", `Approved Project\Backend`, "System.AreaPath", "add"},
		{"set-work-item-iteration-path", "iteration-path", `Approved Project\Sprint 1`, "System.IterationPath", "add"},
		{"create-work-item-with-description", "work-item-type", "User Story", "System.Description", "add"},
		{"create-bug-with-repro-steps", "work-item-type", "Bug", "Microsoft.VSTS.TCM.ReproSteps", "add"},
		{"link-approved-work-items", "link-type", "System.LinkTypes.Hierarchy-Reverse", "", "add"},
	} {
		args := azureDevOpsConsumerArgs()
		args[test.input] = test.value
		if test.input == "work-item-type" {
			delete(args, "work-item")
			args["title"], args["body"] = "Create a carefully scoped Azure work item", "Only this **body** is submitted."
		}
		if test.input == "link-type" {
			args["target-url"] = "https://dev.azure.com/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/workItems/9878"
		}
		intent, err := plan.PrepareSafeOutput(test.operation, args)
		require.NoError(t, err)
		cases = append(cases, map[string]any{
			"operation": test.operation, "input": test.input, "field": test.field,
			"patchOp": test.patchOp, "args": args, "request": intent,
		})
	}
	runAzureDevOpsNode(t, nodejstest.Fixture(t, "azure_devops_work_item_parity_node_azure_work_item_parity_bundled_node_effects.cjs"), map[string]any{"plan": encoded, "cases": cases})
}

func TestAzureWorkItemParityBundledNodeBodyRead(t *testing.T) {
	_, data, _, err := parseAzureWorkItemParity(t, azureWorkItemParityGrants,
		"tools:\n  azure-devops: [get-work-item-description, get-bug-repro-steps]\n")
	require.NoError(t, err)
	encoded, err := data.Connectors.Resolved["azure-devops"].Agent.Encode()
	require.NoError(t, err)
	runAzureDevOpsNode(t, nodejstest.Fixture(t, "azure_devops_work_item_parity_node_azure_work_item_parity_bundled_node_body_read.cjs"), map[string]any{"plan": encoded, "args": azureDevOpsConsumerArgs()})

}
