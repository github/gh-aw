// This file enforces the compile-time engine allowlist configured through
// GHAW_POLICY_ENGINES_ALLOWED.

package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var enginePolicyLog = logger.New("workflow:engine_policy_validation")

// validateEngineAllowedByPolicy fails compilation when GHAW_POLICY_ENGINES_ALLOWED
// is set and the resolved engine ID is not listed. The check applies to the engine
// finally resolved after imports and overrides, so an imported or inline engine
// cannot bypass it. An unset variable leaves engine selection unrestricted. A
// malformed value fails closed.
func validateEngineAllowedByPolicy(engineID string) error {
	allowed, restricted, err := compilerenv.ResolvePolicyEnginesAllowed()
	if err != nil {
		return err
	}
	if !restricted {
		return nil
	}
	if slices.Contains(allowed, strings.ToLower(engineID)) {
		enginePolicyLog.Printf("Engine %q permitted by %s", engineID, compilerenv.PolicyEnginesAllowed)
		return nil
	}
	enginePolicyLog.Printf("Engine %q rejected by %s", engineID, compilerenv.PolicyEnginesAllowed)
	return fmt.Errorf("engine %q is not permitted by %s (allowed: %s). Select an allowed engine or ask the policy owner to update the allowlist", engineID, compilerenv.PolicyEnginesAllowed, strings.Join(allowed, ", "))
}
