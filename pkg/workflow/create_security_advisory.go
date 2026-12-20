package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

type CreateSecurityAdvisoryConfig = model.CreateSecurityAdvisoryConfig

func validateSafeOutputsCreateSecurityAdvisory(config *SafeOutputsConfig) error {
	if config == nil || config.CreateSecurityAdvisory == nil {
		return nil
	}
	return validateSecurityAdvisoryAuthentication(config, "create-security-advisory", &config.CreateSecurityAdvisory.BaseSafeOutputConfig)
}
