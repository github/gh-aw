// Package observability owns decoding, import merging, metadata reference
// resolution, defaults, validation, and dry-run suppression for workflow
// observability.otlp settings.
package observability

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

var log = logger.New("workflow:observability")

var sentryEndpointExpressionPattern = actionslanguageservice.ReferencePattern(true, false, func(path []string) []string {
	if len(path) != 2 || !referenceHasPrefix(path, []string{"secrets", constants.OTELSentryEndpointSecretName}) {
		return nil
	}
	return []string{}
})

// State represents the three explicit OTLP configuration states.
type State uint8

const (
	StateUnset State = iota
	StateDisabled
	StateConfigured
)

// EndpointForm records how observability.otlp.endpoint was authored so
// validation errors name the exact frontmatter field.
type EndpointForm uint8

const (
	EndpointFormNone EndpointForm = iota
	EndpointFormString
	EndpointFormObject
	EndpointFormArray
)

// Headers holds HTTP headers for an OTLP endpoint in either map form or the
// deprecated comma-separated string form.
type Headers struct {
	Map map[string]string
	Raw string
}

// IsEmpty reports whether no headers are configured.
func (h Headers) IsEmpty() bool {
	return len(h.Map) == 0 && h.Raw == ""
}

// Clone returns a copy of Headers without sharing map storage.
func (h Headers) Clone() Headers {
	if len(h.Map) == 0 {
		return Headers{Raw: h.Raw}
	}
	return Headers{Map: maps.Clone(h.Map), Raw: h.Raw}
}

// NormalizeForEndpoint formats headers as a comma-separated key=value string
// for the target endpoint, rewriting Authorization to x-sentry-auth for Sentry
// destinations.
func (h Headers) NormalizeForEndpoint(endpoint string) string {
	if len(h.Map) > 0 {
		keys := sliceutil.SortedKeys(h.Map)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, normalizeHeaderNameForEndpoint(k, endpoint)+"="+h.Map[k])
		}
		return strings.Join(parts, ",")
	}
	if h.Raw == "" {
		return ""
	}
	return rewriteHeaderPairsForEndpoint(h.Raw, endpoint)
}

// NormalizeHeadersForEndpoint normalizes a raw header value (string or map)
// for the given endpoint URL.
func NormalizeHeadersForEndpoint(raw any, endpoint string) string {
	return DecodeHeaders(raw).NormalizeForEndpoint(endpoint)
}

// Endpoint holds one decoded OTLP collector endpoint before resolution.
type Endpoint struct {
	URL                  string
	Headers              Headers
	MetricsURL           string
	MetricsURLConfigured bool
}

// ResolvedEndpoint is an effective OTLP endpoint entry ready for env/domain
// rendering and JSON encoding into GH_AW_OTLP_ENDPOINTS.
type ResolvedEndpoint struct {
	URL                  string `json:"url"`
	Headers              string `json:"headers,omitempty"`
	MetricsURL           string `json:"metrics_url,omitempty"`
	MetricsURLConfigured bool   `json:"-"`
	MetricsHeaders       string `json:"metrics_headers,omitempty"`
}

// MarshalJSON encodes ResolvedEndpoint using the GH_AW_OTLP_ENDPOINTS wire
// format, preserving explicit empty metrics_url values when configured.
func (e ResolvedEndpoint) MarshalJSON() ([]byte, error) {
	var metricsURL *string
	if e.MetricsURLConfigured || e.MetricsURL != "" {
		metricsURL = &e.MetricsURL
	}
	return json.Marshal(struct {
		URL            string  `json:"url"`
		Headers        string  `json:"headers,omitempty"`
		MetricsURL     *string `json:"metrics_url,omitempty"`
		MetricsHeaders string  `json:"metrics_headers,omitempty"`
	}{
		URL:            e.URL,
		Headers:        e.Headers,
		MetricsURL:     metricsURL,
		MetricsHeaders: e.MetricsHeaders,
	})
}

