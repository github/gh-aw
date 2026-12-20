package safeoutputs

import (
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

type safeOutputDecoder struct {
	notices []Notice
}

type Notice struct {
	Message        string
	VerboseWarning bool
}

// A binding keeps the concrete field and its decoder paired.
type safeOutputBinding struct {
	enabled         func(*model.SafeOutputsConfig) bool
	base            func(*model.SafeOutputsConfig) *model.BaseSafeOutputConfig
	authorization   func(*model.SafeOutputsConfig) **model.SafeOutputAuthorization
	decode          func(*safeOutputDecoder, *model.SafeOutputsConfig, map[string]any)
	validate        func(*model.SafeOutputsConfig) error
	managerOptional bool
	runtimeOnly     bool
	outputs         map[string]string
	promptFile      string
	set             func(*model.SafeOutputsConfig, any) bool
	merge           func(*model.SafeOutputsConfig, *model.SafeOutputsConfig, map[string]struct{})
	issueField      string
	mergeExclusions func(*model.SafeOutputsConfig, []string)
	build           handlerBuilder
	constraints     toolConstraintBuilder
	repoTarget      repoTargetAccessor
}

type staticSafeOutput[T any] struct {
	key, fieldName  string
	aliases         []string
	builtin         bool
	omitFromKeys    bool
	field           func(*model.SafeOutputsConfig) **T
	base            func(*T) *model.BaseSafeOutputConfig
	authorization   func(*T) **model.SafeOutputAuthorization
	parse           func(*safeOutputDecoder, map[string]any) *T
	issueField      string
	exclusions      func(*T) *[]string
	implicit        func(*model.SafeOutputsConfig) *T
	beforeMax       func(*T) error
	managerOptional bool
	runtimeOnly     bool
	outputs         map[string]string
	promptFile      string
	permissions     func(*T, bool) *permission.Permissions
	build           func(*model.SafeOutputsConfig, *T) map[string]any
	constraints     func(*T) []string
	repoTarget      func(*T) *model.SafeOutputTargetConfig
}

func (s staticSafeOutput[T]) descriptor() safeOutputHandlerDescriptor {
	toolName := stringutil.NormalizeSafeOutputIdentifier(s.key)
	binding := &safeOutputBinding{
		issueField:      s.issueField,
		managerOptional: s.managerOptional,
		runtimeOnly:     s.runtimeOnly,
		outputs:         s.outputs,
		promptFile:      s.promptFile,
		enabled: func(cfg *model.SafeOutputsConfig) bool {
			return cfg != nil && *s.field(cfg) != nil
		},
		base: func(cfg *model.SafeOutputsConfig) *model.BaseSafeOutputConfig {
			if s.base == nil || cfg == nil || *s.field(cfg) == nil {
				return nil
			}
			return s.base(*s.field(cfg))
		},
		authorization: func(cfg *model.SafeOutputsConfig) **model.SafeOutputAuthorization {
			if cfg == nil || *s.field(cfg) == nil {
				return nil
			}
			v := *s.field(cfg)
			// Repository dispatch owns authorization on the parent but limits and staging on each tool.
			if s.authorization != nil {
				return s.authorization(v)
			}
			return &s.base(v).Authorization
		},
		decode: func(c *safeOutputDecoder, cfg *model.SafeOutputsConfig, raw map[string]any) {
			if _, authored := raw[s.key]; !authored && s.implicit != nil {
				*s.field(cfg) = s.implicit(cfg)
				return
			}
			*s.field(cfg) = s.parse(c, raw)
		},
		validate: func(cfg *model.SafeOutputsConfig) error {
			v := *s.field(cfg)
			if v == nil {
				return nil
			}
			if s.beforeMax != nil {
				if err := s.beforeMax(v); err != nil {
					return err
				}
			}
			if s.base == nil {
				return nil
			}
			return CheckMaxField(toolName, s.base(v).Max)
		},
		set: func(cfg *model.SafeOutputsConfig, value any) bool {
			v, ok := value.(*T)
			if cfg == nil || !ok {
				return false
			}
			*s.field(cfg) = v
			return true
		},
		merge: func(dst, src *model.SafeOutputsConfig, explicit map[string]struct{}) {
			current, incoming := s.field(dst), *s.field(src)
			if s.implicit != nil {
				_, supplied := src.Authored.Keys[s.key]
				_, chosen := explicit[s.key]
				if supplied || (*current == nil && !chosen) {
					*current = incoming
				}
				return
			}
			if *current == nil {
				*current = incoming
			} else if s.exclusions != nil && incoming != nil {
				files := s.exclusions(*current)
				*files = sliceutil.MergeUnique(*files, *s.exclusions(incoming)...)
			}
		},
		build: func(cfg *model.SafeOutputsConfig) map[string]any {
			v := *s.field(cfg)
			if v == nil {
				return nil
			}
			return s.build(cfg, v)
		},
	}
	if s.exclusions != nil {
		binding.mergeExclusions = func(cfg *model.SafeOutputsConfig, imported []string) {
			if v := *s.field(cfg); v != nil {
				files := s.exclusions(v)
				*files = sliceutil.MergeUnique(*files, imported...)
			}
		}
	}
	if s.constraints != nil {
		binding.constraints = func(cfg *model.SafeOutputsConfig) []string {
			return s.constraints(*s.field(cfg))
		}
	}
	if s.repoTarget != nil {
		binding.repoTarget = func(cfg *model.SafeOutputsConfig) *model.SafeOutputTargetConfig {
			if v := *s.field(cfg); v != nil {
				return s.repoTarget(v)
			}
			return nil
		}
	}
	handler := safeOutputHandlerDescriptor{
		Key: s.key, Aliases: s.aliases, StructField: s.fieldName, ToolName: toolName,
		Builtin: s.builtin, typed: binding,
	}
	if !s.builtin && !s.omitFromKeys {
		handler.NewConfig = func() any { return new(T) }
	}
	// Only handlers with their own permission builder support per-handler App tokens.
	if s.permissions != nil {
		handler.PermissionBuilder = func(cfg *model.SafeOutputsConfig) *permission.Permissions {
			if cfg == nil || *s.field(cfg) == nil {
				return nil
			}
			v := *s.field(cfg)
			return s.permissions(v, Staged(cfg.Staged, s.base(v).Staged))
		}
	}
	return handler
}

func stagedReads(scopes ...permission.PermissionScope) *permission.Permissions {
	if len(scopes) == 0 {
		return nil
	}
	p := permissions.New()
	for _, scope := range scopes {
		p.Set(scope, permission.PermissionRead)
	}
	return p
}

func stagedFilterReads(filtered bool, scopes ...permission.PermissionScope) *permission.Permissions {
	if filtered {
		scopes = append([]permission.PermissionScope{permission.PermissionIssues}, scopes...)
	}
	return stagedReads(scopes...)
}

func fixedPermissions[T any](write func() *permission.Permissions, reads ...permission.PermissionScope) func(*T, bool) *permission.Permissions {
	return func(_ *T, staged bool) *permission.Permissions {
		if staged {
			return stagedReads(reads...)
		}
		return write()
	}
}

func filteredPermissions[T any](write func() *permission.Permissions, filtered func(*T) bool, reads ...permission.PermissionScope) func(*T, bool) *permission.Permissions {
	return func(c *T, staged bool) *permission.Permissions {
		if staged {
			return stagedFilterReads(filtered(c), reads...)
		}
		return write()
	}
}

var markReadyHandler = staticSafeOutput[model.MarkPullRequestAsReadyForReviewConfig]{
	key:       "mark-pull-request-as-ready-for-review",
	fieldName: "MarkPullRequestAsReadyForReview",
	field: func(cfg *model.SafeOutputsConfig) **model.MarkPullRequestAsReadyForReviewConfig {
		return &cfg.MarkPullRequestAsReadyForReview
	},
	base:        (*model.MarkPullRequestAsReadyForReviewConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseMarkPullRequestAsReadyForReviewConfig,
	permissions: filteredPermissions(permissions.NewPRWrite, (*model.MarkPullRequestAsReadyForReviewConfig).HasIssueFilters, permission.PermissionPullRequests),
	constraints: markPullRequestAsReadyForReviewConstraints,
	repoTarget:  (*model.MarkPullRequestAsReadyForReviewConfig).RepoTarget,
	build: func(_ *model.SafeOutputsConfig, c *model.MarkPullRequestAsReadyForReviewConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddIfNotEmpty("target", c.Target).
			AddStringSlice("required_labels", c.RequiredLabels).
			AddIfNotEmpty("required_title_prefix", c.RequiredTitlePrefix).
			AddIfNotEmpty("target-repo", c.TargetRepoSlug).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddIfNotEmpty("github-token", ResolveHandlerGitHubToken(c.GitHubApp, "mark-pull-request-as-ready-for-review", c.GitHubToken)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()

var approveRunHandler = staticSafeOutput[model.ApproveWorkflowRunConfig]{
	key:       "approve-workflow-run",
	fieldName: "ApproveWorkflowRun",
	field:     func(cfg *model.SafeOutputsConfig) **model.ApproveWorkflowRunConfig { return &cfg.ApproveWorkflowRun },
	base:      func(c *model.ApproveWorkflowRunConfig) *model.BaseSafeOutputConfig { return &c.BaseSafeOutputConfig },
	parse:     (*safeOutputDecoder).parseApproveWorkflowRunConfig,
	permissions: func(c *model.ApproveWorkflowRunConfig, staged bool) *permission.Permissions {
		if staged {
			return nil
		}
		pullRequestsLevel := permission.PermissionRead
		if c.Comment {
			pullRequestsLevel = permission.PermissionWrite
		}
		return permissions.NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
			permission.PermissionActions:      permission.PermissionWrite,
			permission.PermissionPullRequests: pullRequestsLevel,
		})
	},
	build: func(cfg *model.SafeOutputsConfig, c *model.ApproveWorkflowRunConfig) map[string]any {
		return NewHandlerConfigBuilder().
			AddTemplatableInt("max", c.Max).
			AddDefault("comment", c.Comment).
			AddStringSlice("allowed_repos", c.AllowedRepos).
			AddTemplatableJSONSlice("allowed_pull_requests", c.AllowedPullRequests).
			AddStringSlice("allowed_workflows", c.AllowedWorkflows).
			AddDefault("protected_files", []string(nil)).
			AddDefault("protect_top_level_dot_folders", true).
			AddStringSlice("_protected_files_exclude", c.ProtectedFilesExclude).
			AddIfNotEmpty("github-token", resolveApproveWorkflowRunGitHubToken(cfg, c)).
			AddTemplatableBool("staged", TemplatableBoolPtrToStringPtr(c.Staged)).
			Build()
	},
}.descriptor()
