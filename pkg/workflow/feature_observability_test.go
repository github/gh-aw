//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/model"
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

func TestCompileObservability_EmptyMetricsURLParity(t *testing.T) {
	const workflow = `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
`
	const endpoint = `observability:
  otlp:
    endpoint:
      url: https://trace.example.com/v1/traces
      metrics-url: ''
`
	for _, source := range []string{"main", "imported"} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			frontmatter := endpoint
			if source == "imported" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\n"+endpoint+"---\n"), 0600))
				frontmatter = "imports:\n  - ./shared.md\n"
			}
			workflowPath := filepath.Join(dir, "workflow.md")
			require.NoError(t, os.WriteFile(workflowPath, []byte(workflow+frontmatter+"---\n\nRecord telemetry.\n"), 0600))

			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
			lockBytes, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
			require.NoError(t, err)

			var compiled struct {
				Env map[string]string `yaml:"env"`
			}
			require.NoError(t, yaml.Unmarshal(lockBytes, &compiled))
			assert.JSONEq(t, `[{"url":"https://trace.example.com/v1/traces","metrics_url":""}]`, compiled.Env["GH_AW_OTLP_ENDPOINTS"])
		})
	}
}

func TestCompileObservability_FederatedGitHubApp(t *testing.T) {
	jobs := compileContinueOnErrorTestWorkflow(t, `observability:
  otlp:
    endpoint: https://trace.example.com/v1/traces
    github-app:
      client-id: ${{ vars.OTLP_CLIENT_ID }}
      workload-federation: true
`)
	mints := 0
	for name, job := range jobs {
		steps, _ := job["steps"].([]any)
		for _, raw := range steps {
			step := raw.(map[string]any)
			if step["id"] != otlpOIDCMintStepID {
				continue
			}
			mints++
			require.Contains(t, step["uses"], "actions/create-github-app-token@")
			with := step["with"].(map[string]any)
			assert.Equal(t, "${{ vars.OTLP_CLIENT_ID }}", with["client-id"])
			assert.NotContains(t, with, "private-key")
			assert.Equal(t, "write", job["permissions"].(map[string]any)["id-token"], name)
		}
	}
	require.Positive(t, mints)
}

