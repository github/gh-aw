package workflow

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

// Action inputs accept literal strings, unlike typed checkout frontmatter. Keep
// this conversion at the authored-action boundary rather than relaxing the schema.
func parseDetectionAuthoredCheckout(inputs map[string]any) (*detectionCheckout, error) {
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
	if value, ok := config["fetch-depth"].(string); ok {
		depth, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return nil, errors.New("authored checkout fetch-depth must be a literal non-negative integer for detection replay")
		}
		config["fetch-depth"] = depth
	}
	if value, ok := config["lfs"]; ok {
		parsed, err := authoredCheckoutBoolean("lfs", value)
		if err != nil {
			return nil, err
		}
		config["lfs"] = parsed
	}
	cfg, err := checkout.DecodeEntry(config)
	if err != nil {
		return nil, err
	}
	replay := &detectionCheckout{entry: NewCheckoutManager([]*CheckoutConfig{cfg}).merged.Ordered[0]}
	if value, ok := inputs["sparse-checkout-cone-mode"]; ok {
		mode, err := authoredCheckoutBoolean("sparse-checkout-cone-mode", value)
		if err != nil {
			return nil, err
		}
		replay.sparseConeMode = &mode
	}
	return replay, nil
}

func authoredCheckoutBoolean(name string, value any) (bool, error) {
	if boolean, ok := value.(bool); ok {
		return boolean, nil
	}
	if literal, ok := value.(string); ok {
		switch strings.ToLower(strings.TrimSpace(literal)) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	}
	return false, fmt.Errorf("authored checkout %s must be a literal true or false for detection replay", name)
}
