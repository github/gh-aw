package workflow

import (
	"errors"
	"fmt"
	"strings"

	yaml "github.com/goccy/go-yaml"
)

type detectionCheckout struct {
	key   string
	index int
	entry *resolvedCheckout
}

// Describe the checkouts in agent execution order. Authored checkout actions are
// replayed as checkouts, without copying arbitrary setup commands into detection.
func (c *Compiler) detectionCheckouts(data *WorkflowData) ([]detectionCheckout, error) {
	manager := NewCheckoutManager(data.CheckoutConfigs)
	var entries []detectionCheckout
	nextIndex := len(manager.ordered)
	addAuthored := func(section string) error {
		authored, err := detectionAuthoredCheckouts(section, nextIndex)
		entries = append(entries, authored...)
		nextIndex += len(authored)
		return err
	}
	if err := addAuthored(data.PreSteps); err != nil {
		return nil, err
	}
	if c.shouldAddCheckoutStep(data) {
		entry := manager.GetDefaultCheckoutOverride()
		index := nextIndex
		if entry == nil {
			entry = &resolvedCheckout{}
			nextIndex++
		} else {
			index = manager.defaultCheckoutIndex(entry)
		}
		entries = append(entries, detectionCheckout{"root", index, entry})
	}
	for index, entry := range manager.ordered {
		if !entry.isDefault() {
			entries = append(entries, detectionCheckout{fmt.Sprintf("checkout_%d", index), index, entry})
		}
	}
	for _, section := range []string{data.CustomSteps, data.PreAgentSteps} {
		if err := addAuthored(section); err != nil {
			return nil, err
		}
	}
	for _, checkout := range entries {
		values := []string{checkout.entry.token}
		if app := checkout.entry.githubApp; app != nil {
			values = append(values, app.AppID, app.PrivateKey, app.Owner)
			values = append(values, app.Repositories...)
		}
		for _, value := range values {
			for _, reference := range interpolationReferences(value) {
				switch strings.ToLower(reference[0]) {
				case "steps", "env", "job", "matrix", "strategy":
					return nil, fmt.Errorf("threat detection cannot replay %s authentication from the agent-only %s context; configure checkout.github-token with a secret or checkout.github-app so detection can obtain its own credentials", checkout.key, reference[0])
				}
			}
		}
	}
	return entries, nil
}

// Only checkout inputs are copied; setup commands and credentials produced in
// the agent job cannot be replayed implicitly in a separate job.
func detectionAuthoredCheckouts(section string, nextIndex int) ([]detectionCheckout, error) {
	var entries []detectionCheckout
	if section == "" {
		return entries, nil
	}
	var document map[string][]map[string]any
	if err := yaml.Unmarshal([]byte(section), &document); err != nil {
		return nil, fmt.Errorf("reading authored checkouts for detection: %w", err)
	}
	for _, steps := range document {
		for _, step := range steps {
			uses, _ := step["uses"].(string)
			if !strings.HasPrefix(strings.ToLower(uses), "actions/checkout@") {
				continue
			}
			inputs, _ := step["with"].(map[string]any)
			config := make(map[string]any)
			for _, name := range []string{"repository", "path", "fetch-depth", "sparse-checkout", "submodules", "lfs"} {
				if value, ok := inputs[name]; ok {
					config[name] = value
				}
			}
			if value, ok := inputs["token"]; ok {
				config["github-token"] = value
			}
			if inputs["ssh-key"] != nil || inputs["github-server-url"] != nil {
				return nil, errors.New("threat detection cannot replay an authored checkout with ssh-key or github-server-url; use checkout: with github-token or github-app authentication")
			}
			cfg, err := checkoutConfigFromMap(config)
			if err != nil {
				return nil, fmt.Errorf("authored checkout cannot be replayed for threat detection; use checkout: for checkout options: %w", err)
			}
			entry := NewCheckoutManager([]*CheckoutConfig{cfg}).ordered[0]
			entries = append(entries, detectionCheckout{fmt.Sprintf("checkout_%d", nextIndex), nextIndex, entry})
			nextIndex++
		}
	}
	return entries, nil
}