// GitHubAppAuth holds runtime GitHub App authentication for OTLP export.
// When Credentials has required credentials, credential-based token minting is
// used; otherwise credential-less GitHub OIDC mode is used with optional Audience.
type GitHubAppAuth struct {
	Credentials *githubapp.Config
	Audience    string
}

// CredentialConfig returns the parsed GitHub App credential config when both
// client-id/app-id and private-key are configured.
func (a *GitHubAppAuth) CredentialConfig() *githubapp.Config {
	if a == nil || !a.Credentials.HasRequiredCredentials() {
		return nil
	}
	return a.Credentials
}

// IsOIDC reports whether GitHubAppAuth uses credential-less GitHub OIDC mode.
func (a *GitHubAppAuth) IsOIDC() bool {
	return a != nil && a.CredentialConfig() == nil
}

// Clone returns a deep copy of GitHubAppAuth.
func (a *GitHubAppAuth) Clone() *GitHubAppAuth {
	if a == nil {
		return nil
	}
	cp := &GitHubAppAuth{Audience: a.Audience}
	if a.Credentials != nil {
		cred := *a.Credentials
		if a.Credentials.Repositories != nil {
			cred.Repositories = slices.Clone(a.Credentials.Repositories)
		}
		if a.Credentials.Permissions != nil {
			cred.Permissions = maps.Clone(a.Credentials.Permissions)
		}
		cp.Credentials = &cred
	}
	return cp
}

// WorkloadIdentity configures cloud workload identity federation for OTLP export.
type WorkloadIdentity struct {
	Provider       string
	Audience       string
	ServiceAccount string
	AzureTenantID  string
	AzureClientID  string
	AzureCloud     string
}

// Clone returns a copy of WorkloadIdentity.
func (w *WorkloadIdentity) Clone() *WorkloadIdentity {
	if w == nil {
		return nil
	}
	cp := *w
	return &cp
}

// AzureCloudName returns the normalized Azure cloud name, defaulting to "public".
func (w *WorkloadIdentity) AzureCloudName() string {
	if w == nil {
		return "public"
	}
	cloud := strings.TrimSpace(w.AzureCloud)
	if cloud == "" {
		return "public"
	}
	return strings.ToLower(cloud)
}

// Config holds one workflow document's decoded observability section.
// Its zero value means no observability settings were configured.
type Config struct {
	State              State
	EndpointForm       EndpointForm
	Endpoints          []Endpoint
	IfMissing          string
	Attributes         map[string]string
	ResourceAttributes map[string]string
	GitHubApp          *GitHubAppAuth
	WorkloadIdentity   *WorkloadIdentity
}

// Resolved holds effective observability settings after merging main and
// imported workflow configs, resolving metadata references, and applying
// enterprise defaults. Its zero value means observability has not been resolved.
type Resolved struct {
	State                  State
	Suppressed             bool
	EndpointForm           EndpointForm
	Endpoints              []ResolvedEndpoint
	UsesEnterpriseDefaults bool
	IfMissing              string
	EffectiveIfMissing     string
	Attributes             map[string]string
	ResourceAttributes     map[string]string
	GitHubApp              *GitHubAppAuth
	WorkloadIdentity       *WorkloadIdentity

	// ImportsContributed is true when at least one import contributed endpoints,
	// attributes, resource-attributes, or github-app while main is not disabled.
	ImportsContributed bool

	// rawEndpoints preserves authored endpoint headers solely for temporary
	// ProjectRaw compatibility until follow-up reader migrations complete.
	rawEndpoints []Endpoint
}

// DryRun returns the telemetry-suppressed observability state used for dry runs
// and isolated preparation jobs.
func (Resolved) DryRun() Resolved {
	return Resolved{Suppressed: true}
}

// IsResolved reports whether Resolve or DryRun produced this value.
func (r Resolved) IsResolved() bool {
	return r.Suppressed || r.State == StateDisabled || len(r.Endpoints) > 0
}

