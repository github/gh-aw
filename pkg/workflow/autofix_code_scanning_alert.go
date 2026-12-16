package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var autofixCodeScanningAlertLog = logger.New("workflow:autofix_code_scanning")

type AutofixCodeScanningAlertConfig = model.AutofixCodeScanningAlertConfig

// parseAutofixCodeScanningAlertConfig handles autofix-code-scanning-alert configuration
func (c *Compiler) parseAutofixCodeScanningAlertConfig(outputMap map[string]any) *AutofixCodeScanningAlertConfig {
	if configData, exists := outputMap["autofix-code-scanning-alert"]; exists {
		autofixCodeScanningAlertLog.Print("Parsing autofix-code-scanning-alert configuration")
		addCodeScanningAutofixConfig := &AutofixCodeScanningAlertConfig{}
		addCodeScanningAutofixConfig.Max = defaultIntStr(10) // Default max is 10

		if configMap, ok := configData.(map[string]any); ok {
			// Parse common base fields with default max of 10
			c.parseBaseSafeOutputConfig(configMap, &addCodeScanningAutofixConfig.BaseSafeOutputConfig, 10)
		}

		return addCodeScanningAutofixConfig
	}

	return nil
}
