// This file contains strict mode sandbox customization validation.
//
// It enforces that internal-only sandbox fields (AWF agent customization and
// MCP gateway customization) cannot be configured when strict mode is enabled.

package workflow

// validateStrictSandboxCustomization refuses internal sandbox customization fields in strict mode.
//
// The following fields are considered internal implementation/debugging details and
// are not allowed in strict mode:
//   - sandbox.agent.command, sandbox.agent.args, sandbox.agent.env  (AWF customization)
//   - sandbox.mcp.container, sandbox.mcp.version, sandbox.mcp.entrypoint,
//     sandbox.mcp.args, sandbox.mcp.entrypoint-args  (MCP gateway customization)
//
// A sandbox.agent object without an explicit 'id' is explicitly set to AWF in strict mode.
func (c *Compiler) validateStrictSandboxCustomization(sandboxConfig *SandboxConfig) error {
	if sandboxConfig == nil {
		return nil
	}

	if !c.strictMode {
		strictModeValidationLog.Printf("Strict mode disabled, skipping sandbox customization validation")
		return nil
	}

	if agent := sandboxConfig.Agent; agent != nil {
		// In strict mode, if sandbox.agent has no id/type set, explicitly default it to AWF
		// so the sandbox configuration is always unambiguous.
		if !agent.Disabled && !isSupportedSandboxType(getAgentType(agent)) {
			strictModeValidationLog.Printf("sandbox.agent has no id/type in strict mode, defaulting to awf")
			agent.Type = SandboxTypeAWF
		}
	}

	if err := sandboxSliceFromConfig(sandboxConfig).ValidateStrictCustomization(); err != nil {
		return err
	}

	strictModeValidationLog.Printf("Sandbox customization validation passed")
	return nil
}