// IsDisabled reports whether the main workflow explicitly set observability.otlp: false.
func (r Resolved) IsDisabled() bool {
	return r.State == StateDisabled
}

// IsSuppressed reports whether telemetry was suppressed via DryRun.
func (r Resolved) IsSuppressed() bool {
	return r.Suppressed
}

// PrimaryEndpoint returns the first resolved OTLP endpoint, or the zero value
// when observability is disabled, suppressed, or unresolved.
func (r Resolved) PrimaryEndpoint() ResolvedEndpoint {
	if r.Suppressed || r.State == StateDisabled || len(r.Endpoints) == 0 {
		return ResolvedEndpoint{}
	}
	return r.Endpoints[0]
}

// NeedsDefaultCredentialsCheck reports whether the runtime check validating
// enterprise default OTLP credentials should be emitted.
func (r Resolved) NeedsDefaultCredentialsCheck() bool {
	return !r.Suppressed && r.State != StateDisabled && r.UsesEnterpriseDefaults
}

// EncodeEndpoints serializes Endpoints as compact JSON for GH_AW_OTLP_ENDPOINTS.
func (r Resolved) EncodeEndpoints() string {
	return EncodeEndpoints(r.Endpoints)
}

// EncodeEndpoints serializes a slice of ResolvedEndpoint values as compact JSON.
func EncodeEndpoints(entries []ResolvedEndpoint) string {
	if len(entries) == 0 {
		return ""
	}
	b, err := json.Marshal(entries)
	if err != nil {
		log.Printf("Failed to encode OTLP endpoints: %v", err)
		return ""
	}
	return string(b)
}

// AllHeaders comma-joins non-empty normalized headers across all resolved endpoints.
func (r Resolved) AllHeaders() string {
	return AllHeaders(r.Endpoints)
}

// AllHeaders comma-joins non-empty normalized headers across entries.
func AllHeaders(entries []ResolvedEndpoint) string {
	var parts []string
	for _, e := range entries {
		if e.Headers != "" {
			parts = append(parts, e.Headers)
		}
	}
	return strings.Join(parts, ",")
}

// EncodeAttributes serializes custom span Attributes as compact JSON for GH_AW_OTLP_ATTRIBUTES.
func (r Resolved) EncodeAttributes() string {
	return EncodeAttributes(r.Attributes)
}

// EncodeAttributes serializes custom span attributes as compact JSON.
func EncodeAttributes(attrs map[string]string) string {
	if len(attrs) == 0 {
		return ""
	}
	b, err := json.Marshal(attrs)
	if err != nil {
		log.Printf("Failed to encode OTLP custom attributes: %v", err)
		return ""
	}
	return string(b)
}

// AllowedDomains returns the statically resolvable hostnames needed for
// workload identity exchange and configured OTLP trace/metrics endpoints.
func (r Resolved) AllowedDomains() []string {
	if r.Suppressed || r.State == StateDisabled {
		return nil
	}
	var domains []string
	if r.WorkloadIdentity != nil {
		switch strings.ToLower(strings.TrimSpace(r.WorkloadIdentity.Provider)) {
		case "google":
			domains = append(domains, "sts.googleapis.com", "iamcredentials.googleapis.com")
		case "azure":
			if cloud, ok := azureClouds[r.WorkloadIdentity.AzureCloudName()]; ok {
				domains = append(domains, cloud.authority)
			} else if isDeferred(r.WorkloadIdentity.AzureCloud) {
				for _, name := range []string{"public", "usgovernment", "china"} {
					domains = append(domains, azureClouds[name].authority)
				}
			}
		}
	}
	for _, e := range r.Endpoints {
		if domain := ExtractEndpointDomain(e.URL); domain != "" {
			domains = append(domains, domain)
		}
		if domain := ExtractEndpointDomain(e.MetricsURL); domain != "" {
			domains = append(domains, domain)
		}
	}
	return domains
}

