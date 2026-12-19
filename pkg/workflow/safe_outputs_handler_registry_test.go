package workflow

import (
	"reflect"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/console"
	"github.com/stretchr/testify/require"
)

func TestSafeOutputDecoderNotices(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		var output strings.Builder
		c := NewCompiler(WithVerbose(verbose), WithDiagnosticSink(&output))
		c.markdownPath = "workflow.md"
		cfg := c.extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
			"push-to-pull-request-branch": map[string]any{"if-no-changes": "invalid"},
			"create-discussion":           map[string]any{"category": "Reports"},
		}})
		require.Equal(t, "reports", cfg.CreateDiscussions.Category)
		require.Equal(t, "warn", cfg.PushToPullRequestBranch.IfNoChanges)
		want := formatCompilerMessage("workflow.md", "info", `Discussion category "Reports" normalized to lowercase: "reports"`) + "\n"
		if verbose {
			want += console.FormatWarningMessage("invalid if-no-changes value 'invalid', using default 'warn'") + "\n"
		}
		require.Equal(t, want, output.String())
		require.Zero(t, c.BatchReport().WarningCount)
	}
}

func runtimeSafeOutputBuilder(name string) handlerBuilder {
	for key, builder := range runtimeSafeOutputBuilders {
		if key == name {
			return builder
		}
	}
	return nil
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
	configType := reflect.TypeFor[SafeOutputsConfig]()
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
		cfg := NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{key: raw}})
		parsed := reflect.ValueOf(cfg).Elem().FieldByIndex(field.Index)
		require.False(t, parsed.IsNil(), key)
		builder := runtimeSafeOutputBuilder(h.ToolName)
		require.NotNil(t, builder, key)
		empty := &SafeOutputsConfig{}
		require.Nil(t, builder(empty), key)
		for _, authoredKey := range append([]string{key}, h.Aliases...) {
			require.False(t, hasSafeOutputType(empty, authoredKey), authoredKey)
			require.True(t, hasSafeOutputType(cfg, authoredKey), authoredKey)
		}
		if key != "dispatch-repository" {
			value := reflect.New(field.Type.Elem()).Interface()
			if h.NewConfig != nil {
				value = h.NewConfig()
			}
			require.True(t, h.typed.set(empty, value), key)
			require.NotNil(t, builder(empty), key)
		}
		_, enabled := computeEnabledToolNames(&WorkflowData{SafeOutputs: cfg})[h.ToolName]
		require.Equal(t, !dynamic && key != "merge-pull-request", enabled, key)
		// Default diagnostics would otherwise start the manager on their own.
		only := &SafeOutputsConfig{}
		require.True(t, h.typed.set(only, parsed.Interface()), key)
		wantManager := true
		switch key {
		case "dismiss-pull-request-review", "add-reviewer", "assign-milestone", "assign-to-user", "unassign-from-user", "replace-label",
			"create-project", "update-project", "upload-asset", "dispatch-repository", "noop", "report-incomplete", "request-continuation":
			wantManager = false
		}
		require.Equal(t, wantManager, hasHandlerManagerTypes(&WorkflowData{SafeOutputs: only}), key)
		require.NotNil(t, builder(cfg), key)
		if key == "dispatch-repository" {
			require.Nil(t, h.typed.base(cfg))
			continue
		}
		require.Same(t, parsed.Elem().FieldByName("BaseSafeOutputConfig").Addr().Interface(), h.typed.base(cfg))
		if dynamic {
			continue
		}
		sections := buildSafeOutputsSections(diagnosticSink{}, cfg, nil, nil)
		require.NotEmpty(t, sections, key)
		require.Equal(t, enabled && key != "upload-artifact", strings.Contains(sections[0].Content, toolWithMaxBudget(h.ToolName, h.typed.base(cfg).Max)), key)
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

