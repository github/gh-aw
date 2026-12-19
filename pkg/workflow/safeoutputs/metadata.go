package safeoutputs

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/model"
)

// ToolsMeta is the structure written to tools_meta.json at compile time and read
// by generate_safe_outputs_tools.cjs at runtime. It avoids inlining the entire
// safe_outputs_tools.json into the compiled workflow YAML.
type ToolsMeta struct {
	// DescriptionSuffixes maps tool name → constraint text to append to the base description.
	// Example: " CONSTRAINTS: Maximum 5 issue(s) can be created."
	DescriptionSuffixes map[string]string `json:"description_suffixes"`
	// RepoParams maps tool name → "repo" inputSchema property definition, only present
	// when allowed-repos or a wildcard target-repo is configured for that tool.
	RepoParams map[string]map[string]any `json:"repo_params"`
	// DynamicTools contains tool definitions for custom safe-jobs, dispatch_workflow
	// targets, and call_workflow targets. These are workflow-specific and cannot be
	// derived from the static safe_outputs_tools.json at runtime.
	DynamicTools    []map[string]any `json:"dynamic_tools"`
	WorkQueueScoped bool             `json:"work_queue_scoped,omitempty"`
	// RequiredFieldRemovals maps tool name → list of field names to remove from the
	// inputSchema.required array. Used when a field that is required in the static
	// safe_outputs_tools.json should be optional for this specific workflow (e.g. when
	// allow-body: false is configured for close_discussion or close_issue).
	RequiredFieldRemovals map[string][]string `json:"required_field_removals,omitempty"`
	// RequiredFieldAdditions maps tool name → list of field names to add to the
	// inputSchema.required array. Used when a field that is optional in the static
	// safe_outputs_tools.json should be required for this specific workflow.
	RequiredFieldAdditions map[string][]string `json:"required_field_additions,omitempty"`
	// PropertyInjections maps tool name → property name → full JSON Schema property definition.
	// Used when a property should be injected into a tool's inputSchema at runtime based on
	// workflow configuration (e.g., a state_reason enum restricted to configured values).
	// If the property already exists in the static schema its definition is replaced;
	// otherwise it is added as a new optional property.
	PropertyInjections map[string]map[string]any `json:"property_injections,omitempty"`
	// ItemSchemas maps tool name → array property name → narrowed item schema.
	ItemSchemas map[string]map[string]map[string]any `json:"item_schemas,omitempty"`
}

// computeRequiredFieldRemovals returns a map of tool name → required fields to remove
// based on the safe-outputs configuration. Currently handles allow-body: false for
// close_discussion and close_issue.
func computeRequiredFieldRemovals(safeOutputs *model.SafeOutputsConfig) map[string][]string {
	removals := make(map[string][]string)
	if safeOutputs == nil {
		return removals
	}
	if safeOutputs.CloseDiscussions != nil && safeOutputs.CloseDiscussions.AllowBody != nil && !*safeOutputs.CloseDiscussions.AllowBody {
		removals["close_discussion"] = []string{"body"}
	}
	if safeOutputs.CloseIssues != nil && safeOutputs.CloseIssues.AllowBody != nil && !*safeOutputs.CloseIssues.AllowBody {
		removals["close_issue"] = []string{"body"}
	}
	return removals
}

