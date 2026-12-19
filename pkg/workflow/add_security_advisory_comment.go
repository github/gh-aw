package workflow

import (
	"strconv"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

type AddSecurityAdvisoryCommentConfig = model.AddSecurityAdvisoryCommentConfig

func (c *safeOutputDecoder) parseAddSecurityAdvisoryCommentConfig(outputMap map[string]any) *AddSecurityAdvisoryCommentConfig {
	value, exists := outputMap["add-security-advisory-comment"]
	if !exists {
		return nil
	}
	config := &AddSecurityAdvisoryCommentConfig{}
	config.Max = defaultIntStr(1)
	if configMap, ok := value.(map[string]any); ok {
		safeoutputs.ParseBase(configMap, &config.BaseSafeOutputConfig, 1)
		if footer, ok := configMap["footer"].(bool); ok {
			value := strconv.FormatBool(footer)
			config.Footer = &value
		}
	}
	return config
}

func validateSafeOutputsAddSecurityAdvisoryComment(config *SafeOutputsConfig) error {
	if config == nil || config.AddSecurityAdvisoryComment == nil {
		return nil
	}
	return validateSecurityAdvisoryAuthentication(config, "add-security-advisory-comment", &config.AddSecurityAdvisoryComment.BaseSafeOutputConfig)
}
