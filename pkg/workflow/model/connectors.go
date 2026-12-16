package model

import (
	"crypto/sha256"
	"fmt"
	"path"

	"github.com/github/gh-aw/pkg/connectors"
)

func (config *WorkflowConnector) AzureRoute(secret string) *ConnectorAzureOIDC {
	for name, azure := range config.AzureOIDC {
		if ConnectorAppSecret(config.Alias, name) == secret {
			return azure
		}
	}
	return nil
}

// ConnectorWebhookSource is receiver-owned source policy, not sender evidence.
type ConnectorWebhookSource struct {
	ID                  string                            `json:"id"`
	Alias               string                            `json:"alias"`
	Trigger             string                            `json:"trigger"`
	Digest              string                            `json:"digest"`
	VerificationProfile string                            `json:"verification_profile"`
	NativeEvents        []string                          `json:"native_events"`
	Normalize           map[string]string                 `json:"normalize"`
	Types               map[string]string                 `json:"types,omitempty"`
	Origins             []string                          `json:"origins"`
	EvaluationVersion   string                            `json:"evaluation_version,omitempty"`
	When                *connectors.EventPredicate        `json:"when,omitempty"`
	Filters             map[string]connectors.EventFilter `json:"filters,omitempty"`
	Variants            []connectors.EventVariant         `json:"variants,omitempty"`
	URLIdentity         string                            `json:"url_identity,omitempty"`
	URLPathPrefix       string                            `json:"url_path_prefix,omitempty"`
}

const ConnectorAppSecretPrefix = "GH_AW_CONNECTOR_APP_"

type ConnectorGitHubApp struct {
	GitHubAppConfig
	LegacyAppID string `json:"app-id,omitempty"`
	Phase       string `json:"-" yaml:"-"`
}

func ConnectorAppSecret(alias, credential string) string {
	digest := sha256.Sum256([]byte(path.Join(alias, credential)))
	return fmt.Sprintf("%s%X", ConnectorAppSecretPrefix, digest[:16])
}

type ConnectorInferenceSelection struct {
	Connector string `json:"connector"`
	Profile   string `json:"profile"`
	Model     string `json:"model"`
}

// ResolvedConnectorInference is compiler-only. It is never a connector tool plan.
type ResolvedConnectorInference struct {
	Selection    ConnectorInferenceSelection
	Env          map[string]string
	Auth         *EngineAuthConfig
	AuthExpanded bool `json:"-" yaml:"-"`
	// AllowedDomains are the firewall hosts the selected profile requires.
	AllowedDomains []string
	// ModelCatalogDisabled mirrors the profile's `model-catalog: false`.
	ModelCatalogDisabled bool
}

type ConnectorInferenceAuthProvenance struct {
	Inference *ResolvedConnectorInference `json:"-" yaml:"-"`
	Auth      *EngineAuthConfig           `json:"-" yaml:"-"`
}

type ConnectorAzureOIDC struct {
	TenantID string `json:"azure-tenant-id"`
	ClientID string `json:"azure-client-id"`
	Scope    string `json:"azure-scope"`
	Audience string `json:"audience,omitempty"`
	Cloud    string `json:"azure-cloud,omitempty"`
	// AgentID is an optional Entra agent identity. When set, ClientID is its
	// agent identity blueprint and broker tokens are issued to the agent.
	AgentID string `json:"azure-agent-id,omitempty"`
}

func (azure *ConnectorAzureOIDC) EngineAuth() *EngineAuthConfig {
	return &EngineAuthConfig{
		Type: "github-oidc", Provider: "azure",
		AzureTenantID: azure.TenantID, AzureClientID: azure.ClientID, AzureScope: azure.Scope,
		Audience: azure.Audience, AzureCloud: azure.Cloud,
	}
}

// loginHost returns the Entra authority host for the configured Azure cloud.
func (azure *ConnectorAzureOIDC) LoginHost() string {
	switch azure.Cloud {
	case "usgovernment":
		return "login.microsoftonline.us"
	case "china":
		return "login.chinacloudapi.cn"
	default:
		return "login.microsoftonline.com"
	}
}

type ConnectorGitHubOIDC struct {
	Audience string `json:"audience"`
	Phase    string `json:"-" yaml:"-"`
}

const (
	// Match the conservative native Linear default, not arbitrary custom scripts:
	// one attempted proposal per selected operation unless the workflow opts in.
	ConnectorDefaultMax = 1
	ConnectorMaximumMax = 100
)

// ConnectorOperationOptions holds workflow-owned delivery controls and replay data.
type ConnectorOperationOptions struct {
	Max     int              `json:"max"`
	Staged  *TemplatableBool `json:"staged,omitempty"`
	Samples []map[string]any `json:"samples,omitempty"`
}

