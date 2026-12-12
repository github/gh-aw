// Package activationhooks owns decoding and pre-activation hook decisions for
// on.steps, on.permissions, on.restore-memory, and on.needs.
package activationhooks

import (
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/sliceutil"
)

// Config holds pre-activation hook settings decoded from a workflow's on: section.
// Its zero value means no activation hooks are configured.
type Config struct {
	Steps         []map[string]any
	Permissions   *Permissions
	RestoreMemory bool
	Needs         []string
}

// Permissions holds pre-activation job permissions decoded from on.permissions.
// A nil *Permissions on Config means on.permissions was omitted or null.
type Permissions struct {
	Shorthand     string            // e.g., "read-all", "write-all", "none"
	All           string            // "read" when all: read is specified
	Scopes        map[string]string // explicit scope -> level pairs (excluding "all")
	ExplicitEmpty bool              // true when an explicit empty object ({}) was authored
}

// MemoryStores reports which workflow memory stores are configured in tools:.
type MemoryStores struct {
	Cache   bool
	Drive   bool
	Repo    bool
	Comment bool
}

// Decode decodes on.steps, on.permissions, on.restore-memory, and on.needs from
// a workflow's on: section. Non-mapping and nil on: sections return the zero Config.
func Decode(on any) (Config, error) {
	onMap, ok := on.(map[string]any)
	if !ok || onMap == nil {
		return Config{}, nil
	}

	var cfg Config
	var err error

	if raw, exists := onMap["steps"]; exists && raw != nil {
		cfg.Steps, err = decodeSteps(raw)
		if err != nil {
			return Config{}, err
		}
	}

	if raw, exists := onMap["permissions"]; exists && raw != nil {
		cfg.Permissions = decodePermissions(raw)
	}

	if raw, exists := onMap["restore-memory"]; exists && raw != nil {
		cfg.RestoreMemory, err = decodeRestoreMemory(raw)
		if err != nil {
			return Config{}, err
		}
	}

	if raw, exists := onMap["needs"]; exists && raw != nil {
		cfg.Needs, err = decodeNeeds(raw)
		if err != nil {
			return Config{}, err
		}
	}

	return cfg, nil
}

// RequiresPreActivationJob reports whether configured activation hooks require
// the pre_activation job to be created.
func (c Config) RequiresPreActivationJob() bool {
	return len(c.Steps) > 0 || len(c.Needs) > 0
}

// WithSteps returns a copy of Config with Steps replaced by a cloned slice.
func (c Config) WithSteps(steps []map[string]any) Config {
	c.Steps = slices.Clone(steps)
	return c
}

// MemoryRestorePlan reports which configured memory stores should be restored in
// pre_activation before on.steps run.
func (c Config) MemoryRestorePlan(stores MemoryStores) MemoryStores {
	if !c.RestoreMemory || len(c.Steps) == 0 {
		return MemoryStores{}
	}
	return stores
}

// RequiresUbuntuLatestRunner reports whether pre_activation needs ubuntu-latest
// because on.restore-memory is enabled while drive-memory is configured.
func (c Config) RequiresUbuntuLatestRunner(hasDriveMemory bool) bool {
	return c.RestoreMemory && hasDriveMemory
}

// GrantsIDTokenWrite reports whether the decoded permissions grant id-token: write
// (either explicitly or via the write-all shorthand).
func (p *Permissions) GrantsIDTokenWrite() bool {
	if p == nil {
		return false
	}
	return p.Shorthand == "write-all" || p.Scopes["id-token"] == "write"
}

func decodeSteps(raw any) ([]map[string]any, error) {
	steps, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("on.steps must be an array of step objects, got %T. Example:\non:\n  steps:\n    - run: echo hello", raw)
	}
	if len(steps) == 0 {
		return nil, nil
	}
	result := make([]map[string]any, 0, len(steps))
	for i, step := range steps {
		stepMap, ok := step.(map[string]any)
		if !ok || stepMap == nil {
			return nil, fmt.Errorf("on.steps[%d] must be an object, got %T. Example:\non:\n  steps:\n    - run: echo hello", i, step)
		}
		result = append(result, stepMap)
	}
	return result, nil
}

func decodePermissions(raw any) *Permissions {
	if strValue, ok := raw.(string); ok {
		return &Permissions{Shorthand: strValue}
	}

	mapValue, ok := raw.(map[string]any)
	if !ok {
		return &Permissions{}
	}

	if len(mapValue) == 0 {
		return &Permissions{ExplicitEmpty: true}
	}

	var allLevel string
	if allValue, exists := mapValue["all"]; exists {
		if strValue, ok := allValue.(string); ok {
			if strValue == "write" {
				// all: write is not allowed; preserve empty permissions behavior.
				return &Permissions{}
			}
			if strValue == "read" {
				for key, value := range mapValue {
					if key != "all" {
						if permValue, ok := value.(string); ok && permValue == "none" {
							// all: read cannot be combined with : none; preserve empty permissions behavior.
							return &Permissions{}
						}
					}
				}
				allLevel = strValue
			}
		}
	}

	var scopes map[string]string
	for key, value := range mapValue {
		if key == "all" {
			continue
		}
		if strValue, ok := value.(string); ok {
			if scopes == nil {
				scopes = make(map[string]string, len(mapValue))
			}
			scopes[key] = strValue
		}
	}

	return &Permissions{
		All:    allLevel,
		Scopes: scopes,
	}
}

func decodeRestoreMemory(raw any) (bool, error) {
	restoreMemory, ok := raw.(bool)
	if !ok {
		return false, fmt.Errorf("on.restore-memory must be a boolean, got %T. Example:\non:\n  restore-memory: true", raw)
	}
	return restoreMemory, nil
}

func decodeNeeds(raw any) ([]string, error) {
	needs, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("on.needs must be an array of job names, got %T. Example:\non:\n  needs: [\"build\"]", raw)
	}
	if len(needs) == 0 {
		return nil, nil
	}
	result := make([]string, 0, len(needs))
	for i, need := range needs {
		needStr, ok := need.(string)
		if !ok {
			return nil, fmt.Errorf("on.needs[%d] must be a string job name, got %T. Example:\non:\n  needs: [\"build\"]", i, need)
		}
		result = append(result, needStr)
	}
	return sliceutil.Deduplicate(result), nil
}
