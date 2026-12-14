package workflow

// A binding keeps the concrete field and its decoder paired. StructField remains
// a metadata key for legacy callers, never a reflective lookup for these rows.
type safeOutputBinding struct {
	base                  func(*SafeOutputsConfig) *BaseSafeOutputConfig
	decode                func(*Compiler, *SafeOutputsConfig, map[string]any)
	decodeAfterAdvisories bool
	set                   func(*SafeOutputsConfig, any) bool
	merge                 func(*SafeOutputsConfig, *SafeOutputsConfig)
	build                 handlerBuilder
	constraints           toolConstraintBuilder
	repoTarget            repoTargetAccessor
}

type staticSafeOutput[T any] struct {
	key, fieldName, toolName string
	field                    func(*SafeOutputsConfig) **T
	base                     func(*T) *BaseSafeOutputConfig
	parse                    func(*Compiler, map[string]any) *T
	decodeAfterAdvisories    bool
	permissions              func(*T, bool) *Permissions
	build                    func(*SafeOutputsConfig, *T) map[string]any
	constraints              toolConstraintBuilder
	repoTarget               repoTargetAccessor
}

func (s staticSafeOutput[T]) descriptor() safeOutputHandlerDescriptor {
	return safeOutputHandlerDescriptor{
		Key: s.key, StructField: s.fieldName, ToolName: s.toolName,
		NewConfig: func() any { return new(T) },
		typed: &safeOutputBinding{
			base: func(cfg *SafeOutputsConfig) *BaseSafeOutputConfig {
				if cfg == nil || *s.field(cfg) == nil {
					return nil
				}
				return s.base(*s.field(cfg))
			},
			decode: func(c *Compiler, cfg *SafeOutputsConfig, raw map[string]any) {
				*s.field(cfg) = s.parse(c, raw)
			},
			decodeAfterAdvisories: s.decodeAfterAdvisories,
			set: func(cfg *SafeOutputsConfig, value any) bool {
				v, ok := value.(*T)
				if cfg == nil || !ok {
					return false
				}
				*s.field(cfg) = v
				return true
			},
			merge: func(dst, src *SafeOutputsConfig) {
				if dst != nil && src != nil && *s.field(dst) == nil {
					*s.field(dst) = *s.field(src)
				}
			},
			build: func(cfg *SafeOutputsConfig) map[string]any {
				v := *s.field(cfg)
				if v == nil {
					return nil
				}
				return s.build(cfg, v)
			},
			constraints: s.constraints,
			repoTarget:  s.repoTarget,
		},
		PermissionBuilder: func(cfg *SafeOutputsConfig) *Permissions {
			if cfg == nil || *s.field(cfg) == nil {
				return nil
			}
			v := *s.field(cfg)
			return s.permissions(v, isHandlerStaged(templatableBoolIsTrue(cfg.Staged), s.base(v).Staged))
		},
	}
}

func (c *Compiler) decodeTypedSafeOutputs(cfg *SafeOutputsConfig, raw map[string]any, afterAdvisories bool) {
	for _, handler := range typedSafeOutputHandlers {
		if handler.typed.decodeAfterAdvisories == afterAdvisories {
			handler.typed.decode(c, cfg, raw)
		}
	}
}

var markReadyHandler = staticSafeOutput[MarkPullRequestAsReadyForReviewConfig]{
	key:       "mark-pull-request-as-ready-for-review",
	fieldName: "MarkPullRequestAsReadyForReview",
	toolName:  "mark_pull_request_as_ready_for_review",
	field: func(cfg *SafeOutputsConfig) **MarkPullRequestAsReadyForReviewConfig {
		return &cfg.MarkPullRequestAsReadyForReview
	},
	base:  func(c *MarkPullRequestAsReadyForReviewConfig) *BaseSafeOutputConfig { return &c.BaseSafeOutputConfig },
	parse: (*Compiler).parseMarkPullRequestAsReadyForReviewConfig,
	permissions: func(c *MarkPullRequestAsReadyForReviewConfig, staged bool) *Permissions {
		if !staged {
			return NewPermissionsPRWrite()
		}
		p := NewPermissions()
		p.Set(PermissionPullRequests, PermissionRead)
		if len(c.RequiredLabels) > 0 || c.RequiredTitlePrefix != "" {
			p.Set(PermissionIssues, PermissionRead)
		}
		return p
	},
	constraints: func(cfg *SafeOutputsConfig) []string {
		return markPullRequestAsReadyForReviewConstraints(cfg.MarkPullRequestAsReadyForReview)
	},
	repoTarget: func(cfg *SafeOutputsConfig) *repoTargetConfig {
		c := cfg.MarkPullRequestAsReadyForReview
		if c == nil {
			return nil
		}
		return &repoTargetConfig{allowedRepos: c.AllowedRepos, targetRepoSlug: c.TargetRepoSlug}
	},
	build: func(_ *SafeOutputsConfig, c *MarkPullRequestAsReadyForReviewConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", resolveHandlerGitHubToken(c.GitHubApp, "mark-pull-request-as-ready-for-review", c.GitHubToken)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var approveRunHandler = staticSafeOutput[ApproveWorkflowRunConfig]{
	decodeAfterAdvisories: true,
	key:                   "approve-workflow-run",
	fieldName:             "ApproveWorkflowRun",
	toolName:              "approve_workflow_run",
	field:                 func(cfg *SafeOutputsConfig) **ApproveWorkflowRunConfig { return &cfg.ApproveWorkflowRun },
	base:                  func(c *ApproveWorkflowRunConfig) *BaseSafeOutputConfig { return &c.BaseSafeOutputConfig },
	parse:                 (*Compiler).parseApproveWorkflowRunConfig,
	permissions: func(c *ApproveWorkflowRunConfig, staged bool) *Permissions {
		if staged {
			return nil
		}
		pullRequestsLevel := PermissionRead
		if c.Comment {
			pullRequestsLevel = PermissionWrite
		}
		return NewPermissionsFromMap(map[PermissionScope]PermissionLevel{
			PermissionActions:      PermissionWrite,
			PermissionPullRequests: pullRequestsLevel,
		})
	},
	build: func(cfg *SafeOutputsConfig, c *ApproveWorkflowRunConfig) map[string]any {
		return newHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("comment", c.Comment).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddTemplatableJSONSlice("allowed_pull_requests", c.AllowedPullRequests).
			AddStringSlice("allowed_workflows", c.AllowedWorkflows).
			AddStringSlice("protected_files", getAllManifestFiles()).
			AddStringSlice("protected_path_prefixes", getProtectedPathPrefixes()).
			AddDefault("protect_top_level_dot_folders", true).
			AddStringSlice("_protected_files_exclude", c.ProtectedFilesExclude).
			AddIfNotEmpty("github-token", resolveApproveWorkflowRunGitHubToken(cfg, c)).
			AddTemplatableBool("staged", templatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