// ProjectRaw builds the temporary raw observability map for readers that still
// inspect RawFrontmatter until follow-up reader migrations complete. It returns
// nil unless imports contributed and main is neither disabled nor suppressed,
// and intentionally excludes local-only fields (if-missing, workload-identity).
func (r Resolved) ProjectRaw() map[string]any {
	if !r.ImportsContributed || r.State == StateDisabled || r.Suppressed {
		return nil
	}
	newOTLP := map[string]any{}
	if !r.UsesEnterpriseDefaults && len(r.rawEndpoints) > 0 {
		endpoints := make([]any, 0, len(r.rawEndpoints))
		for _, e := range r.rawEndpoints {
			entry := map[string]any{"url": e.URL}
			if len(e.Headers.Map) > 0 {
				headersMap := make(map[string]any, len(e.Headers.Map))
				for k, v := range e.Headers.Map {
					headersMap[k] = v
				}
				entry["headers"] = headersMap
			} else if e.Headers.Raw != "" {
				entry["headers"] = e.Headers.Raw
			}
			if e.MetricsURLConfigured || e.MetricsURL != "" {
				entry["metrics-url"] = e.MetricsURL
			}
			endpoints = append(endpoints, entry)
		}
		newOTLP["endpoint"] = endpoints
	}
	if len(r.Attributes) > 0 {
		attrs := make(map[string]any, len(r.Attributes))
		for k, v := range r.Attributes {
			attrs[k] = v
		}
		newOTLP["attributes"] = attrs
	}
	if len(r.ResourceAttributes) > 0 {
		resAttrs := make(map[string]any, len(r.ResourceAttributes))
		for k, v := range r.ResourceAttributes {
			resAttrs[k] = v
		}
		newOTLP["resource-attributes"] = resAttrs
	}
	if r.GitHubApp != nil {
		appMap := map[string]any{}
		if r.GitHubApp.Credentials != nil {
			cred := r.GitHubApp.Credentials
			if cred.AppID != "" {
				appMap["client-id"] = cred.AppID
			}
			if cred.PrivateKey != "" {
				appMap["private-key"] = cred.PrivateKey
			}
			if cred.IgnoreIfMissing {
				appMap["ignore-if-missing"] = true
			}
			if cred.Owner != "" {
				appMap["owner"] = cred.Owner
			}
			if len(cred.Repositories) > 0 {
				repos := make([]any, len(cred.Repositories))
				for i, repo := range cred.Repositories {
					repos[i] = repo
				}
				appMap["repositories"] = repos
			}
			if len(cred.Permissions) > 0 {
				perms := make(map[string]any, len(cred.Permissions))
				for k, v := range cred.Permissions {
					perms[k] = v
				}
				appMap["permissions"] = perms
			}
		}
		if r.GitHubApp.Audience != "" {
			appMap["audience"] = r.GitHubApp.Audience
		}
		newOTLP["github-app"] = appMap
	}
	if len(newOTLP) == 0 {
		return nil
	}
	return map[string]any{"otlp": newOTLP}
}

// Decode decodes a workflow's observability section into Config without
// mutating section. Both main and imported workflows use this single decoder.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	obsMap, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("observability must be an object, got %T", section)
	}
	otlpRaw, exists := obsMap["otlp"]
	if !exists || otlpRaw == nil {
		return Config{}, nil
	}
	switch otlpVal := otlpRaw.(type) {
	case bool:
		if !otlpVal {
			return Config{State: StateDisabled}, nil
		}
		return Config{}, errors.New("observability.otlp must be false or an object")
	case map[string]any:
		return decodeOTLPMap(otlpVal)
	default:
		return Config{}, fmt.Errorf("observability.otlp must be false or an object, got %T", otlpRaw)
	}
}

