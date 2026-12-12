// Package tokenbroker owns decoding, resolution, and enablement rules for the
// experimental token-broker workflow setting.
package tokenbroker

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Config holds decoded top-level token-broker capabilities.
// Its zero value means no top-level token-broker capabilities are configured.
type Config struct {
	CopilotRequest bool
	CopilotTask    bool
}

// Resolved holds the resolved token-broker state for a workflow, combining
// top-level Copilot capabilities with external GitHub tool and safe-outputs
// broker usage. Its zero value means the token broker is not enabled.
type Resolved struct {
	CopilotRequest bool
	CopilotTask    bool
	external       bool
}

// Enabled reports whether the token broker is in use by any top-level Copilot
// capability or by external GitHub tool or safe-outputs configuration.
func (r Resolved) Enabled() bool {
	return r.HasCopilotCapability() || r.external
}

// HasCopilotCapability reports whether any top-level Copilot token-broker
// capability (copilot-request or copilot-task) is enabled.
func (r Resolved) HasCopilotCapability() bool {
	return r.CopilotRequest || r.CopilotTask
}

// WithExternalUsage returns a copy of r with external GitHub tool or
// safe-outputs broker usage folded into the enablement state.
func (r Resolved) WithExternalUsage(gitHubTool, safeOutputs bool) Resolved {
	if gitHubTool || safeOutputs {
		r.external = true
	}
	return r
}

// Decode decodes a workflow's top-level token-broker section and validates its
// shape, capability types, and non-empty selection. Absent or nil sections
// return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	raw, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("token-broker must be an object, got %T", section)
	}

	var cfg Config
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		val := raw[key]
		switch key {
		case "copilot-request":
			b, ok := val.(bool)
			if !ok {
				return Config{}, fmt.Errorf("token-broker.copilot-request must be a boolean, got %T", val)
			}
			cfg.CopilotRequest = b
		case "copilot-task":
			b, ok := val.(bool)
			if !ok {
				return Config{}, fmt.Errorf("token-broker.copilot-task must be a boolean, got %T", val)
			}
			cfg.CopilotTask = b
		default:
			return Config{}, fmt.Errorf("unknown token-broker field %q", key)
		}
	}

	if !cfg.CopilotRequest && !cfg.CopilotTask {
		return Config{}, errors.New("token-broker must enable at least one capability (copilot-request or copilot-task)")
	}
	return cfg, nil
}

// Resolve combines decoded top-level capabilities with external GitHub tool and
// safe-outputs broker usage into a single Resolved state.
func Resolve(cfg Config, gitHubTool, safeOutputs bool) Resolved {
	return Resolved{
		CopilotRequest: cfg.CopilotRequest,
		CopilotTask:    cfg.CopilotTask,
	}.WithExternalUsage(gitHubTool, safeOutputs)
}
