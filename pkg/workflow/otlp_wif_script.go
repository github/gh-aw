package workflow

import (
	"strings"

	"github.com/github/gh-aw/actions/setup"
)

// getExchangeOTLPWorkloadIdentityScript returns the inline script body for the
// workload identity exchange github-script step.
func getExchangeOTLPWorkloadIdentityScript() string {
	return strings.TrimSpace(setup.ExchangeOTLPWorkloadIdentity) + "\nawait main();"
}

func getExchangeOTLPAzureWorkloadIdentityScript() string {
	return strings.TrimSpace(setup.ExchangeOTLPAzureWorkloadIdentity) + "\nawait main();"
}
