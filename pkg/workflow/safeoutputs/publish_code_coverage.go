package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var publishCodeCoverageLog = logger.New("workflow:publish_code_coverage")

// defaultCodeCoverageWaitForProcessingTimeout is the default number of seconds
// actions/upload-code-coverage waits for GitHub to finish processing an upload
// before failing the step. Matches the action's own documented default.
const defaultCodeCoverageWaitForProcessingTimeout = 160

// parseUploadCodeCoverageConfig handles upload-code-coverage configuration
func (c *safeOutputDecoder) parseUploadCodeCoverageConfig(outputMap map[string]any) *model.UploadCodeCoverageConfig {
	configData, exists := outputMap["upload-code-coverage"]
	if !exists {
		return nil
	}

	// Explicit false disables upload-code-coverage (e.g. when passed via import-inputs)
	if b, ok := configData.(bool); ok && !b {
		publishCodeCoverageLog.Print("upload-code-coverage explicitly set to false, skipping")
		return nil
	}

	publishCodeCoverageLog.Print("Parsing upload-code-coverage configuration")
	trueVal := true
	config := &model.UploadCodeCoverageConfig{
		FailOnError:              &trueVal,
		WaitForProcessingTimeout: defaultCodeCoverageWaitForProcessingTimeout,
	}

	if configMap, ok := configData.(map[string]any); ok {
		if target, ok := configMap["target-ref"].(string); ok {
			config.TargetRef = target
		}
		if failOnError, exists := configMap["fail-on-error"]; exists {
			if b, ok := failOnError.(bool); ok {
				config.FailOnError = &b
			}
		}

		if timeout, exists := configMap["wait-for-processing-timeout"]; exists {
			if timeoutInt, ok := typeutil.ParseIntValue(timeout); ok && timeoutInt >= 0 {
				config.WaitForProcessingTimeout = timeoutInt
			}
		}

		// Parse common base fields with default max of 1 (single coverage report per run)
		ParseBase(configMap, &config.BaseSafeOutputConfig, 1)
	} else if configData == nil {
		// Handle null case ("upload-code-coverage:" with no value): use defaults, max 1
		config.Max = DefaultIntStr(1)
	}

	publishCodeCoverageLog.Printf("Parsed upload-code-coverage config: fail_on_error=%v, wait_for_processing_timeout=%d",
		*config.FailOnError, config.WaitForProcessingTimeout)
	return config
}
