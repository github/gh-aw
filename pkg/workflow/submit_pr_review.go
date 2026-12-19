package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var submitPRReviewLog = logger.New("workflow:submit_pr_review")

type SubmitPullRequestReviewConfig = model.SubmitPullRequestReviewConfig

// parseSubmitPullRequestReviewConfig handles submit-pull-request-review configuration
func (c *safeOutputDecoder) parseSubmitPullRequestReviewConfig(outputMap map[string]any) *SubmitPullRequestReviewConfig {
	if _, exists := outputMap["submit-pull-request-review"]; !exists {
		submitPRReviewLog.Printf("Configuration not found")
		return nil
	}

	submitPRReviewLog.Printf("Parsing submit PR review configuration")

	configData := outputMap["submit-pull-request-review"]
	config := &SubmitPullRequestReviewConfig{}

	if configMap, ok := configData.(map[string]any); ok {
		config.RequireFreshSnapshot, _ = configMap["require-fresh-snapshot"].(bool)
		// Parse common base fields with default max of 1
		safeoutputs.ParseBase(configMap, &config.BaseSafeOutputConfig, 1)

		// Parse target config (target, target-repo, allowed-repos)
		// Uses parseTargetRepoWithValidation to disallow wildcard "*" for target-repo
		if targetStr := extractTargetFromMap(configMap, submitPRReviewLog); targetStr != "" {
			config.Target = targetStr
		}

		targetRepoSlug, isInvalid := parseTargetRepoWithValidation(configMap)
		if isInvalid {
			return nil // Invalid configuration, return nil to cause validation error
		}
		config.TargetRepoSlug = targetRepoSlug
		config.AllowedRepos = ParseStringArrayFromConfig(configMap, "allowed-repos", submitPRReviewLog)

		// Parse footer configuration (string: "always"/"none"/"if-body", or bool for backward compat)
		if footer, exists := configMap["footer"]; exists {
			switch f := footer.(type) {
			case string:
				// Validate string values: "always", "none", "if-body"
				if f == "always" || f == "none" || f == "if-body" {
					config.Footer = &f
					submitPRReviewLog.Printf("Footer control: %s", f)
				} else {
					submitPRReviewLog.Printf("Invalid footer value: %s (must be 'always', 'none', or 'if-body')", f)
				}
			case bool:
				// Map boolean to string: true -> "always", false -> "none"
				var footerStr string
				if f {
					footerStr = "always"
				} else {
					footerStr = "none"
				}
				config.Footer = &footerStr
				submitPRReviewLog.Printf("Footer control (mapped from bool): %s", footerStr)
			}
		}

		// Parse allowed-events configuration
		if allowedEvents, exists := configMap["allowed-events"]; exists {
			eventsSlice, ok := allowedEvents.([]any)
			if !ok {
				submitPRReviewLog.Printf("Invalid allowed-events configuration: must be a list of review event types")
				return nil
			}

			validEvents := map[string]struct {
			}{"APPROVE": {}, "COMMENT": {}, "REQUEST_CHANGES": {}}
			for _, e := range eventsSlice {
				if eventStr, ok := e.(string); ok {
					upper := strings.ToUpper(eventStr)
					if setutil.Contains(validEvents, upper) {
						config.AllowedEvents = append(config.AllowedEvents, upper)
					} else {
						submitPRReviewLog.Printf("Ignoring invalid allowed-events value: %s", eventStr)
					}
				}
			}

			if len(config.AllowedEvents) == 0 {
				submitPRReviewLog.Printf("Invalid allowed-events configuration: at least one valid event type is required when allowed-events is specified")
				return nil
			}
		}

		if supersedeOlderReviews, exists := configMap["supersede-older-reviews"]; exists {
			if supersedeEnabled, ok := supersedeOlderReviews.(bool); ok {
				config.SupersedeOlderReviews = supersedeEnabled
			} else {
				submitPRReviewLog.Printf("Invalid supersede-older-reviews value: must be a boolean")
			}
		}

		if commitId, exists := configMap["commit-id"]; exists {
			if commitIdStr, ok := commitId.(string); ok {
				config.CommitId = commitIdStr
			}
		}

		submitPRReviewLog.Printf("Parsed submit-pull-request-review config: max=%d, target=%s, target_repo=%s, allowed_events=%v, supersede_older_reviews=%t", templatableIntValue(config.Max), config.Target, config.TargetRepoSlug, config.AllowedEvents, config.SupersedeOlderReviews)
	} else {
		// If configData is nil or not a map, set the default max
		config.Max = defaultIntStr(1)
	}

	return config
}
