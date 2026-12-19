package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var createCheckRunLog = logger.New("workflow:create_check_run")

type CreateCheckRunOutputConfig = model.CreateCheckRunOutputConfig

type CreateCheckRunConfig = model.CreateCheckRunConfig

// parseCreateCheckRunConfig handles create-check-run configuration
func (c *safeOutputDecoder) parseCreateCheckRunConfig(outputMap map[string]any) *CreateCheckRunConfig {
	if _, exists := outputMap["create-check-run"]; !exists {
		return nil
	}

	createCheckRunLog.Print("Parsing create-check-run configuration")
	configData := outputMap["create-check-run"]
	checkRunConfig := &CreateCheckRunConfig{}

	if configMap, ok := configData.(map[string]any); ok {
		// Parse name
		if name, exists := configMap["name"]; exists {
			if nameStr, ok := name.(string); ok {
				checkRunConfig.Name = nameStr
				createCheckRunLog.Printf("Using custom check run name: %s", nameStr)
			}
		}

		// Parse target (optional PR targeting mode)
		if targetStr := extractTargetFromMap(configMap, createCheckRunLog); targetStr != "" {
			checkRunConfig.Target = targetStr
			createCheckRunLog.Printf("Using check run target: %s", targetStr)
		}

		// Parse optional output defaults block
		if outputVal, exists := configMap["output"]; exists {
			if outputConfigMap, ok := outputVal.(map[string]any); ok {
				outputCfg := &CreateCheckRunOutputConfig{}
				if title, ok := outputConfigMap["title"].(string); ok {
					outputCfg.Title = title
					createCheckRunLog.Printf("Using config output.title: %q", title)
				}
				if summary, ok := outputConfigMap["summary"].(string); ok {
					outputCfg.Summary = summary
					createCheckRunLog.Printf("Using config output.summary (len=%d)", len(summary))
				}
				checkRunConfig.Output = outputCfg
			}
		}

		// Parse common base fields with default max of 1
		safeoutputs.ParseBase(configMap, &checkRunConfig.BaseSafeOutputConfig, 1)
	} else {
		// If configData is nil or not a map (e.g., "create-check-run:" with no value),
		// still set the default max of 1
		createCheckRunLog.Print("No config map provided, using defaults (max=1)")
		checkRunConfig.Max = defaultIntStr(1)
	}

	createCheckRunLog.Printf("Parsed create-check-run config: name=%q", checkRunConfig.Name)
	return checkRunConfig
}
