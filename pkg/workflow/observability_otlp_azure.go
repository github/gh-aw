package workflow

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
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

var (
	otlpAzureAuthority    = regexp.MustCompile(`(?i)^[a-z0-9.-]+(?::443)?$`)
	otlpLoopbackAuthority = regexp.MustCompile(`(?i)^(localhost|127\.0\.0\.1|\[::1\])(?::[0-9]+)?$`)
	otlpDNSLabel          = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	otlpAzureUUID         = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
	otlpSafeHostname      = regexp.MustCompile(`^[a-zA-Z0-9.:-]{1,253}$`)
)

func otlpSecureURL(raw string, azureDomain string) bool {
	if azureDomain == "" {
		raw = strings.TrimSpace(raw)
	}
	if azureDomain != "" && (len(raw) > 8192 || strings.ContainsAny(raw, "\\#") || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || r < 0x20 || r == 0x7f })) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" {
		return false
	}
	host := u.Hostname()
	loopback := strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
	if azureDomain != "" {
		if !strings.HasPrefix(strings.ToLower(raw), "http://") && !strings.HasPrefix(strings.ToLower(raw), "https://") {
			return false
		}
		authority := strings.SplitN(strings.SplitN(raw, "://", 2)[1], "/", 2)[0]
		authority = strings.SplitN(authority, "?", 2)[0]
		if strings.Contains(authority, "@") {
			return false
		}
		if loopback && otlpLoopbackAuthority.MatchString(authority) {
			if port := u.Port(); port != "" {
				n, err := strconv.ParseUint(port, 10, 16)
				if err != nil || n > 65535 {
					return false
				}
			}
			return strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")
		}
		if !strings.EqualFold(u.Scheme, "https") || !otlpAzureAuthority.MatchString(authority) {
			return false
		}
		lowerHost := strings.ToLower(host)
		prefix, found := strings.CutSuffix(lowerHost, ".ingest."+azureDomain)
		if !found || prefix == "" {
			return false
		}
		for label := range strings.SplitSeq(prefix, ".") {
			if !otlpDNSLabel.MatchString(label) {
				return false
			}
		}
		return true
	}
	if strings.EqualFold(u.Scheme, "http") {
		return loopback
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return true
}

func otlpEndpointField(data *WorkflowData, index int, metrics bool) string {
	obs, _ := data.RawFrontmatter["observability"].(map[string]any)
	otlp, _ := obs["otlp"].(map[string]any)
	switch otlp["endpoint"].(type) {
	case string:
		if metrics {
			return "observability.otlp.metrics-endpoint"
		}
		return "observability.otlp.endpoint"
	case map[string]any:
		if metrics {
			return "observability.otlp.endpoint.metrics-url"
		}
		return "observability.otlp.endpoint.url"
	default:
		if metrics {
			return fmt.Sprintf("observability.otlp.endpoint[%d].metrics-url", index)
		}
		return fmt.Sprintf("observability.otlp.endpoint[%d].url", index)
	}
}

func otlpSafeEndpointHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !otlpSafeHostname.MatchString(u.Hostname()) {
		return "unavailable"
	}
	return u.Hostname()
}

func validateOTLPMetricsURLs(data *WorkflowData) error {
	entries := collectAllOTLPEndpoints(data.RawFrontmatter)
	for i, entry := range entries {
		if entry.MetricsURL != "" && !otlpDeferred(entry.MetricsURL) && !otlpSecureURL(entry.MetricsURL, "") {
			return fmt.Errorf("%s (host: %s) must use HTTPS or HTTP on loopback; example: https://collector.example.com/v1/metrics", otlpEndpointField(data, i, true), otlpSafeEndpointHost(entry.MetricsURL))
		}
	}
	return nil
}

func validateOTLPAzureWorkloadIdentity(data *WorkflowData, identity *OTLPWorkloadIdentityConfig) error {
	if strings.TrimSpace(identity.AzureTenantID) == "" || strings.TrimSpace(identity.AzureClientID) == "" {
		return errors.New("observability.otlp.workload-identity with provider azure requires azure-tenant-id and azure-client-id")
	}
	for _, field := range []struct{ name, value string }{{"azure-tenant-id", identity.AzureTenantID}, {"azure-client-id", identity.AzureClientID}} {
		value := strings.TrimSpace(field.value)
		if !otlpDeferred(value) && !otlpAzureUUID.MatchString(value) {
			return fmt.Errorf("observability.otlp.workload-identity.%s must be a UUID or a GitHub Actions expression; example: %s: ${{ vars.AZURE_%s }}", field.name, field.name, strings.ToUpper(strings.ReplaceAll(strings.TrimPrefix(field.name, "azure-"), "-", "_")))
		}
	}
	cloudName := otlpAzureCloud(identity)
	cloud, known := otlpAzureClouds[cloudName]
	if !known && !otlpDeferred(cloudName) {
		return errors.New("observability.otlp.workload-identity.azure-cloud must be public, usgovernment, or china")
	}
	for i, entry := range collectAllOTLPEndpoints(data.RawFrontmatter) {
		for _, item := range []struct {
			raw     string
			metrics bool
		}{{entry.URL, false}, {entry.MetricsURL, true}} {
			if item.raw != "" && !otlpDeferred(item.raw) && known && !otlpSecureURL(item.raw, cloud.domain) {
				return fmt.Errorf("%s (host: %s) must use HTTPS with a valid hostname ending in .ingest.%s and no port other than 443, or HTTP/HTTPS on loopback; example: https://dce.ingest.%s", otlpEndpointField(data, i, item.metrics), otlpSafeEndpointHost(item.raw), cloud.domain, cloud.domain)
			}
		}
	}
	return nil
}