func decodeOTLPMap(otlpMap map[string]any) (Config, error) {
	cfg := Config{State: StateConfigured}

	if endpointRaw, exists := otlpMap["endpoint"]; exists && endpointRaw != nil {
		form, endpoints, err := decodeEndpoints(endpointRaw, otlpMap)
		if err != nil {
			return Config{}, err
		}
		cfg.EndpointForm = form
		cfg.Endpoints = endpoints
	}

	if rawIfMissing, exists := otlpMap["if-missing"]; exists {
		mode, ok := rawIfMissing.(string)
		if !ok {
			return Config{}, fmt.Errorf("observability.otlp.if-missing must be a string, got %T", rawIfMissing)
		}
		cfg.IfMissing = NormalizeIfMissingMode(mode)
		if cfg.IfMissing == "" {
			return Config{}, errors.New("observability.otlp.if-missing must be one of: error, warn, ignore")
		}
	}

	cfg.Attributes = decodeStringMap(otlpMap["attributes"])
	cfg.ResourceAttributes = decodeStringMap(otlpMap["resource-attributes"])

	if rawApp, exists := otlpMap["github-app"]; exists && rawApp != nil {
		appMap, ok := rawApp.(map[string]any)
		if !ok {
			return Config{}, fmt.Errorf("observability.otlp.github-app must be an object, got %T", rawApp)
		}
		cfg.GitHubApp = decodeGitHubApp(appMap)
	}

	if rawWI, exists := otlpMap["workload-identity"]; exists && rawWI != nil {
		wiMap, ok := rawWI.(map[string]any)
		if !ok {
			return Config{}, fmt.Errorf("observability.otlp.workload-identity must be an object, got %T", rawWI)
		}
		cfg.WorkloadIdentity = decodeWorkloadIdentity(wiMap)
	}

	return cfg, nil
}

func decodeEndpoints(endpointRaw any, otlpMap map[string]any) (EndpointForm, []Endpoint, error) {
	switch ep := endpointRaw.(type) {
	case string:
		if ep == "" {
			return EndpointFormString, nil, nil
		}
		headers := DecodeHeaders(otlpMap["headers"])
		metricsURL, metricsConfigured := otlpMap["metrics-endpoint"].(string)
		return EndpointFormString, []Endpoint{{
			URL:                  ep,
			Headers:              headers,
			MetricsURL:           metricsURL,
			MetricsURLConfigured: metricsConfigured,
		}}, nil
	case map[string]any:
		if entry, ok := decodeEndpointObject(ep); ok {
			return EndpointFormObject, []Endpoint{entry}, nil
		}
		return EndpointFormObject, nil, nil
	case []any:
		var endpoints []Endpoint
		for _, item := range ep {
			itemMap, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if entry, ok := decodeEndpointObject(itemMap); ok {
				endpoints = append(endpoints, entry)
			}
		}
		return EndpointFormArray, endpoints, nil
	case []map[string]any:
		var endpoints []Endpoint
		for _, itemMap := range ep {
			if entry, ok := decodeEndpointObject(itemMap); ok {
				endpoints = append(endpoints, entry)
			}
		}
		return EndpointFormArray, endpoints, nil
	default:
		return EndpointFormNone, nil, fmt.Errorf("observability.otlp.endpoint must be a string, object, or array, got %T", endpointRaw)
	}
}

func decodeEndpointObject(ep map[string]any) (Endpoint, bool) {
	endpointURL, _ := ep["url"].(string)
	if endpointURL == "" {
		return Endpoint{}, false
	}
	metricsURL, metricsConfigured := ep["metrics-url"].(string)
	return Endpoint{
		URL:                  endpointURL,
		Headers:              DecodeHeaders(ep["headers"]),
		MetricsURL:           metricsURL,
		MetricsURLConfigured: metricsConfigured,
	}, true
}