func TestTypedSafeOutputDispatchAndReportAliases(t *testing.T) {
	cfg := NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"missing-tool":        false,
		"missing-data":        map[string]any{"max": 3},
		"dispatch_repository": map[string]any{"notify": map[string]any{"event_type": "notify", "max": 2}},
	}})
	require.Nil(t, cfg.MissingTool)
	require.Equal(t, 3, reportMissingDataHandler.typed.build(cfg)["max"])
	require.Equal(t, "dispatch-repository", safeOutputHandlersByKey["dispatch_repository"].Key)
	require.Equal(t, map[string]any{"tools": map[string]any{"notify": map[string]any{
		"event_type": "notify", "max": 2,
	}}}, dispatchRepositoryHandler.typed.build(cfg))
	require.Contains(t, buildSafeOutputsSections(diagnosticSink{}, cfg, nil, nil)[0].Content, "notify(max:2), report_missing_data(max:3)")
}

func TestTypedSafeOutputAgentTaskAlias(t *testing.T) {
	cfg := &SafeOutputsConfig{CreateAgentSessions: &CreateAgentSessionConfig{}}
	require.True(t, hasSafeOutputType(cfg, "create-agent-task"))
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
	perms := h.PermissionBuilder(cfg)
	require.NotNil(t, perms)
	require.Equal(t, map[PermissionScope]PermissionLevel{PermissionIssues: PermissionRead}, perms.Permissions)
	runtime := dismissPullRequestReviewHandler.typed.build(cfg)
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

func TestPullRequestInitialCommitConfig(t *testing.T) {
	for _, mode := range []string{"", "graphql", "rest"} {
		t.Run(mode, func(t *testing.T) {
			options := map[string]any{}
			if mode != "" {
				options["initial-commit"] = mode
			}

			config := &SafeOutputsConfig{
				CreatePullRequests: new(safeOutputDecoder).parseCreatePullRequestsConfig(map[string]any{"create-pull-request": options}),
			}
			if config.CreatePullRequests.InitialCommit != mode {
				t.Fatalf("parsed initial-commit = %q, want %q", config.CreatePullRequests.InitialCommit, mode)
			}
			runtimeConfig := map[string]any{}
			addStandardHandlerConfigs(runtimeConfig, &WorkflowData{SafeOutputs: config}, nil)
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

func TestReportIncompleteIssueRuntimeBuilder(t *testing.T) {
	builder := runtimeSafeOutputBuilder("create_report_incomplete_issue")
	require.NotNil(t, builder)
	require.Nil(t, builder(&SafeOutputsConfig{}))
	cfg := &SafeOutputsConfig{ReportIncomplete: &ReportIncompleteConfig{CreateIssue: strPtr("true")}}
	require.NotNil(t, builder(cfg))
}

func TestAssignToAgentHandlerIncludesRequiredLabels(t *testing.T) {
	config := &SafeOutputsConfig{
		AssignToAgent: &AssignToAgentConfig{
			RequiredLabels: []string{"copilot-ready"},
		},
	}

	got := assignToAgentHandler.typed.build(config)

	if !reflect.DeepEqual(got["required_labels"], []string{"copilot-ready"}) {
		t.Fatalf("required_labels = %v, want [copilot-ready]", got["required_labels"])
	}
}

func TestHideCommentHasNoFilterConfig(t *testing.T) {
	configType := reflect.TypeFor[HideCommentConfig]()
	for _, field := range []string{"RequiredLabels", "RequiredTitlePrefix"} {
		if _, exists := configType.FieldByName(field); exists {
			t.Fatalf("hide-comment advertises unsupported filter %s", field)
		}
	}
	config := hideCommentHandler.typed.build(&SafeOutputsConfig{HideComment: &HideCommentConfig{}})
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
			tt.cfg.ApproveWorkflowRun = tt.config
			require.Equal(t, tt.want, approveRunHandler.typed.build(tt.cfg)["github-token"])
		})
	}
	require.NotContains(t, approveRunHandler.typed.build(&SafeOutputsConfig{ApproveWorkflowRun: &ApproveWorkflowRunConfig{}}), "github-token")
}
