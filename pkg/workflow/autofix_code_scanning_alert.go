package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var autofixCodeScanningAlertLog = logger.New("workflow:autofix_code_scanning")

type AutofixCodeScanningAlertConfig = model.AutofixCodeScanningAlertConfig

// parseAutofixCodeScanningAlertConfig handles autofix-code-scanning-alert configuration
func (c *safeOutputDecoder) parseAutofixCodeScanningAlertConfig(outputMap map[string]any) *AutofixCodeScanningAlertConfig {
	if configData, exists := outputMap["autofix-code-scanning-alert"]; exists {
		autofixCodeScanningAlertLog.Print("Parsing autofix-code-scanning-alert configuration")
		addCodeScanningAutofixConfig := &AutofixCodeScanningAlertConfig{}
		addCodeScanningAutofixConfig.Max = defaultIntStr(10) // Default max is 10

		if configMap, ok := configData.(map[string]any); ok {
			// Parse common base fields with default max of 10
			safeoutputs.ParseBase(configMap, &addCodeScanningAutofixConfig.BaseSafeOutputConfig, 10)
		}

		return addCodeScanningAutofixConfig
	}

	return nil
}
