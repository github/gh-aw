package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

type AddSecurityAdvisoryCommentConfig = model.AddSecurityAdvisoryCommentConfig

func validateSafeOutputsAddSecurityAdvisoryComment(config *SafeOutputsConfig) error {
	if config == nil || config.AddSecurityAdvisoryComment == nil {
		return nil
	}
	return validateSecurityAdvisoryAuthentication(config, "add-security-advisory-comment", &config.AddSecurityAdvisoryComment.BaseSafeOutputConfig)
}
