package workflow

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHandlerRegistryDomainComposition(t *testing.T) {
	domains := []struct {
		name     string
		registry map[string]handlerBuilder
		wantKeys []string
	}{
		{name: "workflowHandlerRegistry", registry: workflowHandlerRegistry, wantKeys: []string{"create_security_advisory", "create_code_scanning_alert", "create_check_run", "dispatch_workflow", "dispatch_repository", "call_workflow", "autofix_code_scanning_alert", "upload_code_coverage", "upload_asset", "upload_artifact"}},
		{name: "projectHandlerRegistry", registry: projectHandlerRegistry, wantKeys: []string{"create_project", "update_project", "create_project_status_update"}},
		{name: "assignmentHandlerRegistry", registry: assignmentHandlerRegistry, wantKeys: []string{"create_agent_session"}},
		{name: "commentHandlerRegistry", registry: commentHandlerRegistry, wantKeys: []string{"add_security_advisory_comment"}},
		{name: "releaseHandlerRegistry", registry: releaseHandlerRegistry, wantKeys: []string{"update_release"}},
		{name: "diagnosticHandlerRegistry", registry: diagnosticHandlerRegistry, wantKeys: []string{"report_missing_tool", "report_missing_data", "noop", "report_incomplete", "request_continuation", "create_report_incomplete_issue"}},
	}

	wantAll := make(map[string]struct{})
	for _, handler := range typedSafeOutputHandlers {
		require.NotContains(t, wantAll, handler.ToolName)
		wantAll[handler.ToolName] = struct{}{}
	}
	for _, domain := range domains {
		t.Run(domain.name, func(t *testing.T) {
			gotKeys := sortedHandlerKeys(domain.registry)
			wantKeys := append([]string(nil), domain.wantKeys...)
			sort.Strings(wantKeys)
			if !reflect.DeepEqual(gotKeys, wantKeys) {
				t.Fatalf("keys mismatch: got %v, want %v", gotKeys, wantKeys)
			}
		})
		for _, key := range domain.wantKeys {
			if _, exists := wantAll[key]; exists {
				t.Fatalf("duplicate domain handler key %q", key)
			}
			wantAll[key] = struct{}{}
		}
	}

	if len(handlerRegistry) != len(wantAll) {
		t.Fatalf("handlerRegistry length = %d, want %d", len(handlerRegistry), len(wantAll))
	}
	for key := range wantAll {
		if _, exists := handlerRegistry[key]; !exists {
			t.Fatalf("handlerRegistry missing %q", key)
		}
	}
}

func TestTypedSafeOutputCoverage(t *testing.T) {
	var tools []struct {
		Name string `json:"name"`
	}
	require.NoError(t, decodeSafeOutputsToolsJSON(&tools))
	schemas := map[string]int{}
	for _, tool := range tools {
		schemas[tool.Name]++
	}
	var fields []string
	for _, h := range typedSafeOutputHandlers {
		fields = append(fields, h.StructField)
		field, ok := reflect.TypeFor[SafeOutputsConfig]().FieldByName(h.StructField)
		require.True(t, ok, h.StructField)
		key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		require.Equal(t, key, h.Key)
		require.Equal(t, strings.ReplaceAll(key, "-", "_"), h.ToolName)
		require.Equal(t, 1, schemas[h.ToolName], h.ToolName)

		cfg := NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{key: map[string]any{"max": 3}}})
		parsed := reflect.ValueOf(cfg).Elem().FieldByIndex(field.Index)
		require.False(t, parsed.IsNil(), key)
		require.Same(t, parsed.Elem().FieldByName("BaseSafeOutputConfig").Addr().Interface(), h.typed.base(cfg))
		_, enabled := computeEnabledToolNames(&WorkflowData{SafeOutputs: cfg})[h.ToolName]
		require.Equal(t, key != "merge-pull-request", enabled, key)
		// Default diagnostics would otherwise start the manager on their own.
		only := SafeOutputsConfigFromKeys([]string{key})
		wantManager := true
		switch key {
		case "dismiss-pull-request-review", "add-reviewer", "assign-milestone", "assign-to-user", "unassign-from-user", "replace-label":
			wantManager = false
		}
		require.Equal(t, wantManager, hasHandlerManagerTypes(&WorkflowData{SafeOutputs: only}), key)
		sections := buildSafeOutputsSections(cfg, nil, nil)
		require.NotEmpty(t, sections, key)
		require.Equal(t, enabled, strings.Contains(sections[0].Content, toolWithMaxBudget(h.ToolName, h.typed.base(cfg).Max)), key)
		require.NotNil(t, handlerRegistry[h.ToolName](cfg))
	}
	require.ElementsMatch(t, []string{
		"AddComments", "AddLabels", "AddReviewer", "ApproveWorkflowRun", "AssignMilestone",
		"AssignToAgent", "AssignToUser", "CloseDiscussions", "CloseIssues", "ClosePullRequests",
		"CreateDiscussions", "CreateIssueArtifact", "CreateIssues", "CreatePullRequestReviewComments",
		"CreatePullRequests", "DismissPullRequestReview", "HideComment", "LinkSubIssue",
		"MarkPullRequestAsReadyForReview", "MergePullRequest", "PushToPullRequestBranch",
		"RemoveLabels", "ReplaceLabel", "ReplyToPullRequestReviewComment",
		"ResolvePullRequestReviewThread", "SetIssueField", "SetIssueStatus", "SetIssueType",
		"SubmitPullRequestReview", "UnassignFromUser", "UpdateDiscussions", "UpdateIssues",
		"UpdatePullRequests",
	}, fields)
}

