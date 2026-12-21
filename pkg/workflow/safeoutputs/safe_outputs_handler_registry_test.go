package safeoutputs

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/stretchr/testify/require"
)

func decodedConfig(raw map[string]any) *model.SafeOutputsConfig {
	cfg := &model.SafeOutputsConfig{}
	DecodeHandlers(cfg, raw)
	DecodeReportIncomplete(cfg, raw)
	return cfg
}

func runtimeSafeOutputBuilder(name string) handlerBuilder {
	if name == ReportIncompleteIssueHandlerName {
		return buildReportIncompleteIssue
	}
	if handler, ok := lookupSafeOutputTool(name); ok {
		return handler.typed.build
	}
	return nil
}

func TestTypedSafeOutputCoverage(t *testing.T) {
	var tools []struct {
		Name string `json:"name"`
	}
	require.NoError(t, json.Unmarshal([]byte(setup.SafeOutputsTools), &tools))
	schemas := map[string]int{}
	for _, tool := range tools {
		schemas[tool.Name]++
	}
	configType := reflect.TypeFor[model.SafeOutputsConfig]()
	fields, toolNames := map[string]bool{}, map[string]bool{}
	maxOrders, promptOrders := map[int]bool{}, map[int]bool{}
	for _, h := range safeOutputHandlers {
		require.NotContains(t, fields, h.StructField)
		require.NotContains(t, toolNames, h.ToolName)
		fields[h.StructField], toolNames[h.ToolName] = true, true
		require.Positive(t, h.maxOrder, h.Key)
		require.NotContains(t, maxOrders, h.maxOrder, h.Key)
		maxOrders[h.maxOrder] = true
		if h.promptOrder != 0 {
			require.NotContains(t, promptOrders, h.promptOrder, h.Key)
			promptOrders[h.promptOrder] = true
		}
		field, ok := configType.FieldByName(h.StructField)
		require.True(t, ok, h.StructField)
		require.Equal(t, reflect.Pointer, field.Type.Kind(), h.StructField)
		key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		require.Equal(t, key, h.Key)
		require.Equal(t, strings.ReplaceAll(key, "-", "_"), h.ToolName)
		dynamic := key == "dispatch-workflow" || key == "dispatch-repository" || key == "call-workflow"
		require.Equal(t, dynamic || key == "merge-pull-request", h.typed.runtimeOnly, key)
		if !dynamic {
			require.Equal(t, 1, schemas[h.ToolName], h.ToolName)
			delete(schemas, h.ToolName)
		}
		raw := map[string]any{"max": 3}
		if key == "dispatch-repository" {
			raw = map[string]any{"notify": map[string]any{"event_type": "notify", "max": 3}}
		}
		cfg := decodedConfig(map[string]any{key: raw})
		parsed := reflect.ValueOf(cfg).Elem().FieldByIndex(field.Index)
		require.False(t, parsed.IsNil(), key)
		builder := runtimeSafeOutputBuilder(h.ToolName)
		require.NotNil(t, builder, key)
		empty := &model.SafeOutputsConfig{}
		require.Nil(t, builder(empty), key)
		for _, authoredKey := range append([]string{key}, h.Aliases...) {
			require.False(t, HasSafeOutputType(empty, authoredKey), authoredKey)
			require.True(t, HasSafeOutputType(cfg, authoredKey), authoredKey)
		}
		if key != "dispatch-repository" {
			value := reflect.New(field.Type.Elem()).Interface()
			if h.NewConfig != nil {
				value = h.NewConfig()
			}
			require.True(t, h.typed.set(empty, value), key)
			require.NotNil(t, builder(empty), key)
		}
		enabled := false
		for name, runtimeOnly := range ConfiguredTools(cfg) {
			if name == h.ToolName {
				enabled = !runtimeOnly
			}
		}
		require.Equal(t, !dynamic && key != "merge-pull-request", enabled, key)
		// Default diagnostics would otherwise start the manager on their own.
		only := &model.SafeOutputsConfig{}
		require.True(t, h.typed.set(only, parsed.Interface()), key)
		wantManager := true
		switch key {
		case "dismiss-pull-request-review", "add-reviewer", "assign-milestone", "assign-to-user", "unassign-from-user", "replace-label",
			"create-project", "update-project", "upload-asset", "dispatch-repository", "noop", "report-incomplete", "request-continuation":
			wantManager = false
		}
		require.Equal(t, wantManager, NeedsManager(only), key)
		require.NotNil(t, builder(cfg), key)
		if key == "dispatch-repository" {
			require.Nil(t, h.typed.base(cfg))
			continue
		}
		require.Same(t, parsed.Elem().FieldByName("BaseSafeOutputConfig").Addr().Interface(), h.typed.base(cfg))
		if dynamic {
			continue
		}
		inPrompt := false
		for _, budget := range CompactToolBudgets(cfg) {
			if budget.Name == h.ToolName {
				inPrompt = true
				require.Equal(t, h.typed.base(cfg).Max, budget.Max)
			}
		}
		require.Equal(t, enabled && key != "upload-artifact", inPrompt, key)
	}
	// Memory tool schemas are configured outside SafeOutputsConfig.
	require.Equal(t, map[string]int{"ledger_append": 1, "ledger_request_compaction": 1, "push_repo_memory": 1}, schemas)
	var metadataKeys []string
	for field := range configType.Fields() {
		key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if key == "" || key == "-" || fields[field.Name] {
			continue
		}
		metadataKeys = append(metadataKeys, key)
	}
	require.ElementsMatch(t, safeOutputMetadataKeys, metadataKeys,
		"authored fields must belong to a built-in handler or be explicit non-handler metadata")
}

