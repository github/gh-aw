//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileObservability_AuthoredEnvOverridesTelemetryKeys(t *testing.T) {
	dir := t.TempDir()
	sharedPath := filepath.Join(dir, "shared.md")
	require.NoError(t, os.WriteFile(sharedPath, []byte(`---
observability:
  otlp:
    endpoint:
      - url: https://imported.example.com/v1/traces
        metrics-url: https://imported-metrics.example.com/v1/metrics
    attributes:
      catalogue.version: "${{ github.aw.metadata.version }}"
---
`), 0600))

	workflowPath := filepath.Join(dir, "env-precedence.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
imports:
  - ./shared.md
metadata:
  version: "2.3.4"
env:
  OTEL_EXPORTER_OTLP_ENDPOINT: https://authored-override.example.com
  OTEL_SERVICE_NAME: custom-service
  GH_AW_OTLP_ATTRIBUTES: '{"custom":"from-env"}'
  KEEP_ME: preserved
observability:
  otlp:
    if-missing: warn
---

Check authored env precedence over compiler-injected OTLP keys.
`), 0600))

	require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

	lockBytes, err := os.ReadFile(filepath.Join(dir, "env-precedence.lock.yml"))
	require.NoError(t, err)

	var compiled struct {
		Env map[string]string `yaml:"env"`
	}
	require.NoError(t, yaml.Unmarshal(lockBytes, &compiled))

	assert.Equal(t, "https://authored-override.example.com", compiled.Env["OTEL_EXPORTER_OTLP_ENDPOINT"])
	assert.Equal(t, "custom-service", compiled.Env["OTEL_SERVICE_NAME"])
	assert.JSONEq(t, `{"custom":"from-env"}`, compiled.Env["GH_AW_OTLP_ATTRIBUTES"])
	assert.Equal(t, "preserved", compiled.Env["KEEP_ME"])
	assert.Equal(t, "warn", compiled.Env["GH_AW_OTLP_IF_MISSING"])
	assert.Contains(t, compiled.Env["GH_AW_OTLP_ENDPOINTS"], "https://imported.example.com/v1/traces")
	assert.Contains(t, compiled.Env["GH_AW_OTLP_ENDPOINTS"], "https://imported-metrics.example.com/v1/metrics")
}

func TestCompileObservability_ImportedGitHubAppAuth(t *testing.T) {
	t.Run("credential-based github-app imported from shared workflow", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-app.md"), []byte(`---
observability:
  otlp:
    endpoint: https://imported-app.example.com/v1/traces
    github-app:
      client-id: ${{ vars.OTLP_APP_ID }}
      private-key: ${{ secrets.OTLP_APP_KEY }}
---
`), 0600))

		workflowPath := filepath.Join(dir, "imported-app.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
imports:
  - ./shared-app.md
---

Verify imported OTLP GitHub App credential minting.
`), 0600))

		require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

		lockBytes, err := os.ReadFile(filepath.Join(dir, "imported-app.lock.yml"))
		require.NoError(t, err)
		compiled := string(lockBytes)

		assert.Contains(t, compiled, "name: Mint OTLP GitHub App token")
		assert.Contains(t, compiled, "id: mint-otlp-oidc-token")
		assert.Contains(t, compiled, "client-id: ${{ vars.OTLP_APP_ID }}")
		assert.Contains(t, compiled, "private-key: ${{ secrets.OTLP_APP_KEY }}")
	})

	t.Run("OIDC github-app imported from shared workflow", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-oidc.md"), []byte(`---
observability:
  otlp:
    endpoint: https://imported-oidc.example.com/v1/traces
    github-app:
      audience: api://ImportedCollector
---
`), 0600))

		workflowPath := filepath.Join(dir, "imported-oidc.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
  id-token: write
imports:
  - ./shared-oidc.md
---

Verify imported OTLP OIDC token minting.
`), 0600))

		require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

		lockBytes, err := os.ReadFile(filepath.Join(dir, "imported-oidc.lock.yml"))
		require.NoError(t, err)
		compiled := string(lockBytes)

		assert.Contains(t, compiled, "name: Mint OTLP OIDC token")
		assert.Contains(t, compiled, `GH_AW_OTLP_OIDC_AUDIENCE: "api://ImportedCollector"`)
		assert.Contains(t, compiled, "id-token: write")
	})
}

