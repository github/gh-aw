package safeoutputs

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func implicitMissingReport(_ *model.SafeOutputsConfig) *model.IssueReportingConfig {
	create := "true"
	return &model.IssueReportingConfig{CreateIssue: &create}
}

var requestContinuationHandler = staticSafeOutput[model.RequestContinuationConfig]{
	key: "request-continuation", fieldName: "RequestContinuation",
	field:           func(cfg *model.SafeOutputsConfig) **model.RequestContinuationConfig { return &cfg.RequestContinuation },
	base:            (*model.RequestContinuationConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseRequestContinuationConfig,
	builtin:         true,
	managerOptional: true,
	beforeMax:       ValidateRequestContinuationMax,
	build: func(_ *model.SafeOutputsConfig, c *model.RequestContinuationConfig) map[string]any {
		builder := NewHandlerConfigBuilder().AddTemplatableInt("max", c.Max)
		if c.Route == "" {
			return builder.Build()
		}
		builder.AddIfNotEmpty("route", c.Route).
			AddDefault("max_depth", RequestContinuationMaxDepth(c))
		if c.Route == RequestContinuationRouteDispatch {
			builder.AddIfNotEmpty("workflow", c.Workflow).
				AddIfNotEmpty("workflow_file", c.WorkflowFile).
				AddIfTrue("aw_context", c.AWContext)
		}
		return builder.Build()
	},
}.descriptor()

var reportMissingToolHandler = staticSafeOutput[model.MissingToolConfig]{
	key: "report-missing-tool", fieldName: "MissingTool",
	issueField:  "create-issue",
	aliases:     []string{"missing-tool"},
	field:       func(cfg *model.SafeOutputsConfig) **model.MissingToolConfig { return &cfg.MissingTool },
	base:        (*model.MissingToolConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseMissingToolConfig,
	builtin:     true,
	constraints: missingToolConstraints,
	implicit:    implicitMissingReport,
	build: func(_ *model.SafeOutputsConfig, c *model.MissingToolConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "report-missing-tool", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var reportMissingDataHandler = staticSafeOutput[model.MissingDataConfig]{
	key: "report-missing-data", fieldName: "MissingData",
	issueField: "create-issue",
	aliases:    []string{"missing-data"},
	field:      func(cfg *model.SafeOutputsConfig) **model.MissingDataConfig { return &cfg.MissingData },
	base:       (*model.MissingDataConfig).SafeOutputBase,
	parse:      (*safeOutputDecoder).parseMissingDataConfig,
	builtin:    true,
	implicit:   implicitMissingReport,
	build: func(_ *model.SafeOutputsConfig, c *model.MissingDataConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "report-missing-data", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var noopHandler = staticSafeOutput[model.NoOpConfig]{
	key: "noop", fieldName: "NoOp",
	issueField:      "report-as-issue",
	field:           func(cfg *model.SafeOutputsConfig) **model.NoOpConfig { return &cfg.NoOp },
	base:            (*model.NoOpConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseNoOpConfig,
	builtin:         true,
	managerOptional: true,
	implicit: func(_ *model.SafeOutputsConfig) *model.NoOpConfig {
		// An implicit noop logs transparency only; no maintenance workflow expires issues.
		report := "false"
		return &model.NoOpConfig{BaseSafeOutputConfig: model.BaseSafeOutputConfig{Max: DefaultIntStr(2)}, ReportAsIssue: &report, Implicit: true}
	},
	build: func(_ *model.SafeOutputsConfig, c *model.NoOpConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringPtr("report-as-issue", c.ReportAsIssue).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var reportIncompleteHandler = staticSafeOutput[model.ReportIncompleteConfig]{
	key: "report-incomplete", fieldName: "ReportIncomplete",
	issueField:      "create-issue",
	field:           func(cfg *model.SafeOutputsConfig) **model.ReportIncompleteConfig { return &cfg.ReportIncomplete },
	base:            (*model.ReportIncompleteConfig).SafeOutputBase,
	parse:           (*safeOutputDecoder).parseReportIncompleteConfig,
	builtin:         true,
	managerOptional: true,
	implicit: func(cfg *model.SafeOutputsConfig) *model.ReportIncompleteConfig {
		create := DefaultReportIncompleteCreateIssue(cfg)
		return &model.ReportIncompleteConfig{CreateIssue: &create, Implicit: true}
	},
	permissions: func(c *model.ReportIncompleteConfig, staged bool) *permission.Permissions {
		if staged || (c.CreateIssue != nil && strings.EqualFold(strings.TrimSpace(*c.CreateIssue), "false")) {
			return nil
		}
		return permissions.NewIssuesWrite()
	},
	build: func(_ *model.SafeOutputsConfig, c *model.ReportIncompleteConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "report-incomplete", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

// This secondary runtime action has no tool or independent author configuration.
func buildReportIncompleteIssue(cfg *model.SafeOutputsConfig) map[string]any {
	if cfg.ReportIncomplete == nil {
		return nil
	}
	c := cfg.ReportIncomplete
	// If create-issue is explicitly false, skip generating the issue handler.
	// For nil (default) or "true", always include; for expressions, include
	// the handler and embed the expression so it is evaluated at runtime.
	if c.CreateIssue != nil && *c.CreateIssue == "false" {
		return nil
	}
	builder := NewHandlerConfigBuilder().
		AddTemplatableInt("max", c.Max).
		AddIfNotEmpty("title-prefix", c.TitlePrefix).
		AddStringSlice("labels", c.Labels).
		AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "report-incomplete", c.GitHubToken)).
		AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged))
	// When create-issue is a GitHub Actions expression, embed it in the handler config.
	// GitHub Actions evaluates the expression before the handler runs; the JavaScript
	// handler then parses the resolved value via parseBoolTemplatable at runtime.
	if c.CreateIssue != nil && conditions.IsExpression(*c.CreateIssue) {
		builder = builder.AddTemplatableBool("create-issue", c.CreateIssue)
	}
	return builder.Build()
}