// DecodeHeaders decodes raw OTLP headers from either map or string form.
func DecodeHeaders(raw any) Headers {
	if raw == nil {
		return Headers{}
	}
	switch v := raw.(type) {
	case string:
		return Headers{Raw: v}
	case map[string]string:
		if len(v) == 0 {
			return Headers{}
		}
		return Headers{Map: maps.Clone(v)}
	case map[string]any:
		if len(v) == 0 {
			return Headers{}
		}
		out := make(map[string]string, len(v))
		for k, val := range v {
			s, ok := val.(string)
			if !ok {
				log.Printf("OTLP headers map: value for key %q is not a string (got %T), skipping", k, val)
				continue
			}
			out[k] = s
		}
		if len(out) == 0 {
			return Headers{}
		}
		return Headers{Map: out}
	default:
		log.Printf("Unexpected type for OTLP headers: %T", raw)
		return Headers{}
	}
}

func decodeStringMap(raw any) map[string]string {
	switch attrs := raw.(type) {
	case map[string]string:
		if len(attrs) == 0 {
			return nil
		}
		out := make(map[string]string, len(attrs))
		for k, v := range attrs {
			if k != "" {
				out[k] = v
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case map[string]any:
		if len(attrs) == 0 {
			return nil
		}
		out := make(map[string]string, len(attrs))
		for k, v := range attrs {
			if s, ok := v.(string); ok && k != "" {
				out[k] = s
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return nil
	}
}

func decodeGitHubApp(appMap map[string]any) *GitHubAppAuth {
	app := githubapp.Parse(appMap)
	audience, _ := appMap["audience"].(string)
	auth := &GitHubAppAuth{Audience: audience}
	if app.HasRequiredCredentials() {
		auth.Credentials = app
	}
	return auth
}

func decodeWorkloadIdentity(wiMap map[string]any) *WorkloadIdentity {
	provider, _ := wiMap["provider"].(string)
	audience, _ := wiMap["audience"].(string)
	serviceAccount, _ := wiMap["service-account"].(string)
	tenantID, _ := wiMap["azure-tenant-id"].(string)
	clientID, _ := wiMap["azure-client-id"].(string)
	cloud, _ := wiMap["azure-cloud"].(string)
	return &WorkloadIdentity{
		Provider:       provider,
		Audience:       audience,
		ServiceAccount: serviceAccount,
		AzureTenantID:  tenantID,
		AzureClientID:  clientID,
		AzureCloud:     cloud,
	}
}

// Resolve merges main and ordered imported observability configs, resolves
// metadata references against rootMetadata without mutating any input map,
// normalizes endpoint headers, and applies enterprise defaults.
//
// Precedence:
//   - Main observability.otlp: false blocks all imports and enterprise defaults.
//   - Imported observability.otlp: false has no effect.
//   - Endpoints deduplicate by URL (main first, then imports in order; first wins).
//   - Attributes, resource-attributes, and github-app merge main-wins, then first-import-wins.
//   - if-missing and workload-identity are local to main and never inherited from imports.
func Resolve(main Config, imports []Config, rootMetadata map[string]any) (Resolved, error) {
	if main.State == StateDisabled {
		return Resolved{State: StateDisabled}, nil
	}

	importsContributed := false
	for _, imp := range imports {
		if imp.State != StateDisabled && importHasContribution(imp) {
			importsContributed = true
			break
		}
	}

	seen := make(map[string]struct{})
	var mergedEndpoints []Endpoint
	for _, ep := range main.Endpoints {
		if ep.URL == "" {
			continue
		}
		if importsContributed && setutil.Contains(seen, ep.URL) {
			continue
		}
		seen[ep.URL] = struct{}{}
		mergedEndpoints = append(mergedEndpoints, Endpoint{
			URL:                  ep.URL,
			Headers:              ep.Headers.Clone(),
			MetricsURL:           ep.MetricsURL,
			MetricsURLConfigured: ep.MetricsURLConfigured,
		})
	}

	mergedAttrs := mergeMissingStringKeys(nil, main.Attributes)
	mergedResourceAttrs := mergeMissingStringKeys(nil, main.ResourceAttributes)
	mergedGitHubApp := main.GitHubApp.Clone()

	for _, imp := range imports {
		if imp.State == StateDisabled {
			continue
		}
		for _, ep := range imp.Endpoints {
			if ep.URL != "" && !setutil.Contains(seen, ep.URL) {
				seen[ep.URL] = struct{}{}
				mergedEndpoints = append(mergedEndpoints, Endpoint{
					URL:                  ep.URL,
					Headers:              ep.Headers.Clone(),
					MetricsURL:           ep.MetricsURL,
					MetricsURLConfigured: ep.MetricsURL != "",
				})
			}
		}
		mergedAttrs = mergeMissingStringKeys(mergedAttrs, imp.Attributes)
		mergedResourceAttrs = mergeMissingStringKeys(mergedResourceAttrs, imp.ResourceAttributes)
		if mergedGitHubApp == nil && imp.GitHubApp != nil {
			mergedGitHubApp = imp.GitHubApp.Clone()
		}
	}

	if err := resolveMetadataReferencesInPlace(mergedAttrs, rootMetadata, "attributes"); err != nil {
		return Resolved{}, err
	}
	if err := resolveMetadataReferencesInPlace(mergedResourceAttrs, rootMetadata, "resource-attributes"); err != nil {
		return Resolved{}, err
	}

	state := main.State
	if state == StateUnset && importsContributed {
		state = StateConfigured
	}
	endpointForm := main.EndpointForm
	if importsContributed {
		endpointForm = EndpointFormArray
	}

	var resolvedEndpoints []ResolvedEndpoint
	usesEnterpriseDefaults := false
	if len(mergedEndpoints) > 0 {
		resolvedEndpoints = make([]ResolvedEndpoint, 0, len(mergedEndpoints))
		for _, ep := range mergedEndpoints {
			metricsHeaders := ""
			if ep.MetricsURL != "" {
				metricsHeaders = ep.Headers.NormalizeForEndpoint(ep.MetricsURL)
			}
			resolvedEndpoints = append(resolvedEndpoints, ResolvedEndpoint{
				URL:                  ep.URL,
				Headers:              ep.Headers.NormalizeForEndpoint(ep.URL),
				MetricsURL:           ep.MetricsURL,
				MetricsURLConfigured: ep.MetricsURLConfigured,
				MetricsHeaders:       metricsHeaders,
			})
		}
	} else {
		usesEnterpriseDefaults = true
		resolvedEndpoints = []ResolvedEndpoint{{
			URL:     compilerenv.BuildDefaultOTLPEndpointExpression(),
			Headers: compilerenv.BuildDefaultOTLPHeadersExpression(),
		}}
	}

	ifMissing := NormalizeIfMissingMode(main.IfMissing)
	effectiveIfMissing := ifMissing
	if usesEnterpriseDefaults && effectiveIfMissing == "" {
		// Enterprise defaults are opt-in via Actions variables/secrets, so unset
		// runtime values must not fail the workflow.
		effectiveIfMissing = "ignore"
	}

	return Resolved{
		State:                  state,
		EndpointForm:           endpointForm,
		Endpoints:              resolvedEndpoints,
		UsesEnterpriseDefaults: usesEnterpriseDefaults,
		IfMissing:              ifMissing,
		EffectiveIfMissing:     effectiveIfMissing,
		Attributes:             mergedAttrs,
		ResourceAttributes:     mergedResourceAttrs,
		GitHubApp:              mergedGitHubApp,
		WorkloadIdentity:       main.WorkloadIdentity.Clone(),
		ImportsContributed:     importsContributed,
		rawEndpoints:           mergedEndpoints,
	}, nil
}

func importHasContribution(imp Config) bool {
	return len(imp.Endpoints) > 0 || len(imp.Attributes) > 0 || len(imp.ResourceAttributes) > 0 || imp.GitHubApp != nil
}

func mergeMissingStringKeys(dst, src map[string]string) map[string]string {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]string, len(src))
	}
	for k, v := range src {
		if _, exists := dst[k]; !exists {
			dst[k] = v
		}
	}
	return dst
}

// NormalizeIfMissingMode returns a validated if-missing mode ("error", "warn",
// or "ignore"), or empty string when unset or invalid.
func NormalizeIfMissingMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "error", "warn", "ignore":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return ""
	}
}

