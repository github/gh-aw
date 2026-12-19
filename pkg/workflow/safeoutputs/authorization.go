package safeoutputs

import (
	"errors"

	"github.com/github/gh-aw/pkg/workflow/model"
)

func CompatibleAuthorities(a, b *model.SafeOutputAuthorization) bool {
	return a == nil || b == nil || (a.Endpoint == b.Endpoint && a.Audience == b.Audience && a.FromEnvironment == b.FromEnvironment)
}

func EffectiveAuthorization(global, local *model.SafeOutputAuthorization, builtin bool) (*model.SafeOutputAuthorization, error) {
	for _, requirement := range []*model.SafeOutputAuthorization{global, local} {
		if requirement != nil && requirement.ParseError != nil {
			return nil, requirement.ParseError
		}
	}
	if !CompatibleAuthorities(global, local) {
		return nil, errors.New("local authorization conflicts with inherited global authority")
	}
	if local != nil {
		result := *local
		result.Source = "local"
		return &result, nil
	}
	if global != nil && !builtin {
		result := *global
		if result.Source == "" {
			result.Source = "global"
		}
		return &result, nil
	}
	return nil, nil
}

func ValidateRequestContinuationAuthorization(config *model.SafeOutputsConfig) error {
	if config == nil || config.RequestContinuation == nil || config.RequestContinuation.Authorization == nil {
		return nil
	}
	if config.RequestContinuation.Route != "" {
		return errors.New("safe-outputs.request-continuation.authorization is not supported; continuation routes are authorized by the global safe-outputs.authorization")
	}
	return errors.New("safe-outputs.request-continuation.authorization is not supported because continuation requests are recorded in the conclusion step")
}

// AuthorizationCoverage distinguishes a staged requirement from an exempt builtin.
func AuthorizationCoverage(required, staged, exempt bool, executor string) string {
	switch {
	case required && staged:
		return CoverageStaged
	case required:
		return executor
	case exempt:
		return CoverageBuiltinExempt
	default:
		return CoverageUnconfigured
	}
}

const (
	CoverageStaged        = "staged"
	CoverageBuiltinExempt = "builtin-exempt"
	CoverageUnconfigured  = "unconfigured"
)