func TestTypedSafeOutputReviewAlias(t *testing.T) {
	cfg := NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"dismiss-review": map[string]any{
			"staged":          true,
			"required-labels": []any{"triaged"},
			"github-app":      map[string]any{"app-id": "123", "private-key": "${{ secrets.REVIEW_KEY }}"},
		},
	}})
	h, ok := getSafeOutputHandlerByKey("dismiss-review")
	require.True(t, ok)
	require.Equal(t, "dismiss-pull-request-review", h.Key)
	perms := computeSafeOutputHandlerPermissions(cfg, h)
	require.NotNil(t, perms)
	require.Equal(t, map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}, perms.permissions)
	runtime := handlerRegistry["dismiss_pull_request_review"](cfg)
	require.Equal(t, "${{ steps.dismiss-pull-request-review-app-token.outputs.token }}", runtime["github-token"])
}

func TestPullRequestRequiredAuthorExpressionsUseJSONTemplating(t *testing.T) {
	const expression = "${{ inputs.required_author }}"
	config := &SafeOutputsConfig{
		PushToPullRequestBranch: &PushToPullRequestBranchConfig{RequiredAuthor: expression},
		UpdatePullRequests:      &UpdatePullRequestsConfig{RequiredAuthor: expression},
	}

	for _, key := range []string{"push_to_pull_request_branch", "update_pull_request"} {
		t.Run(key, func(t *testing.T) {
			handlerConfig := handlerRegistry[key](config)
			value, ok := handlerConfig["required_author"].(templatableJSONExpression)
			if !ok {
				t.Fatalf("required_author has type %T, want templatableJSONExpression", handlerConfig["required_author"])
			}
			if value.expr != "${{ toJSON(inputs.required_author) }}" {
				t.Errorf("required_author expression = %q, want JSON-safe expression", value.expr)
			}
		})
	}
}

func TestPullRequestInitialCommitConfig(t *testing.T) {
	for _, mode := range []string{"", "graphql", "rest"} {
		t.Run(mode, func(t *testing.T) {
			options := map[string]any{}
			if mode != "" {
				options["initial-commit"] = mode
			}
			compiler := NewCompiler()
			config := &SafeOutputsConfig{
				CreatePullRequests: compiler.parseCreatePullRequestsConfig(map[string]any{"create-pull-request": options}),
			}
			if config.CreatePullRequests.InitialCommit != mode {
				t.Fatalf("parsed initial-commit = %q, want %q", config.CreatePullRequests.InitialCommit, mode)
			}
			runtimeConfig := map[string]any{}
			addStandardHandlerConfigs(runtimeConfig, &WorkflowData{SafeOutputs: config})
			handlerConfig, ok := runtimeConfig["create_pull_request"].(map[string]any)
			if !ok {
				t.Fatalf("runtime handler config has type %T, want map[string]any", runtimeConfig["create_pull_request"])
			}
			value, exists := handlerConfig["initial_commit"]
			if mode == "" {
				if exists {
					t.Fatalf("default initial_commit should be omitted, got %v", value)
				}
			} else if value != mode {
				t.Fatalf("runtime initial_commit = %v, want %q", value, mode)
			}
		})
	}
}

