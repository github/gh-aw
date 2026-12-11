package parser

import (
	"errors"
	"fmt"
)

const (
	RemovedCostSpeedReason     = "cost-speed model routing is no longer supported"
	RemovedCostSpeedSuggestion = "Choose a cost level explicitly: replace the nested routing block with model: router, router/economy, router/balanced, or router/robust, preserving any effective shortlist in top-level model-routing.allowed-models. To keep the nested block, set goal: cost and choose mode economy, balanced, robust, or auto. The retired cost-speed goal is not an alias for cost."
)

func legacyModelRouting(frontmatter map[string]any) (string, any) {
	engine, ok := frontmatter["engine"].(map[string]any)
	if !ok {
		return "", nil
	}
	path := "engine.model-routing"
	if pi, ok := engine["pi"].(map[string]any); ok {
		engine = pi
		path = "engine.pi.model-routing"
	}
	return path, engine["model-routing"]
}

func validateRemovedModelRoutingFields(frontmatter map[string]any) error {
	if routing, ok := frontmatter["model-routing"].(map[string]any); ok {
		if _, removed := routing["learning"]; removed {
			return errors.New("model-routing.learning is no longer supported; use model-routing.adaptive with true in place of learning: true or observe, or false to keep it disabled")
		}
	}
	path, routing := legacyModelRouting(frontmatter)
	if block, ok := routing.(map[string]any); ok && block["goal"] == "cost-speed" {
		return fmt.Errorf("%s.goal: %s. %s", path, RemovedCostSpeedReason, RemovedCostSpeedSuggestion)
	}
	return nil
}

// LegacyModelRoutingWarning describes the authored main-agent declaration, not
// the merged engine config (which also contains synthesized router settings).
func LegacyModelRoutingWarning(frontmatter map[string]any) string {
	path, routing := legacyModelRouting(frontmatter)
	if path == "" {
		return ""
	}
	prefix := path + " is deprecated. "
	switch routing := routing.(type) {
	case bool:
		if !routing {
			return prefix + "Move model-routing: false to the top level to opt out without pinning a model."
		}
	case map[string]any:
		selector := "router"
		switch routing["mode"] {
		case "economy":
			selector = "router/economy"
		case "balanced":
			selector = "router/balanced"
		case "robust":
			selector = "router/robust"
		}
		migration := "Use model: " + selector + " for cost routing."
		if _, ok := routing["allowed-models"]; ok {
			migration += " Preserve the effective shortlist in one top-level model-routing.allowed-models declaration."
		}
		return prefix + migration
	}
	return ""
}
