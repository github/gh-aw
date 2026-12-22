//go:build !integration

package workflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/maintenance"
)

func TestCollectSideRepoTargets(t *testing.T) {
	tests := []struct {
		name          string
		workflows     []*WorkflowData
		expectedRepos []string
	}{
		{
			name:          "no workflows returns empty",
			workflows:     nil,
			expectedRepos: nil,
		},
		{
			name: "workflow without checkout returns empty",
			workflows: []*WorkflowData{
				{DisplayName: "wf"},
			},
			expectedRepos: nil,
		},
		{
			name: "nil workflow entry is ignored",
			workflows: []*WorkflowData{
				nil,
				{DisplayName: "wf"},
			},
			expectedRepos: nil,
		},
		{
			name: "checkout without current:true is ignored",
			workflows: []*WorkflowData{
				{
					DisplayName: "wf",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "org/repo", Current: false},
					}},
				},
			},
			expectedRepos: nil,
		},
		{
			name: "checkout with current:true and static repo is detected",
			workflows: []*WorkflowData{
				{
					DisplayName: "wf",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "my-org/main-repo", Current: true, GitHubToken: "${{ secrets.GH_AW_MAIN_REPO_TOKEN }}"},
					}},
				},
			},
			expectedRepos: []string{"my-org/main-repo"},
		},
		{
			name: "expression-based repository is skipped",
			workflows: []*WorkflowData{
				{
					DisplayName: "wf",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "${{ inputs.target_repo }}", Current: true},
					}},
				},
			},
			expectedRepos: nil,
		},
		{
			name: "empty repository is skipped",
			workflows: []*WorkflowData{
				{
					DisplayName: "wf",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "", Current: true},
					}},
				},
			},
			expectedRepos: nil,
		},
		{
			name: "duplicate repos across workflows are deduplicated",
			workflows: []*WorkflowData{
				{
					DisplayName: "wf1",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "my-org/main-repo", Current: true},
					}},
				},
				{
					DisplayName: "wf2",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "my-org/main-repo", Current: true},
					}},
				},
			},
			expectedRepos: []string{"my-org/main-repo"},
		},
		{
			name: "multiple distinct repos are all detected",
			workflows: []*WorkflowData{
				{
					DisplayName: "wf1",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "org/repo-a", Current: true},
					}},
				},
				{
					DisplayName: "wf2",
					Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
						{Repository: "org/repo-b", Current: true},
					}},
				},
			},
			expectedRepos: []string{"org/repo-a", "org/repo-b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			targets := maintenance.CollectSideRepoTargets(summarizeMaintenance(tt.workflows))

			var got []string
			for _, tgt := range targets {
				got = append(got, tgt.Repository)
			}

			if len(got) != len(tt.expectedRepos) {
				t.Errorf("expected %d targets, got %d: %v", len(tt.expectedRepos), len(got), got)
				return
			}
			// Use a set-based comparison so the test is not sensitive to ordering.
			gotSet := make(map[string]struct{}, len(got))
			for _, r := range got {
				gotSet[r] = struct{}{}
			}
			for _, repo := range tt.expectedRepos {
				if _, ok := gotSet[repo]; !ok {
					t.Errorf("expected target %q not found in results %v", repo, got)
				}
			}
		})
	}

	t.Run("non-empty token is preferred when same repo appears multiple times", func(t *testing.T) {
		workflows := []*WorkflowData{
			{
				DisplayName: "wf1",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					// First appearance has no token.
					{Repository: "my-org/shared-repo", Current: true, GitHubToken: ""},
				}},
			},
			{
				DisplayName: "wf2",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					// Second appearance provides a token — should win.
					{Repository: "my-org/shared-repo", Current: true, GitHubToken: "${{ secrets.SHARED_TOKEN }}"},
				}},
			},
		}

		targets := maintenance.CollectSideRepoTargets(summarizeMaintenance(workflows))
		if len(targets) != 1 {
			t.Fatalf("expected 1 target, got %d", len(targets))
		}
		if targets[0].GitHubToken != "${{ secrets.SHARED_TOKEN }}" {
			t.Errorf("expected non-empty token to win, got %q", targets[0].GitHubToken)
		}
	})

	t.Run("github-app config is collected from checkout", func(t *testing.T) {
		app := &GitHubAppConfig{
			AppID:        "${{ secrets.APP_ID }}",
			PrivateKey:   "${{ secrets.APP_PRIVATE_KEY }}",
			Owner:        "my-org",
			Repositories: []string{"target-repo"},
		}
		workflows := []*WorkflowData{
			{
				DisplayName: "wf",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{Repository: "my-org/target-repo", Current: true, GitHubApp: app},
				}},
			},
		}

		targets := maintenance.CollectSideRepoTargets(summarizeMaintenance(workflows))
		if len(targets) != 1 {
			t.Fatalf("expected 1 target, got %d", len(targets))
		}
		if targets[0].GitHubToken != "" {
			t.Errorf("expected empty GitHubToken when github-app is used, got %q", targets[0].GitHubToken)
		}
		if targets[0].GitHubApp == nil {
			t.Fatal("expected GitHubApp to be set on target")
		}
		if targets[0].GitHubApp.AppID != "${{ secrets.APP_ID }}" {
			t.Errorf("expected AppID %q, got %q", "${{ secrets.APP_ID }}", targets[0].GitHubApp.AppID)
		}
	})

	t.Run("github-app is preferred over empty auth from earlier occurrence", func(t *testing.T) {
		app := &GitHubAppConfig{
			AppID:      "${{ secrets.APP_ID }}",
			PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			Owner:      "my-org",
		}
		workflows := []*WorkflowData{
			{
				DisplayName: "wf1",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					// First appearance has no auth.
					{Repository: "my-org/shared-repo", Current: true},
				}},
			},
			{
				DisplayName: "wf2",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					// Second appearance has github-app — should win.
					{Repository: "my-org/shared-repo", Current: true, GitHubApp: app},
				}},
			},
		}

		targets := maintenance.CollectSideRepoTargets(summarizeMaintenance(workflows))
		if len(targets) != 1 {
			t.Fatalf("expected 1 target, got %d", len(targets))
		}
		if targets[0].GitHubApp == nil {
			t.Error("expected GitHubApp to be set after upgrade from later occurrence")
		}
		if targets[0].GitHubToken != "" {
			t.Errorf("expected empty GitHubToken when github-app is used, got %q", targets[0].GitHubToken)
		}
	})

	t.Run("later auth does not override existing auth (first-seen wins)", func(t *testing.T) {
		app := &GitHubAppConfig{
			AppID:      "${{ secrets.APP_ID }}",
			PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			Owner:      "my-org",
		}
		workflows := []*WorkflowData{
			{
				DisplayName: "wf1",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					// First appearance has github-app.
					{Repository: "my-org/shared-repo", Current: true, GitHubApp: app},
				}},
			},
			{
				DisplayName: "wf2",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					// Second appearance has a token — should not override the already-set app.
					{Repository: "my-org/shared-repo", Current: true, GitHubToken: "${{ secrets.TOKEN }}"},
				}},
			},
		}

		targets := maintenance.CollectSideRepoTargets(summarizeMaintenance(workflows))
		if len(targets) != 1 {
			t.Fatalf("expected 1 target, got %d", len(targets))
		}
		// The first-seen github-app should be preserved; the later token should be ignored.
		if targets[0].GitHubApp == nil {
			t.Error("expected GitHubApp to be preserved (first-seen auth wins)")
		}
		if targets[0].GitHubToken != "" {
			t.Errorf("expected GitHubToken to remain empty, got %q", targets[0].GitHubToken)
		}
	})

	t.Run("multiple repos preserve first-seen discovery order", func(t *testing.T) {
		workflows := []*WorkflowData{
			{
				DisplayName: "wf1",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{Repository: "org/first-repo", Current: true},
				}},
			},
			{
				DisplayName: "wf2",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{Repository: "org/second-repo", Current: true},
				}},
			},
			{
				DisplayName: "wf3",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{Repository: "org/third-repo", Current: true},
				}},
			},
		}

		targets := maintenance.CollectSideRepoTargets(summarizeMaintenance(workflows))
		if len(targets) != 3 {
			t.Fatalf("expected 3 targets, got %d", len(targets))
		}
		wantOrder := []string{"org/first-repo", "org/second-repo", "org/third-repo"}
		for i, want := range wantOrder {
			if targets[i].Repository != want {
				t.Errorf("targets[%d] = %q, want %q", i, targets[i].Repository, want)
			}
		}
	})
}

