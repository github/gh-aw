// This file provides network firewall validation functions for agentic workflow compilation.
//
// This file contains domain-specific validation functions for network firewall configuration:
//   - validateNetworkFirewallConfig() - Validates firewall configuration dependencies
//   - validateNetworkAllowedDomains() - Validates the allowed domains in network configuration
//   - validateDomainPattern() - Validates a single domain pattern
//   - isEcosystemIdentifier() - Checks if a string is an ecosystem identifier
//
// These validation functions are organized in a dedicated file following the validation
// architecture pattern where domain-specific validation belongs in domain validation files.
// See validation.go for the complete validation architecture documentation.

package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
)

var networkFirewallValidationLog = logger.New("workflow:network_firewall_validation")

// validateNetworkFirewallConfig validates network firewall configuration dependencies
// Returns an error if the configuration is invalid
func validateNetworkFirewallConfig(networkPermissions *NetworkPermissions) error {
	if err := network.ValidateFirewall(networkPermissions); err != nil {
		networkFirewallValidationLog.Printf("Network firewall validation failed: %v", err)
		return wrapNetworkValidationError(err)
	}
	return nil
}

// validateNetworkAllowedDomains validates the allowed domains in network configuration
func validateNetworkAllowedDomains(failFast bool, networkPermissions *NetworkPermissions) error {
	if networkPermissions == nil || len(networkPermissions.Allowed) == 0 {
		return nil
	}

	if networkFirewallValidationLog.Enabled() {
		networkFirewallValidationLog.Printf("Validating %d network allowed domains", len(networkPermissions.Allowed))
	}

	if err := network.ValidateAllowedDomains(networkPermissions, isKnownEcosystemIdentifier, getValidEcosystemIdentifiers, failFast); err != nil {
		if networkFirewallValidationLog.Enabled() {
			networkFirewallValidationLog.Printf("Network allowed domains validation failed: %v", err)
		}
		return wrapNetworkValidationError(err)
	}

	networkFirewallValidationLog.Print("Network allowed domains validation passed")
	return nil
}

func (c engineBinding) validateHostedWebPolicy(workflowData *WorkflowData) error {
	if workflowData == nil || (workflowData.Network.HostedWeb == nil && !workflowData.Network.ExplicitlyDefined) {
		return nil
	}

	policy := workflowData.Network.HostedWeb
	capabilityProvider, err := c.resolveHostedWebCapabilityProvider(workflowData, policy)
	if err != nil {
		return err
	}
	if capabilityProvider == nil && policy == nil {
		return nil
	}
	firewallConfig := effectiveFirewallConfig(workflowData.Sandbox, workflowData.Network)
	if !awfSupportsHostedWeb(firewallConfig) {
		awfTag := getAWFImageTag(firewallConfig)
		networkFirewallValidationLog.Printf("Rejecting network.hosted-web: AWF tag %q predates %s", awfTag, constants.AWFHostedWebMinVersion)
		return NewValidationError(
			"network.hosted-web",
			awfTag,
			fmt.Sprintf("requires AWF %s or newer; pinned version %q rejects apiProxy.hostedWeb", constants.AWFHostedWebMinVersion, awfTag),
			fmt.Sprintf("Set network.firewall.version or sandbox.agent.version to %s or newer:\n\nnetwork:\n  firewall:\n    version: %s", constants.AWFHostedWebMinVersion, constants.AWFHostedWebMinVersion),
		)
	}
	if policy == nil {
		return nil
	}
	if !policy.Enabled {
		if len(policy.Allowed) > 0 || len(policy.Blocked) > 0 || policy.MaxUses != 0 {
			return errors.New("network.hosted-web: false cannot be combined with allowed, blocked, or max-uses")
		}
		return nil
	}
	hostedWebCapabilities, err := validateHostedWebCapabilities(workflowData, capabilityProvider)
	if err != nil {
		return err
	}
	if len(policy.Allowed) == 0 && len(policy.Blocked) == 0 {
		return errors.New("network.hosted-web requires exactly one non-empty allowed or blocked list of domains. Example:\n\nnetwork:\n  hosted-web:\n    allowed: [docs.github.com]")
	}
	if len(policy.Allowed) > 0 && len(policy.Blocked) > 0 {
		return errors.New("network.hosted-web: allowed and blocked cannot both be set. Keep one list and remove the other")
	}
	if policy.MaxUses < 0 {
		return errors.New("network.hosted-web.max-uses must be a positive integer")
	}
	if policy.MaxUses > 0 && !hostedWebCapabilities.SupportsMaxUses {
		return errors.New("network.hosted-web.max-uses is not supported by standalone web search; remove max-uses to enable hosted web")
	}
	if err := validateHostedWebDomains("allowed", policy.Allowed); err != nil {
		return err
	}
	if err := validateHostedWebDomains("blocked", policy.Blocked); err != nil {
		return err
	}
	return nil
}

func validateHostedWebCapabilities(workflowData *WorkflowData, provider HostedWebCapabilityProvider) (HostedWebCapabilities, error) {
	capabilities := provider.GetHostedWebCapabilities(workflowData)
	if capabilities.UnsupportedReason != "" {
		return HostedWebCapabilities{}, errors.New(capabilities.UnsupportedReason)
	}
	if !capabilities.Supported {
		return HostedWebCapabilities{}, errors.New("network.hosted-web is not supported by the selected engine and inference provider. Remove network.hosted-web, or choose an engine and inference provider that supports hosted web search")
	}
	return capabilities, nil
}

