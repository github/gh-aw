package observability_test

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/stretchr/testify/assert"
)

func TestOTLPAzureEndpointAuthority(t *testing.T) {
	tests := []struct {
		url   string
		valid bool
	}{
		{"https://DCE.Ingest.Monitor.Azure.Com:443/path?key=value", true},
		{"https://one.two-3.ingest.monitor.azure.com", true},
		{"https://dce.ingest.monitor.azure.com:8443", false},
		{"https://dce.ingest.monitor.azure.com:0443", false},
		{"https://dce.ingest.monitor.azure.com:", false},
		{"https://.ingest.monitor.azure.com", false},
		{"https://bad..ingest.monitor.azure.com", false},
		{"https://-bad.ingest.monitor.azure.com", false},
		{"https://bad-.ingest.monitor.azure.com", false},
		{"https://" + strings.Repeat("a", 64) + ".ingest.monitor.azure.com", false},
		{"https://bad_.ingest.monitor.azure.com", false},
		{"https://@dce.ingest.monitor.azure.com", false},
		{"https://dce.ingest.monitor.azure.com/#fragment", false},
		{"https://dce.ingest.monitor.azure.com/a\\b", false},
		{"http://127.1:4318", false},
		{"http://localhost:65536", false},
		{"http://localhost:0", true},
		{"https://[::1]:4318", true},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			assert.Equal(t, tt.valid, observability.IsSecureURL(tt.url, "monitor.azure.com"))
		})
	}
}