func TestGenerateSideRepoMaintenanceWorkflow(t *testing.T) {
	t.Run("generates file for static side-repo target", func(t *testing.T) {
		tmpDir := t.TempDir()
		workflowDataList := []*WorkflowData{
			{
				DisplayName: "side-repo-workflow",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{
						Repository:  "my-org/target-repo",
						Current:     true,
						GitHubToken: "${{ secrets.GH_AW_TARGET_TOKEN }}",
					},
				}},
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues: &CreateIssuesConfig{
						Expires: 48,
					},
				},
			},
		}

		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
			ActionTag:        "",
			RepoConfig:       nil,
			RepoSlug:         "",
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		// The standard hosting-repo maintenance should be generated (has expires).
		if _, statErr := os.Stat(filepath.Join(tmpDir, "agentics-maintenance.yml")); statErr != nil {
			t.Errorf("Expected standard agentics-maintenance.yml to exist")
		}

		// The side-repo maintenance should also be generated.
		sideFile := filepath.Join(tmpDir, "agentics-maintenance-my-org-target-repo.yml")
		content, err := os.ReadFile(sideFile)
		if err != nil {
			t.Fatalf("Expected side-repo maintenance file %s to exist: %v", sideFile, err)
		}

		contentStr := string(content)
		if !strings.Contains(contentStr, "my-org/target-repo") {
			t.Errorf("Side-repo maintenance should reference target repo, got content length %d", len(contentStr))
		}
		if !strings.Contains(contentStr, "${{ secrets.GH_AW_TARGET_TOKEN }}") {
			t.Errorf("Side-repo maintenance should use custom token, got content length %d", len(contentStr))
		}
		if !strings.Contains(contentStr, "GH_AW_TARGET_REPO_SLUG") {
			t.Errorf("Side-repo maintenance should set GH_AW_TARGET_REPO_SLUG, got content length %d", len(contentStr))
		}
		if !strings.Contains(contentStr, "workflow_call") {
			t.Errorf("Side-repo maintenance should have workflow_call trigger, got content length %d", len(contentStr))
		}
		if !strings.Contains(contentStr, "apply_safe_outputs") {
			t.Errorf("Side-repo maintenance should include apply_safe_outputs job, got content length %d", len(contentStr))
		}
		if !strings.Contains(contentStr, "create_labels") {
			t.Errorf("Side-repo maintenance should include create_labels job, got content length %d", len(contentStr))
		}
		if !strings.Contains(contentStr, "activity_report") {
			t.Errorf("Side-repo maintenance should include activity_report job, got content length %d", len(contentStr))
		}
	})

	t.Run("no side-repo file generated when no current checkout", func(t *testing.T) {
		tmpDir := t.TempDir()
		workflowDataList := []*WorkflowData{
			{
				DisplayName: "normal-workflow",
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues: &CreateIssuesConfig{
						Expires: 48,
					},
				},
			},
		}

		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
			ActionTag:        "",
			RepoConfig:       nil,
			RepoSlug:         "",
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		// Only standard maintenance should exist.
		entries, _ := os.ReadDir(tmpDir)
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "agentics-maintenance-") {
				t.Errorf("Unexpected side-repo maintenance file: %s", entry.Name())
			}
		}
	})

	t.Run("side-repo generated without expires uses safe_outputs, create_labels, and activity_report", func(t *testing.T) {
		tmpDir := t.TempDir()
		workflowDataList := []*WorkflowData{
			{
				// No expires configured — standard maintenance won't be generated.

				DisplayName: "side-repo-no-expires",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{
						Repository: "org/no-expires-repo",
						Current:    true,
					},
				}},
			},
		}

		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
			ActionTag:        "",
			RepoConfig:       nil,
			RepoSlug:         "",
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		// Standard maintenance should NOT be generated (no expires).
		if _, statErr := os.Stat(filepath.Join(tmpDir, "agentics-maintenance.yml")); !os.IsNotExist(statErr) {
			t.Errorf("Standard agentics-maintenance.yml should not exist when no expires")
		}

		// Side-repo maintenance should be generated.
		sideFile := filepath.Join(tmpDir, "agentics-maintenance-org-no-expires-repo.yml")
		content, err := os.ReadFile(sideFile)
		if err != nil {
			t.Fatalf("Expected side-repo maintenance file to exist: %v", err)
		}
		contentStr := string(content)

		// Should use fallback token when none specified.
		if !strings.Contains(contentStr, "GH_AW_GITHUB_TOKEN") {
			t.Errorf("Side-repo maintenance should use fallback token GH_AW_GITHUB_TOKEN, got content length %d", len(contentStr))
		}
		// Should NOT include close-expired jobs (no expires).
		if strings.Contains(contentStr, "close-expired-discussions") || strings.Contains(contentStr, "close-expired-issues") || strings.Contains(contentStr, "close-expired-pull-requests") {
			t.Errorf("Side-repo maintenance should NOT include close-expired jobs when no expires, got content length %d", len(contentStr))
		}
		if !strings.Contains(contentStr, "activity_report") {
			t.Errorf("Side-repo maintenance should include activity_report when no expires, got content length %d", len(contentStr))
		}
	})

	t.Run("expression-based repository does not generate side-repo maintenance", func(t *testing.T) {
		tmpDir := t.TempDir()
		workflowDataList := []*WorkflowData{
			{
				DisplayName: "dynamic-repo-workflow",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{
						Repository: "${{ inputs.target_repo }}",
						Current:    true,
					},
				}},
			},
		}

		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
			ActionTag:        "",
			RepoConfig:       nil,
			RepoSlug:         "",
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		entries, _ := os.ReadDir(tmpDir)
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "agentics-maintenance-") {
				t.Errorf("Unexpected side-repo maintenance file for dynamic repo: %s", entry.Name())
			}
		}
	})

	t.Run("side-repo with expires includes schedule trigger", func(t *testing.T) {
		tmpDir := t.TempDir()
		// Expires: 48 hours = 2 days → maintenance.SideRepoCron("org/expires-repo", 2)
		repoSlug := "org/expires-repo"
		workflowDataList := []*WorkflowData{
			{
				DisplayName: "side-repo-with-expires",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{Repository: repoSlug, Current: true},
				}},
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues: &CreateIssuesConfig{Expires: 48},
				},
			},
		}

		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
			ActionTag:        "",
			RepoConfig:       nil,
			RepoSlug:         "",
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		sideFile := filepath.Join(tmpDir, "agentics-maintenance-org-expires-repo.yml")
		content, err := os.ReadFile(sideFile)
		if err != nil {
			t.Fatalf("Expected side-repo maintenance file to exist: %v", err)
		}
		contentStr := string(content)

		if !strings.Contains(contentStr, "schedule:") {
			t.Errorf("Side-repo maintenance with expires should include a schedule trigger, got content length %d", len(contentStr))
		}
		// 48 hours = 2 days → maintenance.SideRepoCron returns the fuzzy 6-hour cron.
		expectedCron, _ := maintenance.SideRepoCron(repoSlug, 2)
		if !strings.Contains(contentStr, expectedCron) {
			t.Errorf("Side-repo maintenance with 2-day expires should use cron %q, got content:\n%s", expectedCron, contentStr[:min(500, len(contentStr))])
		}
		// Verify the cron is different from the fixed minute used by the main workflow (37).
		// (For this particular slug the minute should not be 37 — but the real assertion is
		// that the expected fuzzy value is present, which we already checked above.)
	})

	t.Run("stale side-repo maintenance workflow is removed on recompile", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Simulate a stale file from a previous run.
		staleName := "agentics-maintenance-old-org-old-repo.yml"
		stalePath := filepath.Join(tmpDir, staleName)
		if err := os.WriteFile(stalePath, []byte("stale"), 0644); err != nil {
			t.Fatalf("Failed to create stale file: %v", err)
		}

		// Current run has a different target repo.
		workflowDataList := []*WorkflowData{
			{
				DisplayName: "new-workflow",
				Checkout: checkout.Resolved{Entries: []*CheckoutConfig{
					{Repository: "new-org/new-repo", Current: true},
				}},
			},
		}

		err := GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
			WorkflowDataList: workflowDataList,
			WorkflowDir:      tmpDir,
			Version:          "v1.0.0",
			ActionMode:       ActionModeDev,
			ActionTag:        "",
			RepoConfig:       nil,
			RepoSlug:         "",
		})
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		// Stale file should have been removed.
		if _, statErr := os.Stat(stalePath); !os.IsNotExist(statErr) {
			t.Errorf("Stale side-repo maintenance file %s should have been removed", staleName)
		}

		// The new file should exist.
		newFile := filepath.Join(tmpDir, "agentics-maintenance-new-org-new-repo.yml")
		if _, statErr := os.Stat(newFile); statErr != nil {
			t.Errorf("New side-repo maintenance file should exist: %v", statErr)
		}
	})
}
