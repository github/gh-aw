package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var mergePullRequestLog = logger.New("workflow:merge_pull_request")

// parseMergePullRequestConfig handles merge-pull-request configuration.
func (c *safeOutputDecoder) parseMergePullRequestConfig(outputMap map[string]any) *model.MergePullRequestConfig {
	configData, exists := outputMap["merge-pull-request"]
	if !exists {
		return nil
	}

	mergePullRequestLog.Print("Parsing merge-pull-request config")
	cfg := &model.MergePullRequestConfig{}
	if configMap, ok := configData.(map[string]any); ok {
		cfg.ProtectedFilesExclude = preprocessProtectedFilesField(configMap, mergePullRequestLog)
		cfg.ProtectedFilesPolicy = ExtractStringFromMap(configMap, "protected-files", mergePullRequestLog)
		cfg.RequiredLabels = ParseStringArrayFromConfig(configMap, "required-labels", mergePullRequestLog)
		if len(cfg.RequiredLabels) == 0 {
			// Deprecated: allowed-labels is migrated to required-labels by the codemod
			cfg.RequiredLabels = ParseStringArrayFromConfig(configMap, "allowed-labels", mergePullRequestLog)
		}
		targetConfig, _ := ParseTargetConfig(configMap)
		cfg.SafeOutputTargetConfig = targetConfig
		cfg.AllowedBranches = ParseStringArrayFromConfig(configMap, "allowed-branches", mergePullRequestLog)
		cfg.AllowedBaseBranches = ParseStringArrayFromConfig(configMap, "allowed-base-branches", mergePullRequestLog)
		cfg.RequiredTitlePrefix = ExtractStringFromMap(configMap, "required-title-prefix", mergePullRequestLog)
		cfg.RequiredChecks = ParseStringArrayFromConfig(configMap, "required-checks", mergePullRequestLog)
		if apps, ok := configMap["required-check-apps"].(map[string]any); ok {
			cfg.RequiredCheckApps = make(map[string]int64, len(apps))
			for name, value := range apps {
				var id int64
				switch v := value.(type) {
				case int:
					id = int64(v)
				case int64:
					id = v
				case uint64:
					if v <= 9007199254740991 {
						id = int64(v)
					}
				case float64:
					if v > 0 && v <= 9007199254740991 && v == float64(int64(v)) {
						id = int64(v)
					}
				}
				cfg.RequiredCheckApps[name] = id
			}
		}
		cfg.RequiredApprovers = ParseStringArrayFromConfig(configMap, "required-approvers", mergePullRequestLog)
		ParseBase(configMap, &cfg.BaseSafeOutputConfig, 1)
		mergePullRequestLog.Printf("Parsed merge-pull-request config: requiredLabels=%v, allowedBranches=%v, requiredTitlePrefix=%q", cfg.RequiredLabels, cfg.AllowedBranches, cfg.RequiredTitlePrefix)
		return cfg
	}

	// Validation rejects configurations without an explicit destination scope.
	cfg.Max = DefaultIntStr(1)
	return cfg
}