// computeRequiredFieldAdditions returns a map of tool name → required fields to add
// based on the safe-outputs configuration.
func computeRequiredFieldAdditions(safeOutputs *model.SafeOutputsConfig) map[string][]string {
	additions := make(map[string][]string)
	if safeOutputs == nil {
		return additions
	}
	if safeOutputs.CreateIssues != nil && safeOutputs.CreateIssues.RequireTemporaryID {
		additions["create_issue"] = []string{"temporary_id"}
	}
	if safeOutputs.CreateIssueArtifact != nil && safeOutputs.CreateIssueArtifact.Target == "*" {
		additions["create_issue_artifact"] = []string{"issue_number"}
	}
	if cfg := safeOutputs.CreatePullRequestArtifact; cfg != nil {
		if cfg.Target == "*" {
			additions["create_pull_request_artifact"] = []string{"pull_request_number"}
		}
		// Omitting the type defaults to generic, which an HTML-only policy disallows.
		if len(cfg.AllowedTypes) == 1 && cfg.AllowedTypes[0] == "embedded_html" {
			additions["create_pull_request_artifact"] = append(additions["create_pull_request_artifact"], "artifact_type")
		}
	}
	if safeOutputs.CreatePullRequests != nil && safeOutputs.CreatePullRequests.RequireTemporaryID {
		additions["create_pull_request"] = []string{"temporary_id"}
	}
	issueIntentRequiredFields := []string{"rationale", "confidence"}
	if safeOutputs.SetIssueType != nil && IssueIntentRequired(safeOutputs.SetIssueType.IssueIntent) {
		additions["set_issue_type"] = issueIntentRequiredFields
	}
	if safeOutputs.SetIssueField != nil && IssueIntentRequired(safeOutputs.SetIssueField.IssueIntent) {
		additions["set_issue_field"] = issueIntentRequiredFields
	}
	if safeOutputs.CloseIssues != nil && IssueIntentRequired(safeOutputs.CloseIssues.IssueIntent) {
		additions["close_issue"] = issueIntentRequiredFields
	}
	if safeOutputs.AssignToUser != nil && IssueIntentRequired(safeOutputs.AssignToUser.IssueIntent) {
		additions["assign_to_user"] = issueIntentRequiredFields
	}
	if safeOutputs.AssignToAgent != nil && IssueIntentRequired(safeOutputs.AssignToAgent.IssueIntent) {
		additions["assign_to_agent"] = issueIntentRequiredFields
	}
	if safeOutputs.SubmitPullRequestReview != nil && len(safeOutputs.SubmitPullRequestReview.AllowedEvents) > 0 {
		if !slices.Contains(safeOutputs.SubmitPullRequestReview.AllowedEvents, "COMMENT") {
			additions["submit_pull_request_review"] = []string{"event"}
		}
	}
	return additions
}

func IssueIntentRequired(issueIntent *bool) bool {
	return issueIntent != nil && *issueIntent
}

