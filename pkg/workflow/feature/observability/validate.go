package observability

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

type azureCloudConfig struct {
	domain    string
	authority string
}

var azureClouds = map[string]azureCloudConfig{
	"public":       {domain: "monitor.azure.com", authority: "login.microsoftonline.com"},
	"usgovernment": {domain: "monitor.azure.us", authority: "login.microsoftonline.us"},
	"china":        {domain: "monitor.azure.cn", authority: "login.chinacloudapi.cn"},
}

var (
	azureAuthorityPattern    = regexp.MustCompile(`(?i)^[a-z0-9.-]+(?::443)?$`)
	loopbackAuthorityPattern = regexp.MustCompile(`(?i)^(localhost|127\.0\.0\.1|\[::1\])(?::[0-9]+)?$`)
	dnsLabelPattern          = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	azureUUIDPattern         = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
	safeHostnamePattern      = regexp.MustCompile(`^[a-zA-Z0-9.:-]{1,253}$`)
)

var resourceAttributeSecretRefPattern = actionslanguageservice.Pattern{Filter: func(_ string, expression *actionslanguageservice.Expression) []string {
	for _, path := range actionslanguageservice.References(expression) {
		if strings.EqualFold(path[0], "secrets") || strings.EqualFold(path[0], "vars") {
			return []string{}
		}
	}
	return nil
}}

func isDeferred(value string) bool {
	return strings.Contains(value, "${{")
}

// IsSecureURL validates that raw is an HTTPS URL (or HTTP/HTTPS on loopback),
// and when azureDomain is non-empty enforces Azure Monitor ingest host rules.
func IsSecureURL(raw, azureDomain string) bool {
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
		if loopback && loopbackAuthorityPattern.MatchString(authority) {
			if port := u.Port(); port != "" {
				n, err := strconv.ParseUint(port, 10, 16)
				if err != nil || n > 65535 {
					return false
				}
			}
			return strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")
		}
		if !strings.EqualFold(u.Scheme, "https") || !azureAuthorityPattern.MatchString(authority) {
			return false
		}
		lowerHost := strings.ToLower(host)
		prefix, found := strings.CutSuffix(lowerHost, ".ingest."+azureDomain)
		if !found || prefix == "" {
			return false
		}
		for label := range strings.SplitSeq(prefix, ".") {
			if !dnsLabelPattern.MatchString(label) {
				return false
			}
		}
		return true
	}
	if strings.EqualFold(u.Scheme, "http") {
		return loopback
	}
	return strings.EqualFold(u.Scheme, "https")
}

// ValidateResourceAttributes rejects secrets.* and vars.* references in OTLP
// resource attributes.
func (r Resolved) ValidateResourceAttributes() error {
	if r.IsSuppressed() || r.State == StateDisabled {
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(r.ResourceAttributes)) {
		if resourceAttributeSecretRefPattern.MatchString(r.ResourceAttributes[key]) {
			return fmt.Errorf(
				"observability.otlp.resource-attributes.%s must not reference secrets.* or vars.*; OTEL resource attributes are exported to tracing backends and are not treated as secret values",
				key,
			)
		}
	}
	return nil
}

// ValidateMetricsURLs checks that every static metrics endpoint URL uses HTTPS
// or HTTP on loopback.
func (r Resolved) ValidateMetricsURLs() error {
	if r.IsSuppressed() || r.State == StateDisabled || r.UsesEnterpriseDefaults {
		return nil
	}
	for i, entry := range r.Endpoints {
		if entry.MetricsURL != "" && !isDeferred(entry.MetricsURL) && !IsSecureURL(entry.MetricsURL, "") {
			return fmt.Errorf(
				"%s (host: %s) must use HTTPS or HTTP on loopback; example: https://collector.example.com/v1/metrics",
				r.endpointField(i, true),
				safeEndpointHost(entry.MetricsURL),
			)
		}
	}
	return nil
}

