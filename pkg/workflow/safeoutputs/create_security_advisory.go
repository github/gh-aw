package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

func (c *safeOutputDecoder) parseCreateSecurityAdvisoryConfig(outputMap map[string]any) *model.CreateSecurityAdvisoryConfig {
	value, exists := outputMap["create-security-advisory"]
	if !exists {
		return nil
	}
	config := &model.CreateSecurityAdvisoryConfig{}
	config.Max = DefaultIntStr(1)
	if configMap, ok := value.(map[string]any); ok {
		ParseBase(configMap, &config.BaseSafeOutputConfig, 1)
	}
	return config
}
