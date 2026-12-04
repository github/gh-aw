package workflow

import (
	"errors"
	"net/url"
	"strings"
)

type otlpAzureCloudConfig struct {
	domain    string
	authority string
}

var otlpAzureClouds = map[string]otlpAzureCloudConfig{
	"public":       {domain: "monitor.azure.com", authority: "login.microsoftonline.com"},
	"usgovernment": {domain: "monitor.azure.us", authority: "login.microsoftonline.us"},
	"china":        {domain: "monitor.azure.cn", authority: "login.chinacloudapi.cn"},
}

func otlpAzureCloud(identity *OTLPWorkloadIdentityConfig) string {
	cloud := strings.TrimSpace(identity.AzureCloud)
	if cloud == "" {
		return "public"
	}
	return strings.ToLower(cloud)
}

func otlpDeferred(value string) bool {
	return strings.Contains(value, "${{")
}

func otlpSecureURL(raw string, azureDomain string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" {
		return false
	}
	host := u.Hostname()
	loopback := strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
	if strings.EqualFold(u.Scheme, "http") {
		return loopback
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return azureDomain == "" || loopback || strings.HasSuffix(strings.ToLower(host), ".ingest."+azureDomain)
}

func validateOTLPMetricsURLs(data *WorkflowData) error {
	entries := collectAllOTLPEndpoints(data.RawFrontmatter)
	for _, entry := range entries {
		if entry.MetricsURL != "" && !otlpDeferred(entry.MetricsURL) && !otlpSecureURL(entry.MetricsURL, "") {
			return errors.New("observability.otlp metrics URL must use HTTPS or HTTP on loopback")
		}
	}
	return nil
}

func validateOTLPAzureWorkloadIdentity(data *WorkflowData, identity *OTLPWorkloadIdentityConfig) error {
	if strings.TrimSpace(identity.AzureTenantID) == "" || strings.TrimSpace(identity.AzureClientID) == "" {
		return errors.New("observability.otlp.workload-identity with provider azure requires azure-tenant-id and azure-client-id")
	}
	cloudName := otlpAzureCloud(identity)
	cloud, known := otlpAzureClouds[cloudName]
	if !known && !otlpDeferred(cloudName) {
		return errors.New("observability.otlp.workload-identity.azure-cloud must be public, usgovernment, or china")
	}
	scope := strings.TrimSpace(identity.AzureScope)
	if known && scope != "" && !otlpDeferred(scope) && !strings.EqualFold(scope, "https://"+cloud.domain+"/.default") {
		return errors.New("observability.otlp.workload-identity.azure-scope must be the Azure Monitor scope for the selected cloud")
	}
	for _, entry := range collectAllOTLPEndpoints(data.RawFrontmatter) {
		for _, raw := range []string{entry.URL, entry.MetricsURL} {
			if raw != "" && !otlpDeferred(raw) && known && !otlpSecureURL(raw, cloud.domain) {
				return errors.New("observability.otlp endpoint must be an HTTPS Azure Monitor ingestion URL for the selected cloud or a loopback collector")
			}
		}
	}
	return nil
}