func (config *WorkflowConnector) OperationOptions(operation string) ConnectorOperationOptions {
	if options, ok := config.SafeOutputOptions[operation]; ok {
		return options
	}
	return ConnectorOperationOptions{Max: ConnectorDefaultMax}
}

// ConnectorState consolidates all compiler-resolved connector state on
// WorkflowData: resolved per-connector plans, compiled webhook subscriptions (from connector
// triggers and native gateway-dispatch), and connector inference-auth
// provenance.
//
// Unlike the post-schema feature slices, connectors normalize authored
// declarations and selections before schema validation. The compiler resolves
// plans and expands native settings after schema validation, before downstream
// builders and feature slices run.
type ConnectorState struct {
	Resolved             map[string]*WorkflowConnector
	WebhookSubscriptions []WebhookSubscription
	InferenceAuth        *ConnectorInferenceAuthProvenance `json:"-" yaml:"-"`
}

// WorkflowConnector is the compiler-resolved service, not an all-or-nothing
// integration. Each runtime receives only its selected phase snapshot.
type WorkflowConnector struct {
	Experimental      bool
	Docs              []string
	Plan              *connectors.Plan
	Agent             *connectors.Plan
	Context           *connectors.Plan
	SafeOutputs       *connectors.Plan
	SafeOutputPlan    string
	SafeOutputOptions map[string]ConnectorOperationOptions
	ContextArgs       map[string]map[string]any
	Alias             string
	GitHubApps        map[string]*ConnectorGitHubApp
	OIDCTokens        map[string]*ConnectorGitHubOIDC
	AzureOIDC         map[string]*ConnectorAzureOIDC
	Inference         *ResolvedConnectorInference
}

// WebhookCondition uses strict typed equality: AND between conditions, OR between
// values and array elements. Missing and null payload values never match.
type WebhookCondition struct {
	Filter    string   `json:"filter"`
	Path      []string `json:"path"`
	Operator  string   `json:"operator"`
	ValueType string   `json:"value_type"`
	Values    []any    `json:"values"`
}

// WebhookContext maps the inline envelope into the standard GitHub context.
type WebhookContext struct {
	Envelope   string `json:"envelope"`
	AWContext  string `json:"aw_context"`
	Event      string `json:"event"`
	Deliveries string `json:"deliveries"`
	Items      string `json:"items"`
}

// WebhookBatch declares receiver-side homogeneous batching and delivery identity.
type WebhookBatch struct {
	Mode          string `json:"mode"`
	DeduplicateBy string `json:"deduplicate_by"`
}

// WebhookDispatch is the routing contract for a subscription.
// Repository is resolved against the repository containing the compiled workflow,
// not the repository in the incoming webhook payload.
type WebhookDispatch struct {
	Repository        string                    `json:"repository"`
	Method            string                    `json:"method"`
	EventType         string                    `json:"event_type"`
	Workflow          string                    `json:"workflow"`
	PayloadProjection *WebhookPayloadProjection `json:"payload_projection,omitempty"`
	Context           WebhookContext            `json:"context"`
	Batch             WebhookBatch              `json:"batch"`
	MaxPayloadBytes   int                       `json:"max_payload_bytes"`
	MaxRequestBytes   int                       `json:"max_request_bytes"`
}

// WebhookPayloadProjection limits the source payload fields forwarded by CAO.
type WebhookPayloadProjection struct {
	Policy string `json:"policy"`
}

// WebhookSubscription is the compiler's versioned filter and routing declaration.
type WebhookSubscription struct {
	Connector             *ConnectorWebhookSource       `json:"connector,omitempty"`
	Provider              string                        `json:"provider,omitempty"`
	NativeEvents          []string                      `json:"native_events,omitempty"`
	ActivityNormalization *WebhookActivityNormalization `json:"activity_normalization,omitempty"`
	CommandFilter         *WebhookCommandFilter         `json:"command_filter,omitempty"`
	SchemaVersion         int                           `json:"schema_version"`
	Event                 string                        `json:"event"`
	Types                 []string                      `json:"types"`
	Repos                 []string                      `json:"repos,omitempty"`
	Orgs                  []string                      `json:"orgs,omitempty"`
	Conditions            []WebhookCondition            `json:"conditions"`
	// AnyOf requires a complete group to match, in addition to Conditions.
	AnyOf    [][]WebhookCondition `json:"any_of,omitempty"`
	Dispatch WebhookDispatch      `json:"dispatch"`
}

// WebhookCommandFilter declares receiver-side command matching and consumption.
type WebhookCommandFilter struct {
	Policy      string   `json:"policy"`
	Names       []string `json:"names"`
	Events      []string `json:"events"`
	Strategy    string   `json:"strategy"`
	RemoveLabel *bool    `json:"remove_label,omitempty"`
}

// WebhookActivityNormalization identifies the documented, payload-only policy
// that maps native provider updates to GitHub-style issue activity names.
type WebhookActivityNormalization struct {
	Policy string `json:"policy"`
}
