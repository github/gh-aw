// Package runner owns decoding and validation for the workflow's top-level
// runner setting (execution topology and CLI installation privilege).
package runner

import (
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("workflow:runner_config")

// FieldName is the top-level frontmatter key for runner configuration.
const FieldName = "runner"

// Topology identifies the runner execution topology.
type Topology string

// TopologyArcDind is the topology value for ARC runners with Docker-in-Docker sidecars.
const TopologyArcDind Topology = "arc-dind"

// Installation identifies the privilege level used to install the Copilot CLI.
type Installation string

const (
	// InstallationRootless installs the CLI into $RUNNER_TEMP/gh-aw/bin without sudo.
	InstallationRootless Installation = "rootless"
	// InstallationPrivileged installs the CLI globally using privileged paths.
	InstallationPrivileged Installation = "privileged"
)

// Config holds the decoded runner configuration from workflow frontmatter.
// Its zero value means no runner overrides are configured.
//
// The topology field is the single stable contract between gh-aw and AWF for
// runner environment detection: AWF resolves internal details (network isolation,
// sysroot image, path-prefix probes, tool cache validation) from this signal.
type Config struct {
	// Topology identifies the runner execution topology.
	// Supported values: "arc-dind" (ARC with Docker-in-Docker sidecar).
	Topology Topology `json:"topology,omitempty" yaml:"topology,omitempty"`
	// Installation selects the privilege used to install the Copilot CLI.
	Installation Installation `json:"installation,omitempty" yaml:"installation,omitempty"`
}

// IsArcDind reports whether the workflow targets ARC runners with DinD sidecars.
func (c Config) IsArcDind() bool {
	return c.Topology == TopologyArcDind
}

// UseRootlessCLIInstallation selects CLI installation privilege independently
// of filesystem topology, preserving the existing defaults when not configured
// (rootless for arc-dind, privileged otherwise).
func (c Config) UseRootlessCLIInstallation() bool {
	if c.Installation != "" {
		return c.Installation == InstallationRootless
	}
	return c.IsArcDind()
}

// Validate checks runner topology and installation values and their compatibility.
func (c Config) Validate() error {
	switch c.Topology {
	case TopologyArcDind, "":
	default:
		return fmt.Errorf("unsupported runner.topology value %q; supported values: %q", c.Topology, TopologyArcDind)
	}
	switch c.Installation {
	case "", InstallationRootless:
	case InstallationPrivileged:
		if c.Topology == TopologyArcDind {
			return errors.New("runner.installation: privileged is not supported with runner.topology: arc-dind; use rootless or omit runner.installation")
		}
	default:
		return fmt.Errorf("unsupported runner.installation value %q; supported values: %q, %q", c.Installation, InstallationRootless, InstallationPrivileged)
	}
	return nil
}

// Decode decodes a workflow's runner section without running cross-field
// compatibility validation (call Config.Validate during compile validation).
// An absent or null section returns the zero Config. If present, topology and
// installation must be strings.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	runnerObj, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("runner must be an object, got %T", section)
	}

	var cfg Config
	if raw, exists := runnerObj["topology"]; exists {
		topology, ok := raw.(string)
		if !ok {
			return Config{}, fmt.Errorf("runner.topology must be a string, got %T", raw)
		}
		cfg.Topology = Topology(topology)
		if cfg.Topology != "" {
			log.Printf("Runner topology: %s", cfg.Topology)
		}
	}
	if raw, exists := runnerObj["installation"]; exists {
		installation, ok := raw.(string)
		if !ok {
			return Config{}, fmt.Errorf("runner.installation must be a string, got %T", raw)
		}
		cfg.Installation = Installation(installation)
	}

	return cfg, nil
}
