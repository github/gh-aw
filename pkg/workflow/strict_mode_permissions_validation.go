// This file contains strict mode permissions, deprecated fields, and firewall validation functions.
//
// It enforces write permission restrictions, deprecated field checks, and firewall
// requirements for workflows compiled with the --strict flag.

package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

// validateStrictPermissions refuses write permissions in strict mode
func (c *Compiler) validateStrictPermissions(frontmatter map[string]any) error {
	permissionsValue, exists := frontmatter["permissions"]
	if !exists {
		// No permissions specified is fine
		strictModeValidationLog.Printf("No permissions specified, validation passed")
		return nil
	}

	perms := permissions.NewParserFromValue(permissionsValue)

	// Check for write permissions on sensitive scopes
	writePermissions := []string{"contents", "issues", "pull-requests"}
	for _, scope := range writePermissions {
		if perms.IsAllowed(scope, "write") {
			strictModeValidationLog.Printf("Write permission validation failed: scope=%s", scope)
			return fmt.Errorf("strict mode: write permission '%s: write' is not allowed for security reasons. Use 'safe-outputs.create-issue', 'safe-outputs.create-pull-request', 'safe-outputs.add-comment', or 'safe-outputs.update-issue' to perform write operations safely. See: https://github.github.com/gh-aw/reference/safe-outputs/", scope)
		}
	}

	strictModeValidationLog.Printf("Permissions validation passed")
	return nil
}

// validateStrictDeprecatedFields refuses deprecated fields in strict mode
func (c *Compiler) validateStrictDeprecatedFields(frontmatter map[string]any) error {
	// Get the list of deprecated fields from the schema
	deprecatedFields, err := parser.GetMainWorkflowDeprecatedFields()
	if err != nil {
		strictModeValidationLog.Printf("Failed to get deprecated fields: %v", err)
		// Don't fail compilation if we can't load deprecated fields list
		return nil
	}

	// Check if any deprecated fields are present in the frontmatter
	foundDeprecated := parser.FindDeprecatedFieldsInFrontmatter(frontmatter, deprecatedFields)

	if len(foundDeprecated) > 0 {
		// Build error message with all deprecated fields
		var errorMessages []string
		for _, field := range foundDeprecated {
			message := fmt.Sprintf("Field '%s' is deprecated", field.Name)
			if field.Replacement != "" {
				message += fmt.Sprintf(". Use '%s' instead", field.Replacement)
			}
			errorMessages = append(errorMessages, message)
		}

		strictModeValidationLog.Printf("Deprecated fields found: %v", errorMessages)
		return fmt.Errorf("strict mode: deprecated fields are not allowed. %s", strings.Join(errorMessages, ". "))
	}

	strictModeValidationLog.Printf("No deprecated fields found")
	return nil
}

// validateStrictDisableXPIA refuses use of the disable-xpia-prompt feature flag in strict mode.
// Disabling XPIA (Cross-Prompt Injection Attack) protection removes the primary defense against
// prompt-injection attacks in production workflows.
func (c *Compiler) validateStrictDisableXPIA(features map[string]any) error {
	if len(features) == 0 {
		return nil
	}
	flagVal, exists := features["disable-xpia-prompt"]
	if !exists {
		return nil
	}
	// Only reject when the flag is explicitly enabled (true / non-empty string)
	enabled := false
	switch v := flagVal.(type) {
	case bool:
		enabled = v
	case string:
		enabled = v != ""
	}
	if !enabled {
		return nil
	}
	strictModeValidationLog.Printf("disable-xpia-prompt validation failed: feature flag enabled in strict mode")
	return errors.New("strict mode: 'disable-xpia-prompt: true' is not allowed because it removes XPIA (Cross-Prompt Injection Attack) protection from the workflow. This eliminates the primary defense against prompt-injection attacks. Remove the disable-xpia-prompt feature flag or set 'strict: false' to disable strict mode")
}

// validateStrictFirewall requires firewall to be enabled in strict mode for copilot and codex engines
// when network domains are provided (non-wildcard).
// In strict mode, ALL engines (regardless of LLM gateway support) disallow sandbox.agent: false.
func (c *compilerInputs) validateStrictFirewall(engineID string, networkPermissions *NetworkPermissions, sandboxConfig *SandboxConfig) error {
	if !c.effectiveStrictMode() {
		strictModeValidationLog.Printf("Strict mode disabled, skipping firewall validation")
		return nil
	}

	// In strict mode, sandbox.agent: false is not allowed for any engine as it disables the agent sandbox firewall
	if sandboxConfig != nil && sandboxConfig.Agent != nil && sandboxConfig.Agent.Disabled {
		strictModeValidationLog.Printf("sandbox.agent: false is set, refusing in strict mode")
		return (sandbox.Config{Agent: &sandbox.AgentConfig{Disabled: true}}).ValidateStrictDisabled()
	}

	// Only apply firewall validation to copilot and codex engines
	if engineID != string(constants.CopilotEngine) && engineID != string(constants.CodexEngine) {
		strictModeValidationLog.Printf("Engine '%s' does not support firewall, skipping firewall validation", engineID)
		return nil
	}

	// Skip firewall validation when agent sandbox is enabled (AWF/SRT)
	// The agent sandbox provides its own network isolation
	if isSandboxEnabled(sandboxConfig, networkPermissions) {
		strictModeValidationLog.Printf("Agent sandbox is enabled, skipping firewall validation")
		return nil
	}

	// If network permissions don't exist, that's fine (will default to "defaults")
	if networkPermissions == nil {
		strictModeValidationLog.Printf("No network permissions, skipping firewall validation")
		return nil
	}

	// Check if allowed contains "*" (unrestricted network access)
	// If it does, firewall is not required
	if slices.Contains(networkPermissions.Allowed, "*") {
		strictModeValidationLog.Printf("Wildcard '*' in allowed domains, skipping firewall validation")
		return nil
	}

	// At this point, we have network domains (or defaults) and copilot/codex engine
	// In strict mode, firewall MUST be enabled
	if networkPermissions.Firewall == nil || !networkPermissions.Firewall.Enabled {
		strictModeValidationLog.Printf("Firewall validation failed: firewall not enabled in strict mode")
		return fmt.Errorf("strict mode: firewall must be enabled for %s engine with network restrictions. The firewall should be enabled by default, but if you've explicitly disabled it with 'sandbox.agent: false', this is not allowed in strict mode for security reasons. See: https://github.github.com/gh-aw/reference/network/", engineID)
	}

	strictModeValidationLog.Printf("Firewall validation passed")
	return nil
}