// ExtractEndpointDomain parses a static OTLP endpoint URL and returns its
// hostname, or empty string for GitHub Actions expressions and invalid URLs.
func ExtractEndpointDomain(endpoint string) string {
	if endpoint == "" {
		return ""
	}
	if strings.Contains(endpoint, "${{") {
		log.Printf("OTLP endpoint is a GitHub Actions expression, skipping domain extraction: %s", endpoint)
		return ""
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		log.Printf("Failed to extract domain from OTLP endpoint %q: %v", endpoint, err)
		return ""
	}
	host := parsed.Hostname()
	log.Printf("Extracted OTLP domain: %s", host)
	return host
}

// GoogleWIFAudiences derives the canonical GitHub OIDC and Google STS audiences
// from a Google Workload Identity Provider resource string.
func GoogleWIFAudiences(provider string) (githubAudience string, stsAudience string) {
	trimmed := strings.TrimSpace(provider)
	if trimmed == "" {
		return "", ""
	}
	resource := trimmed
	switch {
	case strings.HasPrefix(resource, "https://iam.googleapis.com/"):
		resource = strings.TrimPrefix(resource, "https://iam.googleapis.com/")
	case strings.HasPrefix(resource, "//iam.googleapis.com/"):
		resource = strings.TrimPrefix(resource, "//iam.googleapis.com/")
	}
	return "https://iam.googleapis.com/" + resource, "//iam.googleapis.com/" + resource
}

