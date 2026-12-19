package workflow

import (
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

type safeOutputDecoder struct {
	notices []safeOutputNotice
}

type safeOutputNotice struct {
	message        string
	verboseWarning bool
}

// A binding keeps the concrete field and its decoder paired.
type safeOutputBinding struct {
	enabled         func(*SafeOutputsConfig) bool
	base            func(*SafeOutputsConfig) *BaseSafeOutputConfig
	authorization   func(*SafeOutputsConfig) **SafeOutputAuthorization
	decode          func(*safeOutputDecoder, *SafeOutputsConfig, map[string]any)
	validate        func(*SafeOutputsConfig) error
	managerOptional bool
	runtimeOnly     bool
	outputs         map[string]string
	promptFile      string
	set             func(*SafeOutputsConfig, any) bool
	merge           func(*SafeOutputsConfig, *SafeOutputsConfig, map[string]struct{})
	issueField      string
	mergeExclusions func(*SafeOutputsConfig, []string)
	build           handlerBuilder
	constraints     toolConstraintBuilder
	repoTarget      repoTargetAccessor
}

type staticSafeOutput[T any] struct {
	key, fieldName  string
	aliases         []string
	builtin         bool
	omitFromKeys    bool
	field           func(*SafeOutputsConfig) **T
	base            func(*T) *BaseSafeOutputConfig
	authorization   func(*T) **SafeOutputAuthorization
	parse           func(*safeOutputDecoder, map[string]any) *T
	issueField      string
	exclusions      func(*T) *[]string
	implicit        func(*SafeOutputsConfig) *T
	beforeMax       func(*T) error
	managerOptional bool
	runtimeOnly     bool
	outputs         map[string]string
	promptFile      string
	permissions     func(*T, bool) *Permissions
	build           func(*SafeOutputsConfig, *T) map[string]any
	constraints     func(*T) []string
	repoTarget      func(*T) *SafeOutputTargetConfig
}

func (s staticSafeOutput[T]) descriptor() safeOutputHandlerDescriptor {
	toolName := stringutil.NormalizeSafeOutputIdentifier(s.key)
	binding := &safeOutputBinding{
		issueField:      s.issueField,
		managerOptional: s.managerOptional,
		runtimeOnly:     s.runtimeOnly,
		outputs:         s.outputs,
		promptFile:      s.promptFile,
		enabled: func(cfg *SafeOutputsConfig) bool {
			return cfg != nil && *s.field(cfg) != nil
		},
		base: func(cfg *SafeOutputsConfig) *BaseSafeOutputConfig {
			if s.base == nil || cfg == nil || *s.field(cfg) == nil {
				return nil
			}
			return s.base(*s.field(cfg))
		},
		authorization: func(cfg *SafeOutputsConfig) **SafeOutputAuthorization {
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
		decode: func(c *safeOutputDecoder, cfg *SafeOutputsConfig, raw map[string]any) {
			if _, authored := raw[s.key]; !authored && s.implicit != nil {
				*s.field(cfg) = s.implicit(cfg)
				return
			}
			*s.field(cfg) = s.parse(c, raw)
		},
		validate: func(cfg *SafeOutputsConfig) error {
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
			return safeoutputs.CheckMaxField(toolName, s.base(v).Max)
		},
		set: func(cfg *SafeOutputsConfig, value any) bool {
			v, ok := value.(*T)
			if cfg == nil || !ok {
				return false
			}
			*s.field(cfg) = v
			return true
		},
		merge: func(dst, src *SafeOutputsConfig, explicit map[string]struct{}) {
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
		build: func(cfg *SafeOutputsConfig) map[string]any {
			v := *s.field(cfg)
			if v == nil {
				return nil
			}
			return s.build(cfg, v)
		},
	}
	if s.exclusions != nil {
		binding.mergeExclusions = func(cfg *SafeOutputsConfig, imported []string) {
			if v := *s.field(cfg); v != nil {
				files := s.exclusions(v)
				*files = sliceutil.MergeUnique(*files, imported...)
			}
		}
	}
	if s.constraints != nil {
		binding.constraints = func(cfg *SafeOutputsConfig) []string {
			return s.constraints(*s.field(cfg))
		}
	}
	if s.repoTarget != nil {
		binding.repoTarget = func(cfg *SafeOutputsConfig) *SafeOutputTargetConfig {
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
		handler.PermissionBuilder = func(cfg *SafeOutputsConfig) *Permissions {
			if cfg == nil || *s.field(cfg) == nil {
				return nil
			}
			v := *s.field(cfg)
			return s.permissions(v, isHandlerStaged(templatableBoolIsTrue(cfg.Staged), s.base(v).Staged))
		}
	}
	return handler
}

func stagedReads(scopes ...PermissionScope) *Permissions {
	if len(scopes) == 0 {
		return nil
	}
	p := permissions.New()
	for _, scope := range scopes {
		p.Set(scope, PermissionRead)
	}
	return p
}

func stagedFilterReads(filtered bool, scopes ...PermissionScope) *Permissions {
	if filtered {
		scopes = append([]PermissionScope{PermissionIssues}, scopes...)
	}
	return stagedReads(scopes...)
}

func fixedPermissions[T any](write func() *Permissions, reads ...PermissionScope) func(*T, bool) *Permissions {
	return func(_ *T, staged bool) *Permissions {
		if staged {
			return stagedReads(reads...)
		}
		return write()
	}
}

func filteredPermissions[T any](write func() *Permissions, filtered func(*T) bool, reads ...PermissionScope) func(*T, bool) *Permissions {
	return func(c *T, staged bool) *Permissions {
		if staged {
			return stagedFilterReads(filtered(c), reads...)
		}
		return write()
	}
}

var markReadyHandler = staticSafeOutput[MarkPullRequestAsReadyForReviewConfig]{
	key:       "mark-pull-request-as-ready-for-review",
	fieldName: "MarkPullRequestAsReadyForReview",
	field: func(cfg *SafeOutputsConfig) **MarkPullRequestAsReadyForReviewConfig {
		return &cfg.MarkPullRequestAsReadyForReview
	},
	base:        (*MarkPullRequestAsReadyForReviewConfig).SafeOutputBase,
	parse:       (*safeOutputDecoder).parseMarkPullRequestAsReadyForReviewConfig,
	permissions: filteredPermissions(permissions.NewPRWrite, (*MarkPullRequestAsReadyForReviewConfig).HasIssueFilters, PermissionPullRequests),
	constraints: markPullRequestAsReadyForReviewConstraints,
	repoTarget:  (*MarkPullRequestAsReadyForReviewConfig).RepoTarget,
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
	key:       "approve-workflow-run",
	fieldName: "ApproveWorkflowRun",
	field:     func(cfg *SafeOutputsConfig) **ApproveWorkflowRunConfig { return &cfg.ApproveWorkflowRun },
	base:      func(c *ApproveWorkflowRunConfig) *BaseSafeOutputConfig { return &c.BaseSafeOutputConfig },
	parse:     (*safeOutputDecoder).parseApproveWorkflowRunConfig,
	permissions: func(c *ApproveWorkflowRunConfig, staged bool) *Permissions {
		if staged {
			return nil
		}
		pullRequestsLevel := PermissionRead
		if c.Comment {
			pullRequestsLevel = PermissionWrite
		}
		return permissions.NewFromMap(map[PermissionScope]PermissionLevel{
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