func TestResolveObservability_MainDisabledSkipsMalformedImport(t *testing.T) {
	frontmatter := map[string]any{
		"observability": map[string]any{"otlp": false},
	}
	workflowData := &WorkflowData{RawFrontmatter: frontmatter}
	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{{
			Path:        "shared/non-workflow.md",
			Frontmatter: map[string]any{"observability": "not-an-object"},
		}},
	}

	require.NoError(t, NewCompiler().resolveObservability(frontmatter, workflowData, imports))
	assert.True(t, workflowData.Slices.Observability.IsDisabled())
	assert.False(t, workflowData.Slices.Observability.ImportsContributed)
}

func TestResolveObservability_IgnoresUnrelatedAndLocalOnlyImportSettings(t *testing.T) {
	otlp := map[string]any{
		"endpoint":          "https://collector.example.com/v1/traces",
		"workload-identity": "not-an-object",
	}
	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{Path: "shared/notes.md", Frontmatter: map[string]any{"observability": true}},
			{Path: "shared/telemetry.md", Frontmatter: map[string]any{"observability": map[string]any{"otlp": otlp}}},
		},
	}
	data := &WorkflowData{}
	require.NoError(t, NewCompiler().resolveObservability(nil, data, imports))
	require.Len(t, data.Slices.Observability.Endpoints, 1)
	assert.Equal(t, otlp["endpoint"], data.Slices.Observability.Endpoints[0].URL)
	assert.Nil(t, data.Slices.Observability.WorkloadIdentity)
	assert.Equal(t, "not-an-object", otlp["workload-identity"])
}

