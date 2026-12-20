package safeoutputs

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var publishAssetsLog = logger.New("workflow:publish_assets")

func IsGitHubExpression(value string) bool {
	_, ok := actionslanguageservice.WrappedExpression(value)
	return ok
}

func normalizeAllowedExtension(extension string) string {
	trimmed := strings.TrimSpace(extension)
	if trimmed == "" {
		return ""
	}
	if IsGitHubExpression(trimmed) {
		return trimmed
	}
	normalized := strings.ToLower(trimmed)
	if !strings.HasPrefix(normalized, ".") {
		normalized = "." + normalized
	}
	return normalized
}

// parseUploadAssetConfig handles upload-asset configuration
func (c *safeOutputDecoder) parseUploadAssetConfig(outputMap map[string]any) *model.UploadAssetsConfig {
	if configData, exists := outputMap["upload-asset"]; exists {
		// Explicit false disables upload-asset (e.g. when passed via import-inputs)
		if b, ok := configData.(bool); ok && !b {
			publishAssetsLog.Print("upload-asset explicitly set to false, skipping")
			return nil
		}
		publishAssetsLog.Print("Parsing upload-asset configuration")
		config := &model.UploadAssetsConfig{
			BranchName: "assets/${{ github.workflow }}", // Default branch name
			MaxSizeKB:  10240,                           // Default 10MB
			AllowedExts: []string{
				// Default set of extensions as specified in problem statement
				".png",
				".jpg",
				".jpeg",
			},
		}

		if configMap, ok := configData.(map[string]any); ok {
			// Parse branch
			if branchName, exists := configMap["branch"]; exists {
				if branchNameStr, ok := branchName.(string); ok {
					config.BranchName = branchNameStr
				}
			}

			// Parse max-size
			if maxSize, exists := configMap["max-size"]; exists {
				if maxSizeInt, ok := typeutil.ParseIntValue(maxSize); ok && maxSizeInt > 0 {
					config.MaxSizeKB = maxSizeInt
				}
			}

			// Parse allowed-exts
			if allowedExts, exists := configMap["allowed-exts"]; exists {
				if allowedExtsArray, ok := allowedExts.([]any); ok {
					var extStrings []string
					seen := make(map[string]struct{})
					for _, ext := range allowedExtsArray {
						if extStr, ok := ext.(string); ok {
							normalized := normalizeAllowedExtension(extStr)
							if normalized == "" {
								continue
							}
							if _, exists := seen[normalized]; exists {
								continue
							}
							seen[normalized] = struct{}{}
							extStrings = append(extStrings, normalized)
						}
					}
					if len(extStrings) > 0 {
						config.AllowedExts = extStrings
					}
				}
			}

			// Parse common base fields with default max of 0 (no limit)
			ParseBase(configMap, &config.BaseSafeOutputConfig, 0)
			publishAssetsLog.Printf("Parsed upload-asset config: branch=%s, max_size_kb=%d, allowed_exts=%d", config.BranchName, config.MaxSizeKB, len(config.AllowedExts))
		} else if configData == nil {
			// Handle null case: create config with defaults
			publishAssetsLog.Print("Using default upload-asset configuration")
			return config
		}

		return config
	}

	return nil
}
