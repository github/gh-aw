package workflow

import "strings"

func implicitMissingReport(_ *SafeOutputsConfig) *IssueReportingConfig {
	create := "true"
	return &IssueReportingConfig{CreateIssue: &create}
}

var requestContinuationHandler = staticSafeOutput[RequestContinuationConfig]{
	key: "request-continuation", fieldName: "RequestContinuation",
	field:            func(cfg *SafeOutputsConfig) **RequestContinuationConfig { return &cfg.RequestContinuation },
	base:             (*RequestContinuationConfig).safeOutputBase,
	parse:            (*Compiler).parseRequestContinuationConfig,
	builtin:          true,
	managerOptional:  true,
	beforeMax:        validateRequestContinuationMax,
	routePermissions: computeRequestContinuationRoutePermissions,
	build: func(_ *SafeOutputsConfig, c *RequestContinuationConfig) map[string]any {
		builder := newHandlerConfigBuilder().AddTemplatableInt("max", c.Max)
		if c.Route == "" {
			return builder.Build()
		}
		builder.AddIfNotEmpty("route", c.Route).
			AddDefault("max_depth", requestContinuationMaxDepth(c))
		if c.Route == RequestContinuationRouteDispatch {
			builder.AddIfNotEmpty("workflow", c.Workflow).
				AddIfNotEmpty("workflow_file", c.workflowFile).
				AddIfTrue("aw_context", c.awContext)
		}
		return builder.Build()
	},
}.descriptor()

var reportMissingToolHandler = staticSafeOutput[MissingToolConfig]{
	key: "report-missing-tool", fieldName: "MissingTool",
	aliases:     []string{"missing-tool"},
	field:       func(cfg *SafeOutputsConfig) **MissingToolConfig { return &cfg.MissingTool },
	base:        (*MissingToolConfig).safeOutputBase,
	parse:       (*Compiler).parseMissingToolConfig,
	builtin:     true,
	constraints: missingToolConstraints,
	implicit:    implicitMissingReport,
	build: func(_ *SafeOutputsConfig, c *MissingToolConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "report-missing-tool", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var reportMissingDataHandler = staticSafeOutput[MissingDataConfig]{
	key: "report-missing-data", fieldName: "MissingData",
	aliases:  []string{"missing-data"},
	field:    func(cfg *SafeOutputsConfig) **MissingDataConfig { return &cfg.MissingData },
	base:     (*MissingDataConfig).safeOutputBase,
	parse:    (*Compiler).parseMissingDataConfig,
	builtin:  true,
	implicit: implicitMissingReport,
	build: func(_ *SafeOutputsConfig, c *MissingDataConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "report-missing-data", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var noopHandler = staticSafeOutput[NoOpConfig]{
	key: "noop", fieldName: "NoOp",
	field:           func(cfg *SafeOutputsConfig) **NoOpConfig { return &cfg.NoOp },
	base:            (*NoOpConfig).safeOutputBase,
	parse:           (*Compiler).parseNoOpConfig,
	builtin:         true,
	managerOptional: true,
	implicit: func(_ *SafeOutputsConfig) *NoOpConfig {
		// An implicit noop logs transparency only; no maintenance workflow expires issues.
		report := "false"
		return &NoOpConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: defaultIntStr(2)}, ReportAsIssue: &report, Implicit: true}
	},
	build: func(_ *SafeOutputsConfig, c *NoOpConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddStringPtr("report-as-issue", c.ReportAsIssue).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var reportIncompleteHandler = staticSafeOutput[ReportIncompleteConfig]{
	key: "report-incomplete", fieldName: "ReportIncomplete",
	field:           func(cfg *SafeOutputsConfig) **ReportIncompleteConfig { return &cfg.ReportIncomplete },
	base:            (*ReportIncompleteConfig).safeOutputBase,
	parse:           (*Compiler).parseReportIncompleteConfig,
	builtin:         true,
	managerOptional: true,
	implicit: func(cfg *SafeOutputsConfig) *ReportIncompleteConfig {
		create := defaultReportIncompleteCreateIssue(cfg)
		return &ReportIncompleteConfig{CreateIssue: &create, Implicit: true}
	},
	permissions: func(c *ReportIncompleteConfig, staged bool) *Permissions {
		if staged || (c.CreateIssue != nil && strings.EqualFold(strings.TrimSpace(*c.CreateIssue), "false")) {
			return nil
		}
		return NewPermissionsIssuesWrite()
	},
	build: func(_ *SafeOutputsConfig, c *ReportIncompleteConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "report-incomplete", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

// This secondary runtime action has no tool or independent author configuration.
func buildReportIncompleteIssue(cfg *SafeOutputsConfig) map[string]any {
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
	builder := newHandlerConfigBuilder().
		AddTemplatableInt("max", c.Max).
		AddIfNotEmpty("title-prefix", c.TitlePrefix).
		AddStringSlice("labels", c.Labels).
		AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "report-incomplete", c.GitHubToken)).
		AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged))
	// When create-issue is a GitHub Actions expression, embed it in the handler config.
	// GitHub Actions evaluates the expression before the handler runs; the JavaScript
	// handler then parses the resolved value via parseBoolTemplatable at runtime.
	if c.CreateIssue != nil && isExpression(*c.CreateIssue) {
		builder = builder.AddTemplatableBool("create-issue", c.CreateIssue)
	}
	return builder.Build()
}
