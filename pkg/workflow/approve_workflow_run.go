package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var approveWorkflowRunLog = logger.New("workflow:approve_workflow_run")

type ApproveWorkflowRunConfig = model.ApproveWorkflowRunConfig

// parseApproveWorkflowRunConfig handles approve-workflow-run configuration.
func (c *safeOutputDecoder) parseApproveWorkflowRunConfig(outputMap map[string]any) *ApproveWorkflowRunConfig {
	configData, exists := outputMap["approve-workflow-run"]
	if !exists {
		return nil
	}

	approveWorkflowRunLog.Print("Parsing approve-workflow-run configuration")
	config := &ApproveWorkflowRunConfig{}
	config.Max = defaultIntStr(1)
	config.Comment = true
	if configMap, ok := configData.(map[string]any); ok {
		safeoutputs.ParseBase(configMap, &config.BaseSafeOutputConfig, 1)
		if comment, ok := configMap["comment"].(bool); ok {
			config.Comment = comment
		}
		config.AllowedRepos = ParseStringArrayFromConfig(configMap, "allowed-repos", approveWorkflowRunLog)
		config.AllowedPullRequests = ParseStringArrayOrExprFromConfig(configMap, "allowed-pull-requests", approveWorkflowRunLog)
		config.AllowedWorkflows = ParseStringArrayFromConfig(configMap, "allowed-workflows", approveWorkflowRunLog)
		config.ProtectedFilesExclude = preprocessProtectedFilesField(configMap, approveWorkflowRunLog)
	}
	return config
}