func TestHandlerRegistryBuilders(t *testing.T) {
	tests := []struct {
		name string
		cfg  *SafeOutputsConfig
	}{
		{name: "create_issue", cfg: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{}}},
		{name: "close_issue", cfg: &SafeOutputsConfig{CloseIssues: &CloseIssuesConfig{}}},
		{name: "update_issue", cfg: &SafeOutputsConfig{UpdateIssues: &UpdateIssuesConfig{}}},
		{name: "link_sub_issue", cfg: &SafeOutputsConfig{LinkSubIssue: &LinkSubIssueConfig{}}},
		{name: "set_issue_type", cfg: &SafeOutputsConfig{SetIssueType: &SetIssueTypeConfig{}}},
		{name: "set_issue_status", cfg: &SafeOutputsConfig{SetIssueStatus: &SetIssueStatusConfig{}}},
		{name: "set_issue_field", cfg: &SafeOutputsConfig{SetIssueField: &SetIssueFieldConfig{}}},
		{name: "add_labels", cfg: &SafeOutputsConfig{AddLabels: &AddLabelsConfig{}}},
		{name: "remove_labels", cfg: &SafeOutputsConfig{RemoveLabels: &RemoveLabelsConfig{}}},
		{name: "replace_label", cfg: &SafeOutputsConfig{ReplaceLabel: &ReplaceLabelConfig{}}},
		{name: "assign_milestone", cfg: &SafeOutputsConfig{AssignMilestone: &AssignMilestoneConfig{}}},
		{name: "create_issue_artifact", cfg: &SafeOutputsConfig{CreateIssueArtifact: &CreateIssueArtifactConfig{}}},
		{name: "create_discussion", cfg: &SafeOutputsConfig{CreateDiscussions: &CreateDiscussionsConfig{}}},
		{name: "close_discussion", cfg: &SafeOutputsConfig{CloseDiscussions: &CloseDiscussionsConfig{}}},
		{name: "update_discussion", cfg: &SafeOutputsConfig{UpdateDiscussions: &UpdateDiscussionsConfig{}}},
		{name: "create_pull_request", cfg: &SafeOutputsConfig{CreatePullRequests: &CreatePullRequestsConfig{}}},
		{name: "push_to_pull_request_branch", cfg: &SafeOutputsConfig{PushToPullRequestBranch: &PushToPullRequestBranchConfig{}}},
		{name: "update_pull_request", cfg: &SafeOutputsConfig{UpdatePullRequests: &UpdatePullRequestsConfig{}}},
		{name: "merge_pull_request", cfg: &SafeOutputsConfig{MergePullRequest: &MergePullRequestConfig{}}},
		{name: "close_pull_request", cfg: &SafeOutputsConfig{ClosePullRequests: &ClosePullRequestsConfig{}}},
		{name: "mark_pull_request_as_ready_for_review", cfg: &SafeOutputsConfig{MarkPullRequestAsReadyForReview: &MarkPullRequestAsReadyForReviewConfig{}}},
		{name: "add_reviewer", cfg: &SafeOutputsConfig{AddReviewer: &AddReviewerConfig{}}},
		{name: "dismiss_pull_request_review", cfg: &SafeOutputsConfig{DismissPullRequestReview: &DismissPullRequestReviewConfig{}}},
		{name: "submit_pull_request_review", cfg: &SafeOutputsConfig{SubmitPullRequestReview: &SubmitPullRequestReviewConfig{}}},
		{name: "resolve_pull_request_review_thread", cfg: &SafeOutputsConfig{ResolvePullRequestReviewThread: &ResolvePullRequestReviewThreadConfig{}}},
		{name: "create_pull_request_review_comment", cfg: &SafeOutputsConfig{CreatePullRequestReviewComments: &CreatePullRequestReviewCommentsConfig{}}},
		{name: "reply_to_pull_request_review_comment", cfg: &SafeOutputsConfig{ReplyToPullRequestReviewComment: &ReplyToPullRequestReviewCommentConfig{}}},
		{name: "approve_workflow_run", cfg: &SafeOutputsConfig{ApproveWorkflowRun: &ApproveWorkflowRunConfig{}}},
		{name: "create_code_scanning_alert", cfg: &SafeOutputsConfig{CreateCodeScanningAlerts: &CreateCodeScanningAlertsConfig{}}},
		{name: "create_check_run", cfg: &SafeOutputsConfig{CreateCheckRun: &CreateCheckRunConfig{}}},
		{name: "dispatch_workflow", cfg: &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{}}},
		{name: "dispatch_repository", cfg: &SafeOutputsConfig{DispatchRepository: &DispatchRepositoryConfig{Tools: map[string]*DispatchRepositoryToolConfig{"dispatch": {}}}}},
		{name: "call_workflow", cfg: &SafeOutputsConfig{CallWorkflow: &CallWorkflowConfig{}}},
		{name: "autofix_code_scanning_alert", cfg: &SafeOutputsConfig{AutofixCodeScanningAlert: &AutofixCodeScanningAlertConfig{}}},
		{name: "upload_code_coverage", cfg: &SafeOutputsConfig{UploadCodeCoverage: &UploadCodeCoverageConfig{}}},
		{name: "upload_asset", cfg: &SafeOutputsConfig{UploadAssets: &UploadAssetsConfig{}}},
		{name: "upload_artifact", cfg: &SafeOutputsConfig{UploadArtifact: &UploadArtifactConfig{}}},
		{name: "create_project", cfg: &SafeOutputsConfig{CreateProjects: &CreateProjectsConfig{}}},
		{name: "update_project", cfg: &SafeOutputsConfig{UpdateProjects: &UpdateProjectConfig{}}},
		{name: "create_project_status_update", cfg: &SafeOutputsConfig{CreateProjectStatusUpdates: &CreateProjectStatusUpdateConfig{}}},
		{name: "assign_to_agent", cfg: &SafeOutputsConfig{AssignToAgent: &AssignToAgentConfig{}}},
		{name: "assign_to_user", cfg: &SafeOutputsConfig{AssignToUser: &AssignToUserConfig{}}},
		{name: "unassign_from_user", cfg: &SafeOutputsConfig{UnassignFromUser: &UnassignFromUserConfig{}}},
		{name: "create_agent_session", cfg: &SafeOutputsConfig{CreateAgentSessions: &CreateAgentSessionConfig{}}},
		{name: "add_comment", cfg: &SafeOutputsConfig{AddComments: &AddCommentsConfig{}}},
		{name: "hide_comment", cfg: &SafeOutputsConfig{HideComment: &HideCommentConfig{}}},
		{name: "update_release", cfg: &SafeOutputsConfig{UpdateRelease: &UpdateReleaseConfig{}}},
		{name: "report_missing_tool", cfg: &SafeOutputsConfig{MissingTool: &MissingToolConfig{}}},
		{name: "report_missing_data", cfg: &SafeOutputsConfig{MissingData: &MissingDataConfig{}}},
		{name: "noop", cfg: &SafeOutputsConfig{NoOp: &NoOpConfig{}}},
		{name: "report_incomplete", cfg: &SafeOutputsConfig{ReportIncomplete: &ReportIncompleteConfig{}}},
		{name: "create_report_incomplete_issue", cfg: &SafeOutputsConfig{ReportIncomplete: &ReportIncompleteConfig{CreateIssue: strPtr("true")}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			builder, exists := handlerRegistry[tt.name]
			if !exists {
				t.Fatalf("handler %q not found", tt.name)
			}
			if got := builder(&SafeOutputsConfig{}); got != nil {
				t.Fatalf("disabled handler returned %v, want nil", got)
			}
			if got := builder(tt.cfg); got == nil {
				t.Fatal("enabled handler returned nil config")
			}
		})
	}
}

