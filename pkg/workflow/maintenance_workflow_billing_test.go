//go:build !integration

package workflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func TestMaintenanceFromSummary(t *testing.T) {
	dir := t.TempDir()
	skipped, err := generateMaintenanceWorkflow(t.Context(), maintenanceOptions{
		WorkflowDir: dir,
		ActionMode:  ActionModeDev,
		Workflows: []maintenanceInput{
			{DisplayName: "triage", IssueHours: 48, Billing: copilotOrg},
			{DisplayName: "report", Billing: notCopilot},
		},
	})
	if err != nil || skipped {
		t.Fatalf("expected maintenance, skipped=%t err=%v", skipped, err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "agentics-maintenance.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "close-expired-issues:") || !strings.Contains(string(content), `GH_AW_COPILOT_ORG_BILLING: "true"`) {
		t.Error("expected expiration cleanup without a personal Copilot token check")
	}
}

func TestAllCopilotWorkflowsUseOrgBilling(t *testing.T) {
	orgBillingPermission := permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionCopilotRequests: PermissionWrite})

	t.Run("empty list returns false", func(t *testing.T) {
		result := allCopilotWorkflowsUseOrgBilling(summarizeMaintenance([]*WorkflowData{}))
		if result {
			t.Error("Expected false for empty list")
		}
	})

	t.Run("nil entries are skipped", func(t *testing.T) {
		result := allCopilotWorkflowsUseOrgBilling(summarizeMaintenance([]*WorkflowData{nil, nil}))
		if result {
			t.Error("Expected false when all entries are nil")
		}
	})

	t.Run("single copilot workflow with org billing returns true", func(t *testing.T) {
		data := []*WorkflowData{
			{DisplayName: "wf1", Permissions: orgBillingPermission},
		}
		if !allCopilotWorkflowsUseOrgBilling(summarizeMaintenance(data)) {
			t.Error("Expected true when single Copilot workflow has copilot-requests: write")
		}
	})

	t.Run("single copilot workflow without org billing returns false", func(t *testing.T) {
		data := []*WorkflowData{
			{DisplayName: "wf1"},
		}
		if allCopilotWorkflowsUseOrgBilling(summarizeMaintenance(data)) {
			t.Error("Expected false when Copilot workflow lacks copilot-requests: write")
		}
	})

	t.Run("all copilot workflows with org billing returns true", func(t *testing.T) {
		data := []*WorkflowData{
			{DisplayName: "wf1", Permissions: orgBillingPermission},
			{DisplayName: "wf2", Permissions: orgBillingPermission},
		}
		if !allCopilotWorkflowsUseOrgBilling(summarizeMaintenance(data)) {
			t.Error("Expected true when all Copilot workflows have copilot-requests: write")
		}
	})

	t.Run("mixed copilot workflows returns false", func(t *testing.T) {
		data := []*WorkflowData{
			{DisplayName: "wf1", Permissions: orgBillingPermission},
			{DisplayName: "wf2"},
		}
		if allCopilotWorkflowsUseOrgBilling(summarizeMaintenance(data)) {
			t.Error("Expected false when only some Copilot workflows have copilot-requests: write")
		}
	})

	t.Run("non-copilot engines are ignored", func(t *testing.T) {
		data := []*WorkflowData{
			{DisplayName: "wf1", Permissions: orgBillingPermission},
			{DisplayName: "wf2", Engine: &EngineConfig{ID: "openai"}},
		}
		if !allCopilotWorkflowsUseOrgBilling(summarizeMaintenance(data)) {
			t.Error("Expected true when non-Copilot workflows are ignored and all Copilot workflows have org billing")
		}
	})

	t.Run("only non-copilot engines returns false", func(t *testing.T) {
		data := []*WorkflowData{
			{DisplayName: "wf1", Engine: &EngineConfig{ID: "openai"}},
		}
		if allCopilotWorkflowsUseOrgBilling(summarizeMaintenance(data)) {
			t.Error("Expected false when no Copilot workflows found")
		}
	})
}

func TestGenerateMaintenanceWorkflow_CopilotOrgBilling(t *testing.T) {
	orgBillingPermission := permissions.NewFromMap(map[PermissionScope]PermissionLevel{PermissionCopilotRequests: PermissionWrite})
	// SafeOutputs with Expires is required for the maintenance workflow to be generated.
	safeOutputsWithExpires := &SafeOutputsConfig{
		CreateIssues: &CreateIssuesConfig{Expires: 48},
	}

	t.Run("org billing mode sets GH_AW_COPILOT_ORG_BILLING in secret-validation step", func(t *testing.T) {
		tmpDir := t.TempDir()
		workflowDataList := []*WorkflowData{
			{DisplayName: "wf1", Permissions: orgBillingPermission, SafeOutputs: safeOutputsWithExpires},
		}
		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		content, err := os.ReadFile(filepath.Join(tmpDir, "agentics-maintenance.yml"))
		if err != nil {
			t.Fatalf("Expected maintenance workflow to be generated: %v", err)
		}
		if !strings.Contains(string(content), `GH_AW_COPILOT_ORG_BILLING: "true"`) {
			t.Errorf("Expected GH_AW_COPILOT_ORG_BILLING to be set in org billing mode, got:\n%s", string(content))
		}
	})

	t.Run("non-org billing mode does not set GH_AW_COPILOT_ORG_BILLING", func(t *testing.T) {
		tmpDir := t.TempDir()
		workflowDataList := []*WorkflowData{
			{DisplayName: "wf1", SafeOutputs: safeOutputsWithExpires},
		}
		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		content, err := os.ReadFile(filepath.Join(tmpDir, "agentics-maintenance.yml"))
		if err != nil {
			t.Fatalf("Expected maintenance workflow to be generated: %v", err)
		}
		if strings.Contains(string(content), "GH_AW_COPILOT_ORG_BILLING") {
			t.Errorf("Expected GH_AW_COPILOT_ORG_BILLING to be absent in non-org billing mode, got:\n%s", string(content))
		}
	})

	t.Run("mixed billing mode does not set GH_AW_COPILOT_ORG_BILLING", func(t *testing.T) {
		tmpDir := t.TempDir()
		workflowDataList := []*WorkflowData{
			{DisplayName: "wf1", Permissions: orgBillingPermission, SafeOutputs: safeOutputsWithExpires},
			{DisplayName: "wf2", SafeOutputs: safeOutputsWithExpires},
		}
		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		content, err := os.ReadFile(filepath.Join(tmpDir, "agentics-maintenance.yml"))
		if err != nil {
			t.Fatalf("Expected maintenance workflow to be generated: %v", err)
		}
		if strings.Contains(string(content), "GH_AW_COPILOT_ORG_BILLING") {
			t.Errorf("Expected GH_AW_COPILOT_ORG_BILLING to be absent in mixed billing mode, got:\n%s", string(content))
		}
	})
}