func (c engineBinding) resolveHostedWebCapabilityProvider(workflowData *WorkflowData, policy *HostedWebPolicy) (HostedWebCapabilityProvider, error) {
	engine, err := c.resolveHostedWebEngine(workflowData)
	if err != nil {
		return nil, fmt.Errorf("network.hosted-web: failed to resolve engine runtime: %w", err)
	}
	capabilityProvider, ok := engine.(HostedWebCapabilityProvider)
	if !ok && policy != nil {
		return nil, errors.New("network.hosted-web is only supported by engines with hosted web search capabilities. Remove network.hosted-web, or set engine to one of those engines")
	}
	return capabilityProvider, nil
}

func (c engineBinding) resolveHostedWebEngine(workflowData *WorkflowData) (CodingAgentEngine, error) {
	if workflowData == nil || workflowData.Engine == nil {
		return nil, nil
	}
	engineID := workflowData.Engine.ID
	if workflowData.Engine.IsInlineDefinition {
		if c.engineRegistry == nil {
			return nil, nil
		}
		engine, err := c.engineRegistry.GetEngine(hostedWebRuntimeID(engineID, ""))
		if err != nil {
			return nil, nil
		}
		return engine, nil
	}
	if c.engineCatalog == nil {
		return nil, nil
	}
	resolved, err := c.engineCatalog.Resolve(engineID, workflowData.Engine)
	if err != nil {
		if c.engineCatalog.Get(engineID) != nil {
			return nil, err
		}
		return nil, nil
	}
	if resolved == nil || resolved.Runtime == nil {
		return nil, nil
	}
	runtimeID := guardResolvedHostedWebRuntimeID(engineID, resolved.Runtime.GetID(), c.engineCatalog.Get(engineID) != nil)
	if runtimeID != strings.ToLower(resolved.Runtime.GetID()) {
		return nil, nil
	}
	return resolved.Runtime, nil
}

func guardResolvedHostedWebRuntimeID(engineID, resolvedRuntimeID string, registeredEngine bool) string {
	runtimeID := strings.ToLower(resolvedRuntimeID)
	if registeredEngine || hostedWebRuntimeID(engineID, "") == runtimeID {
		return runtimeID
	}
	// EngineCatalog.Resolve has a broad historical prefix fallback; avoid treating
	// unrelated unregistered names (for example "codexbridge") as hosted-web-capable.
	return strings.ToLower(engineID)
}

func hostedWebRuntimeID(engineName, engineRuntimeID string) string {
	if engineRuntimeID != "" {
		return strings.ToLower(engineRuntimeID)
	}
	engineName = strings.ToLower(engineName)
	if hasHostedWebRuntimeAlias(engineName, "claude") {
		return "claude"
	}
	if hasHostedWebRuntimeAlias(engineName, "codex") {
		return "codex"
	}
	return engineName
}

// hasHostedWebRuntimeAlias treats engineName as an alias of runtimeID only when it
// is exactly runtimeID or uses the legacy runtime-prefixed form runtimeID-* or
// runtimeID_*. This preserves supported aliases such as codex-experimental without
// classifying unrelated names like codexbridge as Codex-backed engines.
func hasHostedWebRuntimeAlias(engineName, runtimeID string) bool {
	if engineName == runtimeID {
		return true
	}
	if !strings.HasPrefix(engineName, runtimeID) {
		return false
	}
	suffix := strings.TrimPrefix(engineName, runtimeID)
	return strings.HasPrefix(suffix, "-") || strings.HasPrefix(suffix, "_")
}

func validateHostedWebDomains(field string, domains []string) error {
	return network.ValidateHostedWebDomains(field, domains)
}

// isEcosystemIdentifier checks if a domain string is actually an ecosystem identifier
func isEcosystemIdentifier(domain string) bool {
	return network.IsEcosystemIdentifier(domain)
}

// isKnownEcosystemIdentifier reports whether id is a recognised ecosystem identifier.
// It checks the base ecosystemDomains map and the compoundEcosystems map directly,
// avoiding the allocations that getEcosystemDomains incurs.
func isKnownEcosystemIdentifier(id string) bool {
	ecosystemDomains := getLoadedEcosystemDomains()
	if _, ok := ecosystemDomains[id]; ok {
		return true
	}
	_, ok := compoundEcosystems[id]
	return ok
}

// getValidEcosystemIdentifiers returns a sorted list of all valid ecosystem identifiers,
// including both the base identifiers from ecosystemDomains and compound identifiers.
func getValidEcosystemIdentifiers() []string {
	ecosystemDomains := getLoadedEcosystemDomains()
	ids := make([]string, 0, typeutil.SafeAllocationCapacity(len(ecosystemDomains), len(compoundEcosystems)))
	for id := range ecosystemDomains {
		ids = append(ids, id)
	}
	for id := range compoundEcosystems {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// validateDomainPattern validates a single domain pattern
func validateDomainPattern(domain string) error {
	return wrapNetworkValidationError(network.ValidateDomainPattern(domain))
}
