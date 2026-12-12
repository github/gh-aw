package workflow

import (
	"errors"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
)

func decodeMainNetwork(frontmatter map[string]any) (network.Config, error) {
	cfg, err := decodeSection(frontmatter, network.FieldName, network.Decode)
	if err != nil {
		return network.Config{}, &frontmatterConfigError{
			field: networkDecodeErrorField(err),
			cause: err,
		}
	}
	return cfg, nil
}

func (c *Compiler) resolveNetwork(
	frontmatter map[string]any,
	mainCfg network.Config,
	importsResult *parser.ImportsResult,
) (network.Config, error) {
	importedCfgs, err := decodeImportedSections(importsResult, network.FieldName, decodeImportedNetwork)
	if err != nil {
		return network.Config{}, err
	}
	resolved, err := network.Resolve(mainCfg, importedCfgs, network.Options{
		Strict:           c.effectiveStrictMode(frontmatter),
		IsKnownEcosystem: isKnownEcosystemIdentifier,
		ValidEcosystems:  getValidEcosystemIdentifiers,
		FailFast:         c.failFast,
	})
	if err != nil {
		return network.Config{}, wrapNetworkValidationError(err)
	}
	return resolved, nil
}

// decodeImportedNetwork decodes an imported workflow's network object while
// preserving legacy import semantics: empty objects (`network: {}`), scalar
// shorthands (`network: defaults`), and malformed network sections in relaxed
// non-workflow Markdown imports are skipped rather than widening egress or
// aborting compilation. Schema-enforced workflow imports already reject invalid
// network fields during import parsing.
func decodeImportedNetwork(section any) (network.Config, error) {
	raw, ok := section.(map[string]any)
	if !ok || len(raw) == 0 {
		return network.Config{}, nil
	}
	cfg, err := network.Decode(raw)
	if err != nil {
		orchestratorEngineLog.Printf("Skipping invalid imported network section: %v", err)
		return network.Config{}, nil
	}
	return cfg, nil
}

func networkSliceValue(networkPermissions *NetworkPermissions) network.Config {
	if networkPermissions == nil {
		return network.Config{}
	}
	return networkPermissions.Clone()
}

// appendNetworkAllowedDomains records cross-feature domain additions (such as
// OTLP endpoint hostnames) on both the network slice and the legacy
// WorkflowData.NetworkPermissions compatibility copy until 02f removes the copy.
func appendNetworkAllowedDomains(workflowData *WorkflowData, domains ...string) {
	if workflowData == nil || len(domains) == 0 {
		return
	}
	workflowData.Slices.Network = workflowData.Slices.Network.WithAddedAllowedDomains(domains...)
	if workflowData.NetworkPermissions == nil {
		workflowData.NetworkPermissions = &NetworkPermissions{}
	}
	workflowData.NetworkPermissions.Allowed = append(workflowData.NetworkPermissions.Allowed, domains...)
}

func networkDecodeErrorField(err error) string {
	msg := err.Error()
	for _, prefix := range []string{
		"network.hosted-web.max-uses",
		"network.hosted-web.allowed",
		"network.hosted-web.blocked",
		"network.hosted-web",
		"network.allowed-input",
		"network.allowed",
		"network.blocked",
	} {
		if strings.HasPrefix(msg, prefix) {
			return prefix
		}
	}
	return network.FieldName
}

// wrapNetworkValidationError preserves *WorkflowValidationError compatibility
// for callers and tests that inspect structured validation errors with errors.As.
func wrapNetworkValidationError(err error) error {
	if err == nil {
		return nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		parts := joined.Unwrap()
		wrapped := make([]error, len(parts))
		for i, part := range parts {
			wrapped[i] = wrapNetworkValidationError(part)
		}
		return errors.Join(wrapped...)
	}
	var sliceErr *network.ValidationError
	if errors.As(err, &sliceErr) {
		wfErr := NewValidationError(sliceErr.Field, sliceErr.Value, sliceErr.Reason, sliceErr.Suggestion)
		if prefix, ok := strings.CutSuffix(err.Error(), sliceErr.Error()); ok && prefix != "" {
			return &wrappedNetworkError{prefix: prefix, err: wfErr}
		}
		return wfErr
	}
	return err
}

type wrappedNetworkError struct {
	prefix string
	err    error
}

func (e *wrappedNetworkError) Error() string { return e.prefix + e.err.Error() }
func (e *wrappedNetworkError) Unwrap() error { return e.err }