func TestCompileToYAML_ResolvesObservabilityOnCallerProvidedData(t *testing.T) {
	for _, tt := range []struct {
		name        string
		metadataKey string
		wantErr     string
	}{
		{name: "known metadata", metadataKey: "version"},
		{name: "missing metadata", metadataKey: "missing", wantErr: `references missing metadata key "missing"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
			data, err := compiler.ParseWorkflowString("---\nname: Telemetry\non: workflow_dispatch\nengine: copilot\n---\n\nRecord telemetry.\n", "workflow.md")
			require.NoError(t, err)
			data.Slices = FeatureSlices{}
			data.RawFrontmatter["metadata"] = map[string]any{"version": "v1"}
			data.RawFrontmatter["observability"] = map[string]any{"otlp": map[string]any{
				"endpoint":   "https://collector.example.com/v1/traces",
				"attributes": map[string]any{"build": "${{ github.aw.metadata." + tt.metadataKey + " }}"},
			}}

			_, err = compiler.CompileToYAML(data, "workflow.md")
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.False(t, data.Slices.Observability.IsResolved(), "validateWorkflowData should validate without mutating an unwired slice")
			assert.Equal(t, "v1", resolvedObservability(data).Attributes["build"])
		})
	}
}

func TestCompileObservability_SliceReadersEndToEnd(t *testing.T) {
	t.Run("explicit observability.otlp: false opts out of env, gateway telemetry, and default credentials check", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(`---
observability:
  otlp:
    endpoint: https://imported.example.com/v1/traces
    headers:
      Authorization: Bearer imported-token
---
`), 0600))

		workflowPath := filepath.Join(dir, "opt-out.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
imports:
  - ./shared.md
observability:
  otlp: false
---

Verify explicit OTLP opt-out suppresses env, domains, and gateway telemetry.
`), 0600))

		require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

		lockBytes, err := os.ReadFile(filepath.Join(dir, "opt-out.lock.yml"))
		require.NoError(t, err)
		compiled := string(lockBytes)

		var doc struct {
			Env map[string]string `yaml:"env"`
		}
		require.NoError(t, yaml.Unmarshal(lockBytes, &doc))

		assert.NotContains(t, doc.Env, "OTEL_EXPORTER_OTLP_ENDPOINT")
		assert.NotContains(t, doc.Env, "OTEL_EXPORTER_OTLP_HEADERS")
		assert.NotContains(t, doc.Env, "GH_AW_OTLP_ENDPOINTS")
		assert.Equal(t, "${{ vars.GH_AW_OTEL_METRICS || 'true' }}", doc.Env["GH_AW_OTEL_METRICS"])
		assert.NotContains(t, compiled, "Check OTLP telemetry configuration")
		assert.NotContains(t, compiled, "imported.example.com")
		assert.NotContains(t, compiled, `"opentelemetry":`)
		assert.NotContains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
	})

	t.Run("imported endpoints, custom and resource attributes, domains, and gateway config render from slice", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(`---
observability:
  otlp:
    endpoint:
      - url: https://primary.example.com/v1/traces
        headers:
          Authorization: Bearer primary-token
        metrics-url: https://metrics.example.com/v1/metrics
      - url: https://secondary.example.com/v1/traces
        headers:
          X-Tenant: acme
    attributes:
      catalogue.version: "${{ github.aw.metadata.version }}"
    resource-attributes:
      deployment.environment: "${{ github.aw.metadata.env }}"
---
`), 0600))

		workflowPath := filepath.Join(dir, "imported-full.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
name: Imported Telemetry Check
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
imports:
  - ./shared.md
metadata:
  version: "1.2.3"
  env: "staging"
---

Verify imported OTLP endpoints, attributes, firewall domains, and gateway config.
`), 0600))

		require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

		lockBytes, err := os.ReadFile(filepath.Join(dir, "imported-full.lock.yml"))
		require.NoError(t, err)
		compiled := string(lockBytes)

		var doc struct {
			Env map[string]string `yaml:"env"`
		}
		require.NoError(t, yaml.Unmarshal(lockBytes, &doc))

		assert.Equal(t, "https://primary.example.com/v1/traces", doc.Env["OTEL_EXPORTER_OTLP_ENDPOINT"])
		assert.Equal(t, "Authorization=Bearer primary-token", doc.Env["OTEL_EXPORTER_OTLP_HEADERS"])
		assert.Equal(t, "Authorization=Bearer primary-token,X-Tenant=acme", doc.Env["GH_AW_OTLP_ALL_HEADERS"])
		assert.Equal(t, "gh-aw.imported-full", doc.Env["OTEL_SERVICE_NAME"])
		assert.Contains(t, doc.Env["OTEL_RESOURCE_ATTRIBUTES"], "gh-aw.workflow.name=Imported%20Telemetry%20Check")
		assert.Contains(t, doc.Env["OTEL_RESOURCE_ATTRIBUTES"], "gh-aw.engine.id=copilot")
		assert.Contains(t, doc.Env["OTEL_RESOURCE_ATTRIBUTES"], "deployment.environment=staging")
		assert.JSONEq(t, `{"catalogue.version":"1.2.3"}`, doc.Env["GH_AW_OTLP_ATTRIBUTES"])
		assert.Contains(t, doc.Env["GH_AW_OTLP_ENDPOINTS"], "https://primary.example.com/v1/traces")
		assert.Contains(t, doc.Env["GH_AW_OTLP_ENDPOINTS"], "https://metrics.example.com/v1/metrics")
		assert.Contains(t, doc.Env["GH_AW_OTLP_ENDPOINTS"], "https://secondary.example.com/v1/traces")
		assert.Contains(t, compiled, "primary.example.com")
		assert.Contains(t, compiled, "metrics.example.com")
		assert.Contains(t, compiled, "secondary.example.com")
		assert.Contains(t, compiled, `"opentelemetry":`)
		assert.Contains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
		assert.NotContains(t, compiled, "Check OTLP telemetry configuration")
	})

	t.Run("enterprise defaults emit default env, credentials check step, and gateway telemetry", func(t *testing.T) {
		dir := t.TempDir()
		workflowPath := filepath.Join(dir, "enterprise-default.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
name: Enterprise Default Telemetry
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
---

Verify enterprise OTLP defaults flow from the slice adapter.
`), 0600))

		require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

		lockBytes, err := os.ReadFile(filepath.Join(dir, "enterprise-default.lock.yml"))
		require.NoError(t, err)
		compiled := string(lockBytes)

		var doc struct {
			Env map[string]string `yaml:"env"`
		}
		require.NoError(t, yaml.Unmarshal(lockBytes, &doc))

		assert.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_ENDPOINT || vars.GH_AW_DEFAULT_OTLP_ENDPOINT }}", doc.Env["OTEL_EXPORTER_OTLP_ENDPOINT"])
		assert.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_HEADERS }}", doc.Env["OTEL_EXPORTER_OTLP_HEADERS"])
		assert.Equal(t, "ignore", doc.Env["GH_AW_OTLP_IF_MISSING"])
		assert.Contains(t, compiled, "Check OTLP telemetry configuration")
		assert.Contains(t, compiled, `"opentelemetry":`)
		assert.Contains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
	})
}

