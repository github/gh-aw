package workflow

import (
	"errors"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var engineFirewallSupportLog = logger.New("workflow:engine_firewall_support")

// hasNetworkRestrictions checks if the workflow has network restrictions defined
// Network restrictions exist if:
// - network.allowed has domains specified (non-empty list) AND it's not just "defaults"
// - network.blocked has domains specified (non-empty list)
func hasNetworkRestrictions(networkPermissions *NetworkPermissions) bool {
	if networkPermissions == nil {
		return false
	}

	// Blocked domains always restrict access, including when allowed is defaults.
	if len(networkPermissions.Blocked) > 0 {
		return true
	}

	// If allowed domains are specified and it's not just the defaults ecosystem, we have restrictions
	if len(networkPermissions.Allowed) > 0 {
		// Check if it's ONLY "defaults" (which means use default ecosystem, not a restriction)
		if len(networkPermissions.Allowed) == 1 && slices.Contains(networkPermissions.Allowed, "defaults") {
			return false
		}
		return true
	}

	// Empty allowed list [] means deny-all, which is a restriction
	if networkPermissions.ExplicitlyDefined && len(networkPermissions.Allowed) == 0 {
		return true
	}

	return false
}

// checkNetworkSupport validates that the selected engine supports network restrictions
// when network restrictions are defined in the workflow
func checkNetworkSupport(report *diagnostics.Reporter, strict bool, engine CodingAgentEngine, networkPermissions *NetworkPermissions) error {
	engineFirewallSupportLog.Printf("Checking network support: engine=%s, strict_mode=%t", engine.GetID(), strict)

	// First, check for explicit firewall disable
	if err := checkFirewallDisable(report, strict, networkPermissions); err != nil {
		return err
	}

	// Check if network restrictions exist
	if !hasNetworkRestrictions(networkPermissions) {
		engineFirewallSupportLog.Print("No network restrictions defined, skipping validation")
		// No restrictions, no validation needed
		return nil
	}

	engineFirewallSupportLog.Printf("Engine supports firewall: %s", engine.GetID())
	return nil
}

// checkFirewallDisable validates firewall: "disable" configuration
// - Warning if allowed != * (unrestricted)
// - Error in strict mode if allowed is not *
func checkFirewallDisable(report *diagnostics.Reporter, strict bool, networkPermissions *NetworkPermissions) error {
	if networkPermissions == nil || networkPermissions.Firewall == nil {
		return nil
	}

	// Check if firewall is explicitly disabled
	if !networkPermissions.Firewall.Enabled {
		// Check if network has restrictions (allowed list specified with domains)
		hasRestrictions := len(networkPermissions.Allowed) > 0

		if hasRestrictions {
			message := "Firewall is disabled but network restrictions are specified (network.allowed). Network may not be properly sandboxed."

			if strict {
				// In strict mode, this is an error
				return errors.New("strict mode: cannot disable firewall when network restrictions (network.allowed) are set")
			}

			// In non-strict mode, emit a warning
			report.Warning(console.FormatWarningMessage(message))
		}
	}

	return nil
}

func firewallLogsDirectory(arcDind bool) string {
	// ARC/DinD's daemon cannot see /tmp/gh-aw. Neither env nor with expands shell variables.
	if arcDind {
		return constants.AWFProxyLogsDirExpr
	}
	return constants.AWFProxyLogsDir.String()
}

func generateSquidLogsUploadStep(workflowName, pin string, arcDind bool) actions.ActionStep {
	step := actions.ActionStep{Uses: pin}
	step.Name = "Upload Firewall Logs"
	step.If = actions.Context("always()")
	step.ContinueOnError = actions.Boolean(true)
	step.SetWith("name", actions.Literal("firewall-logs-"+strings.ToLower(SanitizeWorkflowName(workflowName))))
	step.SetWith("path", actions.Literal(firewallLogsDirectory(arcDind)+"/"))
	step.SetWith("if-no-files-found", actions.Literal("ignore"))
	return step
}

func generateFirewallLogParsingStep(agent *AgentSandboxConfig, arcDind, hypervisorEnclaves bool) actions.RunStep {
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/print_firewall_logs.sh"`}
	step.Name = "Print firewall logs"
	step.If = actions.Context("always()")
	step.ContinueOnError = actions.Boolean(true)
	step.SetEnv("AWF_LOGS_DIR", actions.Literal(firewallLogsDirectory(arcDind)))
	// Rootless AWF needs non-interactive sudo with a non-sudo chmod fallback.
	profile := activeSandboxProfile(agent)
	if profile.isolateSidecars(runPhaseAgent) && profile.Rootless && !hypervisorEnclaves {
		step.Run += " --rootless"
	}
	return step
}

// defaultGetSquidLogsSteps returns the steps for uploading and parsing Squid logs after
// secret redaction. It is shared across engines (Claude, Codex, Copilot) whose
// GetSquidLogsSteps implementations are otherwise identical save for the logger used.
func defaultGetSquidLogsSteps(run *EngineRun, debugLog *logger.Logger) []GitHubActionStep {
	if !runFirewallEnabled(run) {
		debugLog.Print("Firewall disabled, skipping Squid logs upload")
		return nil
	}
	debugLog.Printf("Adding Squid logs upload and parsing steps for workflow: %s", run.Name())
	arcDind := isArcDindTopology(run)
	pins := actionPinServices{}
	pin := pins.cachedActionPin("actions/upload-artifact", pins.runPinContext(run))
	return []GitHubActionStep{
		workflowyaml.EngineStep(generateSquidLogsUploadStep(run.Name(), pin, arcDind)),
		workflowyaml.EngineStep(generateFirewallLogParsingStep(getAgentConfig(run), arcDind, hasCloudHypervisorEnclaves(run))),
	}
}