func TestAssignToAgentHandlerIncludesRequiredLabels(t *testing.T) {
	builder := handlerRegistry["assign_to_agent"]
	config := &SafeOutputsConfig{
		AssignToAgent: &AssignToAgentConfig{
			RequiredLabels: []string{"copilot-ready"},
		},
	}

	got := builder(config)

	if !reflect.DeepEqual(got["required_labels"], []string{"copilot-ready"}) {
		t.Fatalf("required_labels = %v, want [copilot-ready]", got["required_labels"])
	}
}

func TestMergeHandlerMapsKeepsFirstDuplicateKey(t *testing.T) {
	first := func(*SafeOutputsConfig) map[string]any { return map[string]any{"source": "first"} }
	second := func(*SafeOutputsConfig) map[string]any { return map[string]any{"source": "second"} }

	got := mergeHandlerMaps(
		map[string]handlerBuilder{"duplicate": first},
		map[string]handlerBuilder{"duplicate": second},
	)

	if len(got) != 1 {
		t.Fatalf("mergeHandlerMaps length = %d, want 1", len(got))
	}
	if got["duplicate"](&SafeOutputsConfig{})["source"] != "first" {
		t.Fatal("mergeHandlerMaps did not keep the first duplicate builder")
	}
}

func TestHideCommentHasNoFilterConfig(t *testing.T) {
	configType := reflect.TypeFor[HideCommentConfig]()
	for _, field := range []string{"RequiredLabels", "RequiredTitlePrefix"} {
		if _, exists := configType.FieldByName(field); exists {
			t.Fatalf("hide-comment advertises unsupported filter %s", field)
		}
	}
	config := handlerRegistry["hide_comment"](&SafeOutputsConfig{HideComment: &HideCommentConfig{}})
	for _, key := range []string{"required_labels", "required_title_prefix"} {
		if _, exists := config[key]; exists {
			t.Fatalf("hide-comment serializes unsupported filter %s", key)
		}
	}
}