func TestCompileObservability_ImportedGitHubAppAuth(t *testing.T) {
	t.Run("credential-based github-app imported from shared workflow and suppressed in dry run", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-app.md"), []byte(`---
observability:
  otlp:
    endpoint: https://imported-app.example.com/v1/traces
    headers:
      Authorization: Bearer ${{ secrets.OTLP_TOKEN }}
    attributes:
      team: platform
    github-app:
      client-id: ${{ vars.OTLP_APP_ID }}
      private-key: ${{ secrets.OTLP_APP_KEY }}
---
`), 0600))

		workflowPath := filepath.Join(dir, "imported-app.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
strict: false
engine:
  id: copilot
  env:
    TRACEPARENT: authored-engine-trace
    ENGINE_KEEP: preserved
permissions:
  contents: read
env:
  OTEL_CUSTOM: authored-workflow-telemetry
  KEEP: preserved
imports:
  - ./shared-app.md
---

Verify imported OTLP GitHub App credential minting and dry-run suppression.
`), 0600))

		compiler := NewFileCompiler(CompilerOptions{Approve: true})
		require.NoError(t, compiler.CompileWorkflow(workflowPath))

		lockBytes, err := os.ReadFile(filepath.Join(dir, "imported-app.lock.yml"))
		require.NoError(t, err)
		compiled := string(lockBytes)

		assert.Contains(t, compiled, "name: Mint OTLP GitHub App token")
		assert.Contains(t, compiled, "id: mint-otlp-oidc-token")
		assert.Contains(t, compiled, "client-id: ${{ vars.OTLP_APP_ID }}")
		assert.Contains(t, compiled, "private-key: ${{ secrets.OTLP_APP_KEY }}")
		assert.Contains(t, compiled, "Generate observability summary")
		assert.Contains(t, compiled, "OTEL_CUSTOM: authored-workflow-telemetry")

		compiler.dryRun = true
		require.NoError(t, compiler.CompileWorkflow(workflowPath))
		dryBytes, err := os.ReadFile(filepath.Join(dir, "imported-app.lock.yml"))
		require.NoError(t, err)
		dry := string(dryBytes)

		assert.NotContains(t, dry, "Mint OTLP")
		assert.NotContains(t, dry, "OTLP_APP_ID")
		assert.NotContains(t, dry, "Mask OTLP")
		assert.NotContains(t, dry, "Generate observability summary")
		assert.NotContains(t, dry, "OTEL_CUSTOM")
		assert.NotContains(t, dry, "TRACEPARENT")
		assert.Contains(t, dry, "KEEP: preserved")
		assert.Contains(t, dry, "ENGINE_KEEP: \"preserved\"")
		assert.Contains(t, dry, "OTEL_SDK_DISABLED:")
	})

	t.Run("OIDC github-app imported from shared workflow enforces id-token permission", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-oidc.md"), []byte(`---
observability:
  otlp:
    endpoint: https://imported-oidc.example.com/v1/traces
    github-app:
      audience: api://ImportedCollector
---
`), 0600))

		missingPermPath := filepath.Join(dir, "missing-perm.md")
		require.NoError(t, os.WriteFile(missingPermPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
imports:
  - ./shared-oidc.md
---

Verify missing id-token permission fails compile.
`), 0600))
		require.ErrorContains(t, NewCompiler().CompileWorkflow(missingPermPath), "observability.otlp.github-app requires permissions.id-token: write")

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
	workflowData := &WorkflowData{}
	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{{
			Path:        "shared/non-workflow.md",
			Frontmatter: map[string]any{"observability": "not-an-object"},
		}},
	}

	resolvedObservability, resolveErr := resolveObservability(frontmatter, imports)
	require.NoError(t, resolveErr)
	workflowData.Observability = resolvedObservability
	assert.True(t, workflowData.Observability.IsDisabled())
	assert.Empty(t, workflowData.Observability.Endpoints)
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
	resolvedObservability, resolveErr := resolveObservability(nil, imports)
	require.NoError(t, resolveErr)
	data.Observability = resolvedObservability
	require.Len(t, data.Observability.Endpoints, 1)
	assert.Equal(t, otlp["endpoint"], data.Observability.Endpoints[0].URL)
	assert.Nil(t, data.Observability.WorkloadIdentity)
	assert.Equal(t, "not-an-object", otlp["workload-identity"])
}

func TestObservabilityReadersIgnoreAuthoredSourceWhenSliceUnset(t *testing.T) {
	compiler := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	data, err := compiler.ParseWorkflowString("---\nname: Telemetry\non: workflow_dispatch\nengine: copilot\n---\n\nRecord telemetry.\n", "workflow.md")
	require.NoError(t, err)
	data.Observability = observability.Resolved{}
	data.Env.YAML = ""
	data.Network = NetworkPermissions{}
	// The missing metadata reference would fail if compilation decoded the source again.
	data.Document.Source = model.NewSourceDocument(&aw.Document{Frontmatter: map[string]any{
		"observability": map[string]any{"otlp": map[string]any{
			"endpoint":            "https://collector.example.com/v1/traces",
			"attributes":          map[string]any{"build": "${{ github.aw.metadata.missing }}"},
			"resource-attributes": map[string]any{"env": "prod"},
			"github-app":          map[string]any{"audience": "https://collector.example.com"},
		}},
	}})

	resolved := data.Observability
	assert.False(t, resolved.IsResolved())
	assert.Empty(t, resolved.Endpoints)
	assert.False(t, data.Observability.HasGitHubOIDCAuth())
	assert.False(t, requiresOTLPUserIDTokenPermission(data.Observability))
	assert.Nil(t, resolved.ResourceAttributes)
	assert.Empty(t, compiler.standaloneSteps().generateOTLPOIDCMintStep(data))

	compiler.injectOTLPConfig(data)
	assert.Empty(t, data.Env.YAML)
	assert.Empty(t, data.Network.Allowed)
	assert.False(t, data.Observability.IsResolved())

	compiled, err := compiler.CompileToYAML(data, "workflow.md")
	require.NoError(t, err)
	assert.NotContains(t, compiled, "collector.example.com")
	assert.NotContains(t, compiled, "mint-otlp-oidc-token")
}