// computePropertyInjections returns a map of tool name → property name → property schema
// for properties that must be injected into the tool schema based on workflow configuration.
//
// Currently handles close_issue state_reason:
//   - Omitted config (no state-reason): inject state_reason with all three supported values.
//   - List config (state-reason: [...]): inject state_reason with the configured subset.
//   - Scalar config (state-reason: "..."): no injection (fixed reason, agent cannot choose).
//
//nolint:largefunc // Property injection cases are intentionally kept together.
func computePropertyInjections(safeOutputs *model.SafeOutputsConfig) map[string]map[string]any {
	injections := make(map[string]map[string]any)
	if safeOutputs == nil {
		return injections
	}
	if safeOutputs.CloseIssues != nil {
		c := safeOutputs.CloseIssues
		// Scalar config: agent cannot change state_reason; do not expose the field.
		if c.StateReason == "" {
			// List or omitted: expose state_reason with the permitted enum.
			enumValues := c.AllowedStateReason
			if len(enumValues) == 0 {
				enumValues = CloseIssueStateReasonValues
			} else {
				// Validate each configured value against the supported API values so that
				// invalid strings (e.g. "done", "wontfix") are caught at compile time rather
				// than producing a GitHub API 422 at runtime.
				supported := make(map[string]struct{}, len(CloseIssueStateReasonValues))
				for _, v := range CloseIssueStateReasonValues {
					supported[v] = struct{}{}
				}
				valid := make([]string, 0, len(enumValues))
				for _, v := range enumValues {
					if _, ok := supported[v]; ok {
						valid = append(valid, v)
					} else {
						safeOutputsConfigLog.Printf("Warning: allowed-state-reason value %q is not a supported GitHub API value; valid values: %v", v, CloseIssueStateReasonValues)
					}
				}
				if len(valid) == 0 {
					// All values were invalid; fall back to the full set so that compilation
					// succeeds, relying on schema validation to have already warned the author.
					safeOutputsConfigLog.Printf("Warning: all allowed-state-reason values were invalid; falling back to full supported set")
					valid = CloseIssueStateReasonValues
				}
				enumValues = valid
			}
			injections["close_issue"] = map[string]any{
				"state_reason": map[string]any{
					"type":        "string",
					"enum":        enumValues,
					"description": "Optional closing state reason. Omit to use the configured default. Select 'duplicate' together with 'duplicate_of' to mark a native duplicate relationship.",
				},
			}
		}
	}

	if cfg := safeOutputs.CreatePullRequestArtifact; cfg != nil && len(cfg.AllowedTypes) == 1 {
		injections["create_pull_request_artifact"] = map[string]any{
			"artifact_type": map[string]any{
				"type":        "string",
				"enum":        cfg.AllowedTypes,
				"description": "Artifact type restricted by allowed-types to " + cfg.AllowedTypes[0] + ".",
			},
		}
	}

	// submit_pull_request_review event: when allowed-events restricts the set of review
	// decisions, narrow the tool schema's event enum to match so the agent cannot select
	// an event that runtime policy will reject. This retains runtime enforcement as
	// defense in depth while preventing the doomed call in the first place.
	if safeOutputs.SubmitPullRequestReview != nil && len(safeOutputs.SubmitPullRequestReview.AllowedEvents) > 0 {
		allowedEvents := safeOutputs.SubmitPullRequestReview.AllowedEvents
		injections["submit_pull_request_review"] = map[string]any{
			"event": map[string]any{
				"type":        "string",
				"enum":        allowedEvents,
				"description": "Review decision. Restricted by allowed-events configuration to: " + strings.Join(allowedEvents, ", ") + ".",
				"x-synonyms":  []string{"action"},
			},
		}
	}

	if safeOutputs.DataEnabled {
		dataProperty := map[string]any{"$ref": "#/0/inputSchema/$defs/structured_data"}
		if safeOutputs.NormalizedDataSchema != nil {
			dataProperty = safeOutputs.NormalizedDataSchema
		}
		for _, typeName := range DataSchemaBodyTypes {
			if injections[typeName] == nil {
				injections[typeName] = make(map[string]any)
			}
			injections[typeName]["data"] = dataProperty
		}
	}

	return injections
}

// NewToolsMeta derives schema overrides. The compiler supplies dynamic tools,
// normalized item schemas and queue scope after resolving workflow inputs.
func NewToolsMeta(cfg *model.SafeOutputsConfig) ToolsMeta {
	return ToolsMeta{
		DescriptionSuffixes: map[string]string{}, RepoParams: map[string]map[string]any{}, DynamicTools: []map[string]any{},
		RequiredFieldRemovals: computeRequiredFieldRemovals(cfg), RequiredFieldAdditions: computeRequiredFieldAdditions(cfg), PropertyInjections: computePropertyInjections(cfg),
	}
}

func RepoParameter(targetConfig *model.SafeOutputTargetConfig) map[string]any {
	if targetConfig == nil || (len(targetConfig.AllowedRepos) == 0 && targetConfig.TargetRepoSlug != "*") {
		return nil
	}
	// Build repo parameter description
	var repoDescription string
	if targetConfig.TargetRepoSlug == "*" {
		repoDescription = "Target repository for this operation in 'owner/repo' format. Any repository can be targeted."
	} else if targetConfig.TargetRepoSlug != "" {
		repoDescription = fmt.Sprintf("Target repository for this operation in 'owner/repo' format. Default is %q. Must be the target-repo or in the allowed-repos list.", targetConfig.TargetRepoSlug)
	} else {
		repoDescription = "Target repository for this operation in 'owner/repo' format. Must be the target-repo or in the allowed-repos list."
	}

	return map[string]any{"type": "string", "description": repoDescription}
}
