package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/workflow/model"
)

type RemoveLabelsConfig = model.RemoveLabelsConfig

func validateRemoveLabelsPermissions(config *SafeOutputsConfig) error {
	if config == nil || config.RemoveLabels == nil {
		return nil
	}
	c := config.RemoveLabels
	if c.Issues != nil && !*c.Issues && c.PullRequests != nil && !*c.PullRequests {
		return errors.New("safe-outputs.remove-labels: at least one of 'issues' or 'pull-requests' must be enabled")
	}
	return nil
}
