package workflow

import "github.com/github/gh-aw/pkg/workflow/feature/observability"

func otlpSecureURL(raw string, azureDomain string) bool {
	return observability.IsSecureURL(raw, azureDomain)
}

func validateOTLPMetricsURLs(data *WorkflowData) error {
	return resolvedObservability(data).ValidateMetricsURLs()
}