func rewriteHeaderPairsForEndpoint(raw, endpoint string) string {
	if !shouldRewriteAuthorizationForSentry(endpoint) || !strings.Contains(raw, "=") {
		return raw
	}
	if strings.Contains(raw, "Authorization=Sentry sentry_version=") && strings.Contains(raw, ", sentry_key=") {
		log.Printf("Detected Sentry auth value with commas in string form - this may cause parsing errors. Use map form for headers instead: map[string]any{\"Authorization\": \"...\"}")
	}
	pairs := strings.Split(raw, ",")
	for i, pair := range pairs {
		key, value, found := strings.Cut(pair, "=")
		if !found {
			continue
		}
		pairs[i] = normalizeHeaderNameForEndpoint(strings.TrimSpace(key), endpoint) + "=" + value
	}
	return strings.Join(pairs, ",")
}

func normalizeHeaderNameForEndpoint(name, endpoint string) string {
	if shouldRewriteAuthorizationForSentry(endpoint) && strings.EqualFold(strings.TrimSpace(name), "Authorization") {
		return "x-sentry-auth"
	}
	return name
}

func shouldRewriteAuthorizationForSentry(endpoint string) bool {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		return false
	}
	lowerTrimmed := strings.ToLower(trimmed)

	if parsed, err := url.Parse(trimmed); err == nil {
		if host := strings.ToLower(parsed.Hostname()); host != "" { //nolint:tolowerequalfold
			return strings.Contains(host, "sentry")
		}
	}
	if isWholeExpression(trimmed) {
		return sentryEndpointExpressionPattern.MatchString(trimmed)
	}
	return strings.Contains(lowerTrimmed, "sentry")
}

func isWholeExpression(source string) bool {
	spans, err := actionslanguageservice.ExtractExpressions(source)
	return err == nil && len(spans) == 1 && spans[0].Start == 0 && spans[0].End == len(source)
}
