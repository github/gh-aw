// Package activationchecks owns decoding, strict-mode validation, and dry-run
// behavior for the activation-job check toggles: top-level check-for-updates
// and on.report-blocked-version, on.stale-check, and on.activation-context.
package activationchecks

import (
	"errors"
	"fmt"
)

// StaleCheckMode selects how the activation job checks whether the compiled
// lock file is stale. The zero value checks frontmatter hashes.
type StaleCheckMode string

const (
	StaleCheckFrontmatter StaleCheckMode = ""
	StaleCheckDisabled    StaleCheckMode = "disabled"
	StaleCheckFull        StaleCheckMode = "full"
)

// ActivationContext selects which commit the activation job checks out on pull
// request events. The zero value pins to the pull request base SHA.
type ActivationContext string

const (
	ActivationContextBase    ActivationContext = ""
	ActivationContextCurrent ActivationContext = "current"
)

// Config holds decoded and resolved activation-job check toggles.
// Its zero value represents the defaults: version update check enabled,
// blocked-version issue reporting enabled, frontmatter stale check enabled,
// and pull-request activation checkout pinned to the base SHA.
type Config struct {
	UpdateCheckDisabled          bool
	ReportBlockedVersionDisabled bool
	StaleCheck                   StaleCheckMode
	ActivationContext            ActivationContext
}

// UpdateCheckEnabled reports whether the compile-agentic version check runs in
// the activation job.
func (c Config) UpdateCheckEnabled() bool {
	return !c.UpdateCheckDisabled
}

// ReportBlockedVersionEnabled reports whether the activation job may create or
// update a notification issue when the compiled version is blocked.
func (c Config) ReportBlockedVersionEnabled() bool {
	return !c.ReportBlockedVersionDisabled
}

// StaleCheckEnabled reports whether the stale lock file check runs in the
// activation job.
func (c Config) StaleCheckEnabled() bool {
	return c.StaleCheck != StaleCheckDisabled
}

// StaleCheckFull reports whether the stale lock file check verifies both
// frontmatter and body hashes.
func (c Config) StaleCheckFull() bool {
	return c.StaleCheck == StaleCheckFull
}

// UsesCurrentActivationContext reports whether pull-request activation
// checkouts use the run's own commit instead of the pull request base SHA.
func (c Config) UsesCurrentActivationContext() bool {
	return c.ActivationContext == ActivationContextCurrent
}

// DryRun returns a copy of c with blocked-version notification issues
// suppressed while preserving the version check itself and all other toggles.
func (c Config) DryRun() Config {
	c.ReportBlockedVersionDisabled = true
	return c
}

// Decode decodes the top-level check-for-updates setting and the
// report-blocked-version, stale-check, and activation-context keys from a
// workflow's on: mapping. Pass nil for on when the workflow uses a scalar or
// list trigger form.
func Decode(checkForUpdates any, on map[string]any) (Config, error) {
	var cfg Config

	if checkForUpdates != nil {
		enabled, ok := checkForUpdates.(bool)
		if !ok {
			return Config{}, fmt.Errorf("check-for-updates must be a boolean, got %T", checkForUpdates)
		}
		cfg.UpdateCheckDisabled = !enabled
	}

	if on == nil {
		return cfg, nil
	}

	if raw, exists := on["report-blocked-version"]; exists && raw != nil {
		enabled, ok := raw.(bool)
		if !ok {
			return Config{}, fmt.Errorf("on.report-blocked-version must be a boolean, got %T", raw)
		}
		cfg.ReportBlockedVersionDisabled = !enabled
	}

	if raw, exists := on["stale-check"]; exists && raw != nil {
		mode, err := DecodeStaleCheck(raw)
		if err != nil {
			return Config{}, err
		}
		cfg.StaleCheck = mode
	}

	if raw, exists := on["activation-context"]; exists && raw != nil {
		ctx, err := decodeActivationContext(raw)
		if err != nil {
			return Config{}, err
		}
		cfg.ActivationContext = ctx
	}

	return cfg, nil
}

// Resolve validates a decoded activation-checks configuration against whether
// strict mode is enabled. When check-for-updates is disabled, strict mode
// returns an error and non-strict mode returns a warning message for the
// compiler to emit.
func Resolve(cfg Config, strictMode bool) (Config, string, error) {
	if !cfg.UpdateCheckDisabled {
		return cfg, "", nil
	}
	if strictMode {
		return Config{}, "", errors.New("strict mode: 'check-for-updates: false' is not allowed. The version update check must remain enabled in strict mode to ensure the workflow uses a supported compile-agentic version")
	}
	return cfg, "'check-for-updates: false' disables the compile-agentic version check. " +
		"The workflow will not verify that it was compiled with a supported version of gh-aw. " +
		"It is strongly recommended to keep check-for-updates enabled.", nil
}

// DecodeStaleCheck decodes an on.stale-check value (nil, boolean, or "full").
func DecodeStaleCheck(raw any) (StaleCheckMode, error) {
	switch v := raw.(type) {
	case nil:
		return StaleCheckFrontmatter, nil
	case bool:
		if !v {
			return StaleCheckDisabled, nil
		}
		return StaleCheckFrontmatter, nil
	case string:
		if v == string(StaleCheckFull) {
			return StaleCheckFull, nil
		}
		return "", fmt.Errorf("on.stale-check must be a boolean or %q, got %q", StaleCheckFull, v)
	default:
		return "", fmt.Errorf("on.stale-check must be a boolean or %q, got %T", StaleCheckFull, raw)
	}
}

func decodeActivationContext(raw any) (ActivationContext, error) {
	v, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("on.activation-context must be %q or %q, got %T", "base", ActivationContextCurrent, raw)
	}
	switch v {
	case "base":
		return ActivationContextBase, nil
	case string(ActivationContextCurrent):
		return ActivationContextCurrent, nil
	default:
		return "", fmt.Errorf("on.activation-context must be %q or %q, got %q", "base", ActivationContextCurrent, v)
	}
}