func TestTypedSafeOutputAgentTaskAlias(t *testing.T) {
	cfg := &model.SafeOutputsConfig{CreateAgentSessions: &model.CreateAgentSessionConfig{}}
	require.True(t, HasSafeOutputType(cfg, "create-agent-task"))
}

func TestTypedSafeOutputReviewAlias(t *testing.T) {
	cfg := decodedConfig(map[string]any{
		"dismiss-review": map[string]any{
			"staged":          true,
			"required-labels": []any{"triaged"},
			"github-app":      map[string]any{"app-id": "123", "private-key": "${{ secrets.REVIEW_KEY }}"},
		},
	})
	h, ok := getSafeOutputHandlerByKey("dismiss-review")
	require.True(t, ok)
	require.Equal(t, "dismiss-pull-request-review", h.Key)
	perms := h.PermissionBuilder(cfg)
	require.NotNil(t, perms)
	require.Equal(t, map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}, perms.Permissions)
	runtime := dismissPullRequestReviewHandler.typed.build(cfg)
	require.Equal(t, "${{ steps.dismiss-pull-request-review-app-token.outputs.token }}", runtime["github-token"])
}

func TestPullRequestRequiredAuthorExpressionsUseJSONTemplating(t *testing.T) {
	const expression = "${{ inputs.required_author }}"
	config := &model.SafeOutputsConfig{
		PushToPullRequestBranch: &model.PushToPullRequestBranchConfig{RequiredAuthor: expression},
		UpdatePullRequests:      &model.UpdatePullRequestsConfig{RequiredAuthor: expression},
	}

	for _, key := range []string{"push_to_pull_request_branch", "update_pull_request"} {
		t.Run(key, func(t *testing.T) {
			handlerConfig := runtimeSafeOutputBuilder(key)(config)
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

func TestReportIncompleteIssueRuntimeBuilder(t *testing.T) {
	builder := runtimeSafeOutputBuilder("create_report_incomplete_issue")
	require.NotNil(t, builder)
	require.Nil(t, builder(&model.SafeOutputsConfig{}))
	cfg := &model.SafeOutputsConfig{ReportIncomplete: &model.ReportIncompleteConfig{CreateIssue: new("true")}}
	require.NotNil(t, builder(cfg))
}

func TestAssignToAgentHandlerIncludesRequiredLabels(t *testing.T) {
	config := &model.SafeOutputsConfig{
		AssignToAgent: &model.AssignToAgentConfig{
			RequiredLabels: []string{"copilot-ready"},
		},
	}

	got := assignToAgentHandler.typed.build(config)

	if !reflect.DeepEqual(got["required_labels"], []string{"copilot-ready"}) {
		t.Fatalf("required_labels = %v, want [copilot-ready]", got["required_labels"])
	}
}

func TestHideCommentHasNoFilterConfig(t *testing.T) {
	configType := reflect.TypeFor[model.HideCommentConfig]()
	for _, field := range []string{"RequiredLabels", "RequiredTitlePrefix"} {
		if _, exists := configType.FieldByName(field); exists {
			t.Fatalf("hide-comment advertises unsupported filter %s", field)
		}
	}
	config := hideCommentHandler.typed.build(&model.SafeOutputsConfig{HideComment: &model.HideCommentConfig{}})
	for _, key := range []string{"required_labels", "required_title_prefix"} {
		if _, exists := config[key]; exists {
			t.Fatalf("hide-comment serializes unsupported filter %s", key)
		}
	}
}

func TestResolveHandlerGitHubToken(t *testing.T) {
	app := &model.GitHubAppConfig{}

	tests := []struct {
		name         string
		app          *model.GitHubAppConfig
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
			if got := ResolveHandlerGitHubToken(tt.app, tt.handlerKey, tt.fallback); got != tt.want {
				t.Fatalf("resolveHandlerGitHubToken() = %q, want %q", got, tt.want)
			}
			if got := HandlerSupportsPerHandlerGitHubAppToken(tt.handlerKey); got != tt.wantSupports {
				t.Fatalf("handlerSupportsPerHandlerGitHubAppToken() = %v, want %v", got, tt.wantSupports)
			}
		})
	}

	if got := HandlerSupportsPerHandlerGitHubAppToken("unknown-handler"); got {
		t.Fatal("unknown handler unexpectedly supports per-handler GitHub App token")
	}
	if got := ResolveHandlerGitHubTokenWithStepID(app, "custom-token-step", "fallback-token"); got != "${{ steps.custom-token-step.outputs.token }}" {
		t.Fatalf("resolveHandlerGitHubTokenWithStepID() = %q", got)
	}
	if got := ResolveHandlerGitHubTokenWithStepID(app, "", "fallback-token"); got != "fallback-token" {
		t.Fatalf("resolveHandlerGitHubTokenWithStepID() with empty step = %q, want fallback-token", got)
	}
}

func TestResolveApproveWorkflowRunGitHubToken(t *testing.T) {
	app := &model.GitHubAppConfig{}

	tests := []struct {
		name   string
		cfg    *model.SafeOutputsConfig
		config *model.ApproveWorkflowRunConfig
		want   string
	}{
		{
			name:   "handler token wins",
			cfg:    &model.SafeOutputsConfig{GitHubToken: "global-token"},
			config: &model.ApproveWorkflowRunConfig{BaseSafeOutputConfig: model.BaseSafeOutputConfig{GitHubToken: "handler-token"}},
			want:   "handler-token",
		},
		{
			name:   "handler app token wins",
			cfg:    &model.SafeOutputsConfig{GitHubToken: "global-token"},
			config: &model.ApproveWorkflowRunConfig{BaseSafeOutputConfig: model.BaseSafeOutputConfig{GitHubApp: app, GitHubToken: "handler-token"}},
			want:   "${{ steps.approve-workflow-run-app-token.outputs.token }}",
		},
		{
			name:   "global app token fallback",
			cfg:    &model.SafeOutputsConfig{GitHubApp: app, GitHubToken: "global-token"},
			config: &model.ApproveWorkflowRunConfig{},
			want:   "${{ steps.safe-outputs-app-token.outputs.token }}",
		},
		{
			name:   "global token fallback",
			cfg:    &model.SafeOutputsConfig{GitHubToken: "global-token"},
			config: &model.ApproveWorkflowRunConfig{},
			want:   "global-token",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveApproveWorkflowRunGitHubToken(tt.cfg, tt.config); got != tt.want {
				t.Fatalf("resolveApproveWorkflowRunGitHubToken() = %q, want %q", got, tt.want)
			}
			tt.cfg.ApproveWorkflowRun = tt.config
			require.Equal(t, tt.want, approveRunHandler.typed.build(tt.cfg)["github-token"])
		})
	}
	require.NotContains(t, approveRunHandler.typed.build(&model.SafeOutputsConfig{ApproveWorkflowRun: &model.ApproveWorkflowRunConfig{}}), "github-token")
}
