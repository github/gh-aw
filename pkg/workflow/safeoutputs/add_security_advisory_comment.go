package safeoutputs

import (
	"strconv"

	"github.com/github/gh-aw/pkg/workflow/model"
)

func (c *safeOutputDecoder) parseAddSecurityAdvisoryCommentConfig(outputMap map[string]any) *model.AddSecurityAdvisoryCommentConfig {
	value, exists := outputMap["add-security-advisory-comment"]
	if !exists {
		return nil
	}
	config := &model.AddSecurityAdvisoryCommentConfig{}
	config.Max = DefaultIntStr(1)
	if configMap, ok := value.(map[string]any); ok {
		ParseBase(configMap, &config.BaseSafeOutputConfig, 1)
		if footer, ok := configMap["footer"].(bool); ok {
			value := strconv.FormatBool(footer)
			config.Footer = &value
		}
	}
	return config
}