func TestResolveHandlerGitHubToken(t *testing.T) {
	app := &GitHubAppConfig{}

	tests := []struct {
		name         string
		app          *GitHubAppConfig
		handlerKey   string
		fallback     string
		want         string
		wantSupports bool
	}{
		{
			name:         "falls back without app",
			handlerKey:   "create-issue",
			fallback:     "fallback-token",
			want:         "fallback-token",
			wantSupports: true,
		},
		{
			name:         "uses per-handler app token for supported handler",
			app:          app,
			handlerKey:   "create-issue",
			fallback:     "fallback-token",
			want:         "${{ steps.create-issue-app-token.outputs.token }}",
			wantSupports: true,
		},
		{
			name:         "falls back for unsupported handler",
			app:          app,
			handlerKey:   "missing-tool",
			fallback:     "fallback-token",
			want:         "fallback-token",
			wantSupports: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveHandlerGitHubToken(tt.app, tt.handlerKey, tt.fallback); got != tt.want {
				t.Fatalf("resolveHandlerGitHubToken() = %q, want %q", got, tt.want)
			}
			if got := handlerSupportsPerHandlerGitHubAppToken(tt.handlerKey); got != tt.wantSupports {
				t.Fatalf("handlerSupportsPerHandlerGitHubAppToken() = %v, want %v", got, tt.wantSupports)
			}
		})
	}

	if got := handlerSupportsPerHandlerGitHubAppToken("unknown-handler"); got {
		t.Fatal("unknown handler unexpectedly supports per-handler GitHub App token")
	}
	if got := resolveHandlerGitHubTokenWithStepID(app, "custom-token-step", "fallback-token"); got != "${{ steps.custom-token-step.outputs.token }}" {
		t.Fatalf("resolveHandlerGitHubTokenWithStepID() = %q", got)
	}
	if got := resolveHandlerGitHubTokenWithStepID(app, "", "fallback-token"); got != "fallback-token" {
		t.Fatalf("resolveHandlerGitHubTokenWithStepID() with empty step = %q, want fallback-token", got)
	}
}

func TestResolveApproveWorkflowRunGitHubToken(t *testing.T) {
	app := &GitHubAppConfig{}

	tests := []struct {
		name   string
		cfg    *SafeOutputsConfig
		config *ApproveWorkflowRunConfig
		want   string
	}{
		{
			name:   "handler token wins",
			cfg:    &SafeOutputsConfig{GitHubToken: "global-token"},
			config: &ApproveWorkflowRunConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{GitHubToken: "handler-token"}},
			want:   "handler-token",
		},
		{
			name:   "handler app token wins",
			cfg:    &SafeOutputsConfig{GitHubToken: "global-token"},
			config: &ApproveWorkflowRunConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{GitHubApp: app, GitHubToken: "handler-token"}},
			want:   "${{ steps.approve-workflow-run-app-token.outputs.token }}",
		},
		{
			name:   "global app token fallback",
			cfg:    &SafeOutputsConfig{GitHubApp: app, GitHubToken: "global-token"},
			config: &ApproveWorkflowRunConfig{},
			want:   "${{ steps.safe-outputs-app-token.outputs.token }}",
		},
		{
			name:   "global token fallback",
			cfg:    &SafeOutputsConfig{GitHubToken: "global-token"},
			config: &ApproveWorkflowRunConfig{},
			want:   "global-token",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveApproveWorkflowRunGitHubToken(tt.cfg, tt.config); got != tt.want {
				t.Fatalf("resolveApproveWorkflowRunGitHubToken() = %q, want %q", got, tt.want)
			}
		})
	}
}

func sortedHandlerKeys(registry map[string]handlerBuilder) []string {
	keys := make([]string, 0, len(registry))
	for key := range registry {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
