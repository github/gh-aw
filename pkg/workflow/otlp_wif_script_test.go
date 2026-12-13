package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetExchangeOTLPWorkloadIdentityScript(t *testing.T) {
	script := getExchangeOTLPWorkloadIdentityScript()
	assert.Contains(t, script, "https://sts.googleapis.com/v1/token")
	assert.Contains(t, script, "GH_AW_OTLP_WIF_SERVICE_ACCOUNT")
	assert.Contains(t, script, "await main();")
}

func TestGetExchangeOTLPAzureWorkloadIdentityScript(t *testing.T) {
	script := getExchangeOTLPAzureWorkloadIdentityScript()
	assert.Contains(t, script, "oauth2/v2.0/token")
	assert.Contains(t, script, "await main();")
}