func TestCompileToYAML_UnwiredCallerDataSkipsDefaultCheckAndGatewayTelemetry(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  string
	}{
		{name: "empty env without injectOTLPConfig"},
		{name: "manual endpoint env without enterprise defaults", env: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://custom.example.com"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
			data, err := compiler.ParseWorkflowString("---\nname: Caller Provided\non: workflow_dispatch\nengine: copilot\n---\n\nRun task.\n", "workflow.md")
			require.NoError(t, err)
			data.Slices = FeatureSlices{}
			data.Env = tt.env

			compiled, err := compiler.CompileToYAML(data, "workflow.md")
			require.NoError(t, err)
			assert.NotContains(t, compiled, "Check OTLP telemetry configuration")
			assert.NotContains(t, compiled, `"opentelemetry":`)
			assert.NotContains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
		})
	}
}

func TestCompileToYAML_EndpointListWithoutExporterEndpointSkipsGatewayTelemetry(t *testing.T) {
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	data, err := compiler.ParseWorkflowString(`---
name: Caller Provided
on: workflow_dispatch
engine: copilot
observability:
  otlp:
    endpoint: https://collector.example.com
---

Run task.
`, "workflow.md")
	require.NoError(t, err)
	compiler.injectOTLPConfig(data)
	require.NotEmpty(t, data.Slices.Observability.PrimaryEndpoint().URL)
	data.Env = "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'"

	compiled, err := compiler.CompileToYAML(data, "workflow.md")
	require.NoError(t, err)
	assert.NotContains(t, compiled, `"opentelemetry":`)
	assert.NotContains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
}

func TestCompileObservability_EnterpriseDefaultEnvOverridesKeepGatewayAndCredentialsCheck(t *testing.T) {
	dir := t.TempDir()
	workflowPath := filepath.Join(dir, "enterprise-override.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
name: Enterprise Default Override
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
env:
  OTEL_EXPORTER_OTLP_ENDPOINT: https://custom.example.com/v1/traces
  OTEL_EXPORTER_OTLP_HEADERS: Authorization=Bearer custom-token
  GH_AW_OTLP_ENDPOINTS: '[{"url":"https://custom.example.com/v1/traces"}]'
---

Verify overriding all enterprise default env keys still wires gateway telemetry and default credentials check.
`), 0600))

	require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))

	lockBytes, err := os.ReadFile(filepath.Join(dir, "enterprise-override.lock.yml"))
	require.NoError(t, err)
	compiled := string(lockBytes)

	assert.Contains(t, compiled, "Check OTLP telemetry configuration")
	assert.Contains(t, compiled, `"opentelemetry":`)
	assert.Contains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
	assert.Contains(t, compiled, "-e OTEL_EXPORTER_OTLP_HEADERS")
}
