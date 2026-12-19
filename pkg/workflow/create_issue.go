package workflow

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var createIssueLog = logger.New("workflow:create_issue")

const defaultMaxIssueArtifactSize = model.DefaultMaxIssueArtifactSize

var issueArtifactSizePattern = regexp.MustCompile(`(?i)^\s*([0-9]+(?:\.[0-9]+)?)\s*(b|k(?:i?b)?|m(?:i?b)?|g(?:i?b)?|t(?:i?b)?)?\s*$`)

type CreateIssuesConfig = model.CreateIssuesConfig

// parseCreateIssuesConfig handles create-issue configuration
func (c *safeOutputDecoder) parseCreateIssuesConfig(outputMap map[string]any) *CreateIssuesConfig {
	if enabled, ok := outputMap["create-issue"].(bool); ok && !enabled {
		return nil
	}

	if configMap, ok := outputMap["create-issue"].(map[string]any); ok {
		if size, ok := configMap["max-issue-artifact-size"].(string); ok {
			bytes, err := parseIssueArtifactSize(size)
			if err != nil {
				return &CreateIssuesConfig{ArtifactSizeParseError: fmt.Errorf("safe-outputs.create-issue.max-issue-artifact-size: %w", err)}
			}
			configMap["max-issue-artifact-size"] = bytes
		}
	}

	return parseCreateEntityConfig(
		outputMap,
		"create-issue",
		CreateParseOptions{
			BoolFields:    []string{"close-older-issues", "group", "footer", "group-by-day"},
			IntFields:     []string{"max"},
			HandleExpires: true,
		},
		createIssueLog,
		func(err error) *CreateIssuesConfig {
			createIssueLog.Printf("Failed to unmarshal config: %v", err)
			// For backward compatibility, handle nil/empty config
			return &CreateIssuesConfig{}
		},
		func(configData map[string]any) bool {
			coerceStringOrArrayFields(configData, []string{"assignees"}, createIssueLog)
			return true
		},
		func(configData map[string]any, config *CreateIssuesConfig, expiresDisabled bool) {
			config.Enabled = closeOlderEnabledFromConfigData(configData, "close-older-issues")

			// Set default max if not specified
			if config.Max == nil {
				config.Max = defaultIntStr(1)
			}

			// Log expires if configured or explicitly disabled
			if expiresDisabled {
				createIssueLog.Print("Issue expiration explicitly disabled")
			} else if config.Expires > 0 {
				createIssueLog.Printf("Issue expiration configured: %d hours", config.Expires)
			}
		},
	)
}

// parseIssueArtifactSize uses exact decimal arithmetic so fractional bytes and
// oversized values cannot be silently rounded into a different limit.
func parseIssueArtifactSize(size string) (int, error) {
	matches := issueArtifactSizePattern.FindStringSubmatch(size)
	if len(size) > 64 || len(matches) != 3 {
		return 0, fmt.Errorf("invalid size %q; use a positive byte count or a size such as 512kb, 1mb, or 1.5mb", size)
	}
	amount, ok := new(big.Rat).SetString(matches[1]) //nolint:uncheckedsliceindex // Match length is checked above.
	if !ok {
		return 0, fmt.Errorf("invalid size %q", size)
	}
	multiplier := int64(1)
	switch strings.ToUpper(matches[2]) { //nolint:uncheckedsliceindex // Match length is checked above.
	case "K", "KB", "KIB":
		multiplier = 1 << 10
	case "M", "MB", "MIB":
		multiplier = 1 << 20
	case "G", "GB", "GIB":
		multiplier = 1 << 30
	case "T", "TB", "TIB":
		multiplier = 1 << 40
	}
	amount.Mul(amount, new(big.Rat).SetInt64(multiplier))
	maxBytes := min(int64(^uint(0)>>1), int64(1<<53-1))
	if !amount.IsInt() || amount.Sign() <= 0 || amount.Cmp(new(big.Rat).SetInt64(maxBytes)) > 0 {
		return 0, fmt.Errorf("size %q must resolve to a positive whole byte count no greater than %d", size, maxBytes)
	}
	return int(amount.Num().Int64()), nil
}

// hasCopilotAssignee checks if "copilot" is in the assignees list
func hasCopilotAssignee(assignees []string) bool {
	return slices.Contains(assignees, "copilot")
}