// ValidateWorkloadIdentity validates Google and Azure workload identity
// settings, Azure ingest endpoints, and mutual exclusion with GitHub App
// credentials.
func (r Resolved) ValidateWorkloadIdentity() error {
	if r.IsSuppressed() || r.State == StateDisabled || r.WorkloadIdentity == nil {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(r.WorkloadIdentity.Provider)) {
	case "google":
		if strings.TrimSpace(r.WorkloadIdentity.Audience) == "" {
			return errors.New("observability.otlp.workload-identity.audience is required. Example:\n\nobservability:\n  otlp:\n    workload-identity:\n      provider: google\n      audience: my-audience")
		}
	case "azure":
		if err := r.validateAzureWorkloadIdentity(); err != nil {
			return err
		}
	default:
		return errors.New("observability.otlp.workload-identity.provider must be google or azure. Azure example:\n\nobservability:\n  otlp:\n    workload-identity:\n      provider: azure\n      azure-tenant-id: ${{ vars.AZURE_TENANT_ID }}\n      azure-client-id: ${{ vars.AZURE_CLIENT_ID }}")
	}
	if r.GitHubApp != nil && r.GitHubApp.CredentialConfig() != nil {
		return errors.New("observability.otlp.workload-identity cannot be combined with GitHub App credentials; use one authentication method only. Example:\n\nobservability:\n  otlp:\n    workload-identity:\n      provider: google\n      audience: my-audience")
	}
	return nil
}

func (r Resolved) validateAzureWorkloadIdentity() error {
	identity := r.WorkloadIdentity
	if strings.TrimSpace(identity.AzureTenantID) == "" || strings.TrimSpace(identity.AzureClientID) == "" {
		return errors.New("observability.otlp.workload-identity with provider azure requires azure-tenant-id and azure-client-id")
	}
	for _, field := range []struct{ name, value string }{
		{"azure-tenant-id", identity.AzureTenantID},
		{"azure-client-id", identity.AzureClientID},
	} {
		value := strings.TrimSpace(field.value)
		if !isDeferred(value) && !azureUUIDPattern.MatchString(value) {
			return fmt.Errorf(
				"observability.otlp.workload-identity.%s must be a UUID or a GitHub Actions expression; example: %s: ${{ vars.AZURE_%s }}",
				field.name,
				field.name,
				strings.ToUpper(strings.ReplaceAll(strings.TrimPrefix(field.name, "azure-"), "-", "_")),
			)
		}
	}
	cloudName := identity.AzureCloudName()
	cloud, known := azureClouds[cloudName]
	if !known && !isDeferred(cloudName) {
		return errors.New("observability.otlp.workload-identity.azure-cloud must be public, usgovernment, or china")
	}
	if r.UsesEnterpriseDefaults {
		return nil
	}
	for i, entry := range r.Endpoints {
		for _, item := range []struct {
			raw     string
			metrics bool
		}{{entry.URL, false}, {entry.MetricsURL, true}} {
			if item.raw != "" && !isDeferred(item.raw) && known && !IsSecureURL(item.raw, cloud.domain) {
				return fmt.Errorf(
					"%s (host: %s) must use HTTPS with a valid hostname ending in .ingest.%s and no port other than 443, or HTTP/HTTPS on loopback; example: https://dce.ingest.%s",
					r.endpointField(i, item.metrics),
					safeEndpointHost(item.raw),
					cloud.domain,
					cloud.domain,
				)
			}
		}
	}
	return nil
}

func (r Resolved) endpointField(index int, metrics bool) string {
	switch r.EndpointForm {
	case EndpointFormString:
		if metrics {
			return "observability.otlp.metrics-endpoint"
		}
		return "observability.otlp.endpoint"
	case EndpointFormObject:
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

func safeEndpointHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !safeHostnamePattern.MatchString(u.Hostname()) {
		return "unavailable"
	}
	return u.Hostname()
}