func TestCompileWindowsDryRunEnvironment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "windows.md")
	source := "---\non: workflow_dispatch\nruns-on: windows-latest\nengine: copilot\n---\nInspect the repository.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	compiler := NewFileCompiler(CompilerOptions{Approve: true, DryRun: true})
	require.NoError(t, compiler.CompileWorkflow(path))
	lock, err := os.ReadFile(filepath.Join(dir, "windows.lock.yml"))
	require.NoError(t, err)
	step := extractWorkflowStepByName(t, string(lock), "Create gh-aw temp directory")
	allowed := wslArray(step, "allowedEnvironmentVariables")
	assert.Equal(t, 1, strings.Count(allowed, "'DO_NOT_TRACK'"))
	assert.Equal(t, 1, strings.Count(allowed, "'OTEL_SDK_DISABLED'"))
	assert.NotContains(t, allowed, "'OTEL_EXPORTER_OTLP_HEADERS'")
}

func TestCompileWindowsGatewayResourceAttributes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		config    string
		source    string
		inherited bool
		custom    bool
	}{
		{
			name:      "default credentials",
			source:    "gh-aw.workflow.name=",
			inherited: true,
		},
		{
			name:      "enabled",
			config:    "observability:\n  otlp:\n    endpoint: https://collector.example.com/v1/traces\n    resource-attributes:\n      service.namespace: workflow-telemetry\n",
			source:    "service.namespace=workflow-telemetry",
			inherited: true,
		},
		{
			name:      "authored workflow environment",
			config:    "env:\n  MY_SETTING: example\n  OTEL_RESOURCE_ATTRIBUTES: service.namespace=authored\nobservability:\n  otlp:\n    endpoint: https://collector.example.com/v1/traces\n",
			source:    "service.namespace=authored",
			inherited: true,
		},
		{
			name:   "opt out",
			config: "observability:\n  otlp: false\n",
		},
		{
			name:   "gateway override",
			config: "observability:\n  otlp:\n    endpoint: https://collector.example.com/v1/traces\n    resource-attributes:\n      service.namespace: workflow-telemetry\nsandbox:\n  mcp:\n    env:\n      OTEL_RESOURCE_ATTRIBUTES: service.namespace=gateway-telemetry\n",
			source: "service.namespace=workflow-telemetry",
			custom: true,
		},
		{
			name:   "gateway override with opt out",
			config: "observability:\n  otlp: false\nsandbox:\n  mcp:\n    env:\n      OTEL_RESOURCE_ATTRIBUTES: service.namespace=gateway-telemetry\n",
			custom: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			workflowPath := filepath.Join(dir, "windows.md")
			source := "---\nname: Windows Telemetry\non: workflow_dispatch\nruns-on: windows-latest\nengine: copilot\n" + tc.config + "---\nInspect the repository.\n"
			require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
			lock, err := os.ReadFile(filepath.Join(dir, "windows.lock.yml"))
			require.NoError(t, err)

			var doc struct {
				Env map[string]string `yaml:"env"`
			}
			require.NoError(t, yaml.Unmarshal(lock, &doc))
			if tc.source == "" {
				assert.NotContains(t, doc.Env, "OTEL_RESOURCE_ATTRIBUTES")
			} else {
				assert.Contains(t, doc.Env["OTEL_RESOURCE_ATTRIBUTES"], tc.source)
			}

			gateway := extractWorkflowStepByName(t, string(lock), "Start MCP Gateway")
			allowed := wslArray(gateway, "allowedEnvironmentVariables")
			assert.Contains(t, allowed, "'GITHUB_AW_OTEL_PARENT_SPAN_ID'")
			assert.Contains(t, allowed, "'GITHUB_AW_OTEL_TRACE_ID'")
			assert.NotContains(t, allowed, "'GH_AW_OTLP_ENDPOINTS'")
			_, hasHeaders := doc.Env["OTEL_EXPORTER_OTLP_HEADERS"]
			assert.Equal(t, hasHeaders, strings.Contains(allowed, "'OTEL_EXPORTER_OTLP_HEADERS'"))
			if doc.Env["GH_AW_OTLP_IF_MISSING"] == "ignore" {
				assert.Contains(t, allowed, "'GH_AW_OTLP_IF_MISSING'")
				conclusion := extractWorkflowStepByName(t, string(lock), "Emit OTLP job conclusion before artifacts")
				assert.Contains(t, wslArray(conclusion, "allowedEnvironmentVariables"), "'GITHUB_AW_OTEL_JOB_START_MS'")
				ordinary := wslArray(extractWorkflowStepByName(t, string(lock), "Create gh-aw temp directory"), "allowedEnvironmentVariables")
				assert.Contains(t, ordinary, "'GH_AW_OTLP_IF_MISSING'")
				assert.NotContains(t, ordinary, "'OTEL_EXPORTER_OTLP_HEADERS'")
				assert.NotContains(t, ordinary, "'GH_AW_OTLP_ENDPOINTS'")
			}
			script := decodeWindowsWSLRunScript(t, gateway)
			assert.NotContains(t, gateway, "OTEL_RESOURCE_ATTRIBUTES: ${{ env.OTEL_RESOURCE_ATTRIBUTES }}")
			assert.Equal(t, tc.source != "", strings.Contains(allowed, "'OTEL_RESOURCE_ATTRIBUTES'"))
			assert.Equal(t, tc.inherited, strings.Contains(script, "-e OTEL_RESOURCE_ATTRIBUTES"))
			assert.Contains(t, gateway, "$env:WSLENV = $wslEnvironment")
			if tc.custom {
				assert.Contains(t, gateway, `GH_AW_MCP_GATEWAY_ENV_0: "service.namespace=gateway-telemetry"`)
				assert.Contains(t, allowed, "'GH_AW_MCP_GATEWAY_ENV_0'")
				assert.Contains(t, script, "__GH_AW_MCP_GATEWAY_CUSTOM_ENV__")
			}
			otherSteps := strings.Replace(string(lock), gateway, "", 1)
			if doc.Env["MY_SETTING"] != "" {
				assert.Contains(t, allowed, "'MY_SETTING'")
			}
			for line := range strings.SplitSeq(otherSteps, "\n") {
				if strings.Contains(line, "$allowedEnvironmentVariables = @(") {
					assert.Equal(t, tc.source != "", strings.Contains(line, "'OTEL_RESOURCE_ATTRIBUTES'"))
				}
			}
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
		assert.NotContains(t, doc.Env, "OTEL_RESOURCE_ATTRIBUTES")
		assert.NotContains(t, doc.Env, "GH_AW_OTLP_ENDPOINTS")
		assert.Equal(t, "${{ vars.GH_AW_OTEL_METRICS || 'true' }}", doc.Env["GH_AW_OTEL_METRICS"])
		assert.NotContains(t, compiled, "Check OTLP telemetry configuration")
		assert.NotContains(t, compiled, "imported.example.com")
		assert.NotContains(t, compiled, `"opentelemetry":`)
		assert.Contains(t, compiled, "export MCP_GATEWAY_DOCKER_COMMAND=")
		assert.NotContains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
		assert.NotContains(t, compiled, "-e OTEL_RESOURCE_ATTRIBUTES")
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
      service.namespace: workflow-telemetry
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
		assert.Contains(t, doc.Env["OTEL_RESOURCE_ATTRIBUTES"], "service.namespace=workflow-telemetry")
		assert.Contains(t, doc.Env["OTEL_RESOURCE_ATTRIBUTES"], "gh-aw.run.id=${{ github.run_id }}")
		assert.JSONEq(t, `{"catalogue.version":"1.2.3"}`, doc.Env["GH_AW_OTLP_ATTRIBUTES"])
		assert.Contains(t, doc.Env["GH_AW_OTLP_ENDPOINTS"], "https://primary.example.com/v1/traces")
		assert.Contains(t, doc.Env["GH_AW_OTLP_ENDPOINTS"], "https://metrics.example.com/v1/metrics")
		assert.Contains(t, doc.Env["GH_AW_OTLP_ENDPOINTS"], "https://secondary.example.com/v1/traces")
		assert.Contains(t, compiled, "primary.example.com")
		assert.Contains(t, compiled, "metrics.example.com")
		assert.Contains(t, compiled, "secondary.example.com")
		assert.Contains(t, compiled, `"opentelemetry":`)
		assert.Contains(t, compiled, "-e GITHUB_AW_OTEL_TRACE_ID")
		assert.Regexp(t, `docker run.* -e OTEL_RESOURCE_ATTRIBUTES .*ghcr\.io/github/gh-aw-mcpg`, compiled)
		assert.NotContains(t, compiled, "-e OTEL_SERVICE_NAME")
		assert.NotContains(t, compiled, "Check OTLP telemetry configuration")
	})

	t.Run("explicit gateway resource attributes and service name use custom environment transport", func(t *testing.T) {
		workflowPath := filepath.Join(t.TempDir(), "gateway-override.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
observability:
  otlp:
    endpoint: https://collector.example.com/v1/traces
sandbox:
  mcp:
    env:
      OTEL_RESOURCE_ATTRIBUTES: service.namespace=gateway-telemetry
      OTEL_SERVICE_NAME: custom-gateway
---

Verify explicit gateway environment overrides.
`), 0600))
		require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
		lockBytes, err := os.ReadFile(filepath.Join(filepath.Dir(workflowPath), "gateway-override.lock.yml"))
		require.NoError(t, err)
		compiled := string(lockBytes)
		assert.Regexp(t, `docker run.* __GH_AW_MCP_GATEWAY_CUSTOM_ENV__ .*ghcr\.io/github/gh-aw-mcpg`, compiled)
		assert.Contains(t, compiled, `GH_AW_MCP_GATEWAY_CUSTOM_ENV_NAMES: "[\"OTEL_RESOURCE_ATTRIBUTES\",\"OTEL_SERVICE_NAME\"]"`)
		assert.Contains(t, compiled, `GH_AW_MCP_GATEWAY_ENV_0: "service.namespace=gateway-telemetry"`)
		assert.Contains(t, compiled, `GH_AW_MCP_GATEWAY_ENV_1: "custom-gateway"`)
		assert.NotContains(t, compiled, "-e OTEL_RESOURCE_ATTRIBUTES")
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
			data.Observability = observability.Resolved{}
			data.Env.YAML = tt.env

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
	require.NotEmpty(t, data.Observability.PrimaryEndpoint().URL)
	data.Env.YAML = "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'"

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

func TestCompileObservability_AuthDryRunAndWorkQueueIsolation(t *testing.T) {
	t.Run("strict mode rejects imported OTLP expression that serializes secrets", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-leak.md"), []byte(`---
observability:
  otlp:
    endpoint: https://imported.example.com/v1/traces
    headers:
      Authorization: Bearer ${{ toJSON(secrets) }}
---
`), 0600))

		workflowPath := filepath.Join(dir, "strict-import-leak.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
imports:
  - ./shared-leak.md
---

Verify strict mode rejects imported OTLP whole-secrets serialization.
`), 0600))

		err := NewCompiler().CompileWorkflow(workflowPath)
		require.ErrorContains(t, err, "secrets serialization expression(s) detected")
		require.ErrorContains(t, err, "toJSON(secrets)")
	})

	t.Run("dry run suppresses workload identity steps and auth permissions", func(t *testing.T) {
		dir := t.TempDir()
		workflowPath := filepath.Join(dir, "wif-dry-run.md")
		require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
strict: false
engine: copilot
permissions:
  contents: read
observability:
  otlp:
    endpoint: https://traces.example.com/v1/traces
    workload-identity:
      provider: google
      audience: projects/123/locations/global/workloadIdentityPools/pool/providers/github
---

Verify workload identity is suppressed in dry run.
`), 0600))

		compiler := NewFileCompiler(CompilerOptions{Approve: true, DryRun: true})
		require.NoError(t, compiler.CompileWorkflow(workflowPath))
		dryBytes, err := os.ReadFile(filepath.Join(dir, "wif-dry-run.lock.yml"))
		require.NoError(t, err)
		assert.NotContains(t, string(dryBytes), "exchange-otlp-workload-identity-token")
		assert.NotContains(t, string(dryBytes), "Mint OTLP")
		assert.NotContains(t, string(dryBytes), "Generate observability summary")
	})

	t.Run("work queue claim preparation job omits imported OTLP GitHub App mint and masking steps", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			appYAML      string
			extraPerms   string
			wantMintName string
		}{
			{
				name: "credential-based github-app",
				appYAML: `      client-id: ${{ vars.OTLP_APP_ID }}
      private-key: ${{ secrets.OTLP_APP_KEY }}`,
				wantMintName: "name: Mint OTLP GitHub App token",
			},
			{
				name:         "OIDC github-app",
				appYAML:      `      audience: api://ImportedCollector`,
				extraPerms:   "\n  id-token: write",
				wantMintName: "name: Mint OTLP OIDC token",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-app.md"), []byte(`---
observability:
  otlp:
    endpoint: https://imported-app.example.com/v1/traces
    headers:
      Authorization: Bearer ${{ secrets.OTLP_TOKEN }}
    attributes:
      team: platform
    github-app:
`+tc.appYAML+`
---
`), 0600))

				workflowPath := filepath.Join(dir, "wq-worker.md")
				require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read`+tc.extraPerms+`
imports:
  - ./shared-app.md
tools:
  work-queue:
    worker: true
safe-outputs:
  jobs:
    custom:
      steps:
        - run: echo prepare
  claim-adapters:
    custom:
      mode: prepared
      effect-type: update_issue
      target-repo: owner/repo
      field-map:
        body: content
      expected:
        item_number: 42
---

Verify imported OTLP auth is emitted in normal jobs and omitted in claim preparation.
`), 0600))

				compiler := NewFileCompiler(CompilerOptions{NoEmit: true})
				data, err := compiler.ParseWorkflowFile(workflowPath)
				require.NoError(t, err)
				assert.NotContains(t, data.Document.Source.Frontmatter(), "observability")

				compiled, err := compiler.CompileToYAML(data, workflowPath)
				require.NoError(t, err)

				var doc struct {
					Jobs map[string]struct {
						Permissions map[string]string `yaml:"permissions"`
						Steps       []struct {
							Name string `yaml:"name"`
							ID   string `yaml:"id"`
						} `yaml:"steps"`
					} `yaml:"jobs"`
				}
				require.NoError(t, yaml.Unmarshal([]byte(compiled), &doc))

				assert.Contains(t, compiled, tc.wantMintName)
				safeOutputsJob, ok := doc.Jobs["safe_outputs"]
				require.True(t, ok, "safe_outputs job should exist")
				var safeOutputsHasMint, safeOutputsHasHeaderMask, safeOutputsHasAttrMask bool
				for _, step := range safeOutputsJob.Steps {
					switch step.ID {
					case otlpOIDCMintStepID:
						safeOutputsHasMint = true
					}
					if step.Name == "Mask OTLP telemetry headers" {
						safeOutputsHasHeaderMask = true
					}
					if step.Name == "Mask OTLP custom attribute values" {
						safeOutputsHasAttrMask = true
					}
				}
				assert.True(t, safeOutputsHasMint, "safe_outputs should emit OTLP token mint step")
				assert.True(t, safeOutputsHasHeaderMask, "safe_outputs should emit OTLP header mask step")
				assert.True(t, safeOutputsHasAttrMask, "safe_outputs should emit OTLP attribute mask step")

				prepJob, ok := doc.Jobs["work_queue_prepare_custom_0"]
				require.True(t, ok, "work_queue_prepare_custom_0 job should exist")
				assert.Contains(t, extractJobSection(compiled, "work_queue_prepare_custom_0"), `OTEL_EXPORTER_OTLP_ENDPOINT: ""`)
				for _, step := range prepJob.Steps {
					assert.NotEqual(t, otlpOIDCMintStepID, step.ID, "claim prep must omit OTLP token mint step")
					assert.NotEqual(t, otlpWIFExchangeStepID, step.ID, "claim prep must omit OTLP WIF step")
					assert.NotEqual(t, "Mask OTLP telemetry headers", step.Name, "claim prep must omit OTLP header mask step")
					assert.NotEqual(t, "Mask OTLP custom attribute values", step.Name, "claim prep must omit OTLP attribute mask step")
				}
				assert.Empty(t, prepJob.Permissions["id-token"], "claim prep must not receive OTLP id-token permission")
			})
		}
	})
}
