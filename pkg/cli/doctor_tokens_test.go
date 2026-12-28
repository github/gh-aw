//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoctorTokenASTDiscovery(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, content string
		want          []string
		wantErr       bool
	}{
		{"custom handler fallbacks", "safe-outputs:\n  add-comment:\n    github-token: ${{ secrets.MAINTENANCE || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", []string{"GH_AW_GITHUB_TOKEN", "MAINTENANCE"}, false},
		{"head github token", "head-github-token: ${{ secrets.FORK_CREDENTIAL }}", []string{"FORK_CREDENTIAL"}, false},
		{"env custom token", "env:\n  GH_TOKEN: ${{ secrets['CUSTOM_CREDENTIAL'] }}", []string{"CUSTOM_CREDENTIAL"}, false},
		{"named token in header", "headers:\n  Authorization: Bearer ${{ secrets.CUSTOM_TOKEN }}", []string{"CUSTOM_TOKEN"}, false},
		{"case insensitive", "env:\n  GH_TOKEN: ${{ SECRETS['custom_credential'] }}", []string{"CUSTOM_CREDENTIAL"}, false},
		{"function references", "github-token: ${{ format('{0}', secrets.CUSTOM) }}", []string{"CUSTOM"}, false},
		{"quoted expression text", "github-token: ${{ 'secrets.NOT_A_TOKEN' }}", nil, false},
		{"YAML comments", "# github-token: ${{ secrets.NOT_A_TOKEN }}\nname: Example", nil, false},
		{"unrelated secrets", "env:\n  API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}", nil, false},
		{"Actions token only", "github-token: ${{ github.token || secrets.GITHUB_TOKEN }}", nil, false},
		{"dynamic reference", "github-token: ${{ secrets[inputs.name] }}", nil, false},
		{"invalid expression", "github-token: ${{ secrets.PRIVATE_TOKEN + }}", nil, true},
		{"implicit assignment", "safe-outputs:\n  assign-to-agent:\n    max: 3", []string{"GH_AW_AGENT_TOKEN", "GH_AW_GITHUB_TOKEN"}, false},
		{"assignment input is not a safe output", "safe-outputs:\n  jobs:\n    custom:\n      runs-on: ubuntu-latest\n      inputs:\n        assign-to-agent:\n          type: string\n      steps:\n        - run: echo ready", nil, false},
		{"explicit assignment", "safe-outputs:\n  assign-to-agent:\n    github-token: ${{ secrets.ASSIGNMENT }}", []string{"ASSIGNMENT"}, false},
		{"multiline configuration", "env:\n  GH_TOKEN: >-\n    ${{ secrets.FIRST ||\n        secrets.SECOND }}", []string{"FIRST", "SECOND"}, false},
		{"JSON stream", "{\"github-token\":\"${{ secrets.FIRST }}\"}\n{\"github-token\":\"${{ secrets.SECOND }}\"}", []string{"FIRST", "SECOND"}, false},
		{"environment input is not a job environment", "safe-outputs:\n  jobs:\n    custom:\n      runs-on: ubuntu-latest\n      inputs:\n        environment:\n          type: choice\n          options: [staging, production]\n      steps:\n        - env:\n            GH_TOKEN: ${{ secrets.CUSTOM_TOKEN }}", []string{"CUSTOM_TOKEN"}, false},
		{"imported environment variable is not a job environment", "environment:\n  description: unrelated configuration\n  github-token: ${{ secrets.CUSTOM_TOKEN }}", []string{"CUSTOM_TOKEN"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			names := map[string]struct{}{}
			err := scanDoctorTokenSectionWithScope(tt.content, "", names, map[string]struct{}{})
			if tt.wantErr {
				require.Error(t, err)
				assert.NotContains(t, err.Error(), "PRIVATE_TOKEN")
				return
			}
			require.NoError(t, err)
			assert.Len(t, names, len(tt.want))
			for _, name := range tt.want {
				assert.Contains(t, names, name)
			}
		})
	}
}

func TestDoctorTokensDiscoverImportedConfiguration(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "main.md")
	require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - shared.md\n  - copilot-setup-steps.yml\nsafe-outputs:\n  add-comment:\n    github-token: ${{ secrets.LOCAL_TOKEN }}\n---\nPrompt\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared.md"), []byte("---\nenv:\n  GH_TOKEN: ${{ secrets.SHARED_CREDENTIAL }}\njobs:\n  prefilter:\n    runs-on: ubuntu-latest\n    environment: staging\n    steps:\n      - run: echo ready\nsafe-outputs:\n  approve-workflow-run:\n    github-token: ${{ secrets.APPROVAL }}\n---\nShared\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "copilot-setup-steps.yml"), []byte("name: Copilot Setup Steps\non: workflow_dispatch\njobs:\n  copilot-setup-steps:\n    runs-on: ubuntu-latest\n    steps:\n      - env:\n          GH_TOKEN: ${{ secrets.SETUP_TOKEN }}\n        run: echo setup\n"), 0600))
	names, environments, err := discoverDoctorTokens(file, parser.NewImportCache(root))
	require.NoError(t, err)
	assert.Equal(t, []string{"APPROVAL", "LOCAL_TOKEN", "SETUP_TOKEN", "SHARED_CREDENTIAL"}, names)
	assert.Equal(t, []string{"staging"}, environments)
}

func TestDoctorTokensDiscoverImportedStepSections(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "main.md")
	require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - shared-steps.md\n  - copilot-setup-steps.yml\n---\nPrompt\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared-steps.md"), []byte(`---
pre-steps:
  - env:
      GH_TOKEN: ${{ secrets.PRE_STEP_TOKEN }}
    run: echo pre
steps:
  - env:
      GH_TOKEN: ${{ secrets.STEP_TOKEN }}
    run: echo step
pre-agent-steps:
  - env:
      GH_TOKEN: ${{ secrets.PRE_AGENT_TOKEN }}
    run: echo pre-agent
post-steps:
  - env:
      GH_TOKEN: ${{ secrets.POST_STEP_TOKEN }}
    run: echo post
---
Shared
`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "copilot-setup-steps.yml"), []byte(`name: Copilot Setup Steps
on: workflow_dispatch
jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    steps:
      - env:
          GH_TOKEN: ${{ secrets.COPILOT_SETUP_TOKEN }}
        run: echo setup
`), 0600))

	names, environments, err := discoverDoctorTokens(file, parser.NewImportCache(root))
	require.NoError(t, err)
	assert.Equal(t, []string{"COPILOT_SETUP_TOKEN", "POST_STEP_TOKEN", "PRE_AGENT_TOKEN", "PRE_STEP_TOKEN", "STEP_TOKEN"}, names)
	assert.Empty(t, environments)
}

func TestDoctorTokensDiscoverImportedMixedJobsAndServices(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "main.md")
	require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - shared-jobs.md\n  - helper.yml\n---\nPrompt\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared-jobs.md"), []byte(`---
jobs:
  md_job:
    runs-on: ubuntu-latest
    environment: md-env
    steps:
      - env:
          GH_TOKEN: ${{ secrets.MD_JOB_CRED }}
        run: echo md
services:
  md_svc:
    image: ghcr.io/example/svc:1
    credentials:
      password: ${{ secrets.MD_SVC_TOKEN }}
---
Shared
`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "helper.yml"), []byte(`name: Helper Workflow
on: workflow_dispatch
jobs:
  yaml_job:
    runs-on: ubuntu-latest
    environment: yaml-env
    services:
      db:
        image: ghcr.io/example/db:1
        env:
          DB_TOKEN: ${{ secrets.YAML_SVC_CRED }}
    steps:
      - env:
          DEPLOY_PAT: ${{ secrets.YAML_JOB_CRED }}
        run: echo yaml
`), 0600))

	names, environments, err := discoverDoctorTokens(file, parser.NewImportCache(root))
	require.NoError(t, err)
	assert.Equal(t, []string{"MD_JOB_CRED", "MD_SVC_TOKEN", "YAML_JOB_CRED", "YAML_SVC_CRED"}, names)
	assert.Equal(t, []string{"md-env", "yaml-env"}, environments)
}

func TestDoctorTokensDiscoverImportedEnvConflictsAndOverrides(t *testing.T) {
	t.Parallel()

	t.Run("scans imported env across multiple imports alongside main override", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - env-a.md\n  - env-b.md\nenv:\n  GH_TOKEN: ${{ secrets.MAIN_OVERRIDE_CRED }}\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "env-a.md"), []byte("---\nenv:\n  GH_TOKEN: ${{ secrets.IMPORT_A_CRED }}\n---\nA\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "env-b.md"), []byte("---\nenv:\n  DEPLOY_PAT: ${{ secrets.IMPORT_B_CRED }}\n---\nB\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"IMPORT_A_CRED", "IMPORT_B_CRED", "MAIN_OVERRIDE_CRED"}, names)
	})

	t.Run("rejects duplicate env key across two imports", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - env-a.md\n  - env-b.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "env-a.md"), []byte("---\nenv:\n  GH_TOKEN: ${{ secrets.IMPORT_A_CRED }}\n---\nA\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "env-b.md"), []byte("---\nenv:\n  GH_TOKEN: ${{ secrets.IMPORT_B_CRED }}\n---\nB\n"), 0600))

		_, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.Error(t, err)
		assert.Contains(t, err.Error(), `env variable "GH_TOKEN" is defined in multiple imports`)
	})
}

func TestDoctorTokensDiscoverImportedSafeOutputsScopeAndIncludes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "main.md")
	require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - shared-assign.md\n---\nPrompt\n@include included-outputs.md\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared-assign.md"), []byte("---\nsafe-outputs:\n  environment: prod-safe\n  assign-to-agent:\n    max: 2\n---\nShared\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "included-outputs.md"), []byte("---\nsafe-outputs:\n  create-issue:\n    github-token: ${{ secrets.INCLUDED_ISSUE_TOKEN }}\n---\nIncluded\n"), 0600))

	names, environments, err := discoverDoctorTokens(file, parser.NewImportCache(root))
	require.NoError(t, err)
	assert.Equal(t, []string{"GH_AW_AGENT_TOKEN", "GH_AW_GITHUB_TOKEN", "INCLUDED_ISSUE_TOKEN"}, names)
	assert.Equal(t, []string{"prod-safe"}, environments)
}

func TestDoctorTokensDiscoverImportedToolsAndMCPServers(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "main.md")
	require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - tools-shared.md\n  - mcp-shared.md\n---\nPrompt\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "tools-shared.md"), []byte("---\ntools:\n  github:\n    github-token: ${{ secrets.IMPORTED_GITHUB_TOKEN }}\n---\nTools\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "mcp-shared.md"), []byte(`---
tools:
  github:
    github-token: ${{ secrets.SHADOWED_TOKEN }}
  lsp:
    servers:
      custom:
        command: language-server
        args: ['${{ secrets.LSP_TOKEN }}']
        fileExtensions: [".go"]
mcp-servers:
  github:
    url: https://mcp.example.com
    headers:
      Authorization: Bearer ${{ secrets.IMPORTED_MCP_TOKEN }}
  lsp:
    url: https://lsp.example.com/mcp
---
MCP
`), 0600))

	names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
	require.NoError(t, err)
	assert.Equal(t, []string{"IMPORTED_GITHUB_TOKEN", "IMPORTED_MCP_TOKEN", "LSP_TOKEN"}, names)
}

func TestDoctorTokensDiscoverImportedEngine(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	file := filepath.Join(root, "main.md")
	require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - shared-engine.md\n  - shared-pref.md\n---\nPrompt\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared-engine.md"), []byte(`---
engine:
  id: copilot
  env:
    COPILOT_GITHUB_TOKEN: ${{ secrets.IMPORTED_ENGINE_TOKEN }}
    CUSTOM_PAT: ${{ secrets.ENGINE_EXTRA_CRED }}
---
Shared engine
`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared-pref.md"), []byte(`---
engine:
  model: gpt-5-mini
  env:
    COPILOT_GITHUB_TOKEN: ${{ secrets.UNUSED_ENGINE_TOKEN }}
  mcp:
    tool-timeout: 2m
---
Shared pref
`), 0600))

	names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
	require.NoError(t, err)
	assert.Equal(t, []string{"ENGINE_EXTRA_CRED", "IMPORTED_ENGINE_TOKEN"}, names)
}

func TestDoctorTokensDiscoverImportedObservability(t *testing.T) {
	t.Parallel()

	t.Run("preserves authored YAML field names and survives main workflow opt-out", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - shared-otlp.md\nobservability:\n  otlp: false\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "shared-otlp.md"), []byte("---\nobservability:\n  otlp:\n    endpoint: https://traces.example.com:4317\n    headers:\n      Authorization: Bearer ${{ secrets.OTLP_EXPORT_TOKEN }}\n      token: ${{ secrets.OTLP_HEADER_CREDENTIAL }}\n---\nShared\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"OTLP_EXPORT_TOKEN", "OTLP_HEADER_CREDENTIAL"}, names)
	})

	t.Run("reports secrets across multiple imports including duplicate endpoint URLs", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - otlp-first.md\n  - otlp-second.md\n  - otlp-third.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "otlp-first.md"), []byte("---\nobservability:\n  otlp:\n    endpoint: https://traces.example.com:4317\n    headers:\n      Authorization: Bearer ${{ secrets.FIRST_OTLP_TOKEN }}\n---\nFirst\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "otlp-second.md"), []byte("---\nobservability:\n  otlp:\n    endpoint:\n      url: https://traces.example.com:4317\n      headers:\n        token: ${{ secrets.SECOND_OTLP_CRED }}\n---\nSecond\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "otlp-third.md"), []byte("---\nobservability:\n  otlp:\n    endpoint:\n      - url: https://secondary.example.com:4317\n        headers:\n          Authorization: Bearer ${{ secrets.THIRD_OTLP_TOKEN }}\n---\nThird\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"FIRST_OTLP_TOKEN", "SECOND_OTLP_CRED", "THIRD_OTLP_TOKEN"}, names)
	})

	t.Run("preserves authored YAML field names in expression errors", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - shared-otlp.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "shared-otlp.md"), []byte("---\nobservability:\n  otlp:\n    endpoint: https://traces.example.com:4317\n    metrics-endpoint: https://metrics.example.com/${{ secrets.BROKEN + }}\n---\nShared\n"), 0600))

		_, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.Error(t, err)
		require.ErrorContains(t, err, "field metrics-endpoint")
		assert.NotContains(t, err.Error(), "BROKEN")
	})
}

func TestDoctorTokensDiscoverImportedSecretMasking(t *testing.T) {
	t.Parallel()

	t.Run("discovers secrets across multiple imported secret-masking entries", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - mask-a.md\n  - mask-b.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "mask-a.md"), []byte("---\nsecret-masking:\n  steps:\n    - name: Mask A\n      env:\n        MASK_TOKEN: ${{ secrets.FIRST_MASK_CRED }}\n      run: echo mask-a\n---\nA\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "mask-b.md"), []byte("---\nsecret-masking:\n  steps:\n    - name: Mask B\n      env:\n        OTHER: ${{ secrets.SECOND_MASK_TOKEN }}\n      run: echo mask-b\n---\nB\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"FIRST_MASK_CRED", "SECOND_MASK_TOKEN"}, names)
	})

	t.Run("scans malformed imported secret-masking entries as written", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - malformed-mask.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "malformed-mask.md"), []byte("---\nsecret-masking:\n  steps: ${{ secrets.MALFORMED_MASK_TOKEN }}\n---\nBad\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"MALFORMED_MASK_TOKEN"}, names)
	})
}

func TestDoctorTokensDiscoverImportedPlugins(t *testing.T) {
	t.Parallel()

	const plugin = `  - plugin: org/imp1-obj@v1.0.0
    github-token: ${{ secrets.PLUGIN_CRED || secrets.GITHUB_TOKEN }}
`
	const imports = "imports: [shared.md]\n"
	for _, tc := range []struct{ name, main, shared string }{
		{"main only", "plugins:\n" + plugin, ""},
		{"import only", imports, "plugins:\n" + plugin},
		{"both", imports + "plugins:\n" + plugin, "plugins:\n" + plugin},
		{"ignore unrelated Markdown metadata", imports, "plugins:\n  - github-token: ${{ secrets.UNRELATED_TOKEN }}\n" + plugin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			file := filepath.Join(root, "main.md")
			require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\n"+tc.main+"---\nPrompt\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(root, "shared.md"), []byte("---\n"+tc.shared+"---\nShared\n"), 0600))

			checks, err := discoverDoctorTokenValidationsFromFiles(root, []string{file}, parser.NewImportCache(root))
			require.NoError(t, err)
			require.Len(t, checks, 1)
			assert.Equal(t, []string{"PLUGIN_CRED"}, checks[0].Secrets, checks[0].Message)
		})
	}

	t.Run("App fields retain name filtering in imports", func(t *testing.T) {
		t.Parallel()
		const app = `plugins:
  - plugin: org/example@v1
    github-app:
      client-id: ${{ secrets.APP_ID_TOKEN }}
      private-key: ${{ secrets.APP_KEY_PAT }}
      owner: ${{ secrets.APP_OWNER }}
`
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(filepath.Join(root, "shared.md"), []byte("---\n"+app+"---\nShared\n"), 0600))
		for _, declaration := range []string{app, imports} {
			require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\n"+declaration+"---\nPrompt\n"), 0600))
			names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
			require.NoError(t, err)
			assert.Equal(t, []string{"APP_ID_TOKEN", "APP_KEY_PAT"}, names)
		}
	})

	t.Run("malformed declaration identifies the import", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\n"+imports+"---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "shared.md"), []byte("---\nplugins:\n  - plugin: org/example@v1\n    github-token: ${{ inputs.bad }}\n---\nShared\n"), 0600))

		_, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.ErrorContains(t, err, "shared.md")
		require.ErrorContains(t, err, "plugins[0].github-token")
	})
}

func TestDoctorTokensDiscoverImportedCheckout(t *testing.T) {
	t.Parallel()

	t.Run("discovers tokens across single-object and array imported checkouts", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - checkout-single.md\n  - checkout-array.md\n  - checkout-disabled.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "checkout-single.md"), []byte("---\ncheckout:\n  repository: org/first\n  github-token: ${{ secrets.CHECKOUT_FIRST_CRED }}\n---\nSingle\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "checkout-array.md"), []byte("---\ncheckout:\n  - repository: org/second\n    token: ${{ secrets.CHECKOUT_SECOND_CRED }}\n  - repository: org/third\n    github-token: ${{ secrets.CHECKOUT_THIRD_TOKEN }}\n---\nArray\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "checkout-disabled.md"), []byte("---\ncheckout: false\n---\nDisabled\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"CHECKOUT_FIRST_CRED", "CHECKOUT_SECOND_CRED", "CHECKOUT_THIRD_TOKEN"}, names)
	})

	t.Run("reports imported checkout tokens even when main sets checkout: false", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nimports:\n  - checkout-single.md\ncheckout: false\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "checkout-single.md"), []byte("---\ncheckout:\n  repository: org/first\n  github-token: ${{ secrets.IMPORTED_CHECKOUT_CRED }}\n---\nSingle\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"IMPORTED_CHECKOUT_CRED"}, names)
	})
}

func TestDoctorTokensDiscoverImportedActivationGitHubToken(t *testing.T) {
	t.Parallel()

	t.Run("scans only first non-empty imported on.github-token when main sets none", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non:\n  workflow_dispatch:\nimports:\n  - empty-on.md\n  - import-a.md\n  - import-b.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "empty-on.md"), []byte("---\non:\n  github-token: \"\"\n---\nEmpty\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "import-a.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_A }}\n---\nImport A\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "import-b.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_B }}\n---\nImport B\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"TOKEN_A"}, names)
	})

	t.Run("scans first imported on.github-token even when main sets on.github-token and skips shadowed second import", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		file := filepath.Join(root, "main.md")
		require.NoError(t, os.WriteFile(file, []byte("---\non:\n  workflow_dispatch:\n  github-token: ${{ secrets.TOKEN_MAIN }}\nimports:\n  - import-a.md\n  - import-b.md\n---\nPrompt\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "import-a.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_A }}\n---\nImport A\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "import-b.md"), []byte("---\non:\n  github-token: ${{ secrets.TOKEN_B }}\n---\nImport B\n"), 0600))

		names, _, err := discoverDoctorTokens(file, parser.NewImportCache(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"TOKEN_A", "TOKEN_MAIN"}, names)
	})
}

func TestDoctorTokenDiscoveryKeepsPartialResults(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	broken := filepath.Join(root, "broken.md")
	valid := filepath.Join(root, "valid.md")
	require.NoError(t, os.WriteFile(broken, []byte("---\non: workflow_dispatch\ngithub-token: ${{ secrets.BROKEN + }}\n---\nBroken\n"), 0600))
	require.NoError(t, os.WriteFile(valid, []byte("---\non: workflow_dispatch\ngithub-token: ${{ secrets.VALID_TOKEN }}\n---\nValid\n"), 0600))

	checks, err := discoverDoctorTokenValidationsFromFiles(root, []string{broken, valid}, parser.NewImportCache(root))
	require.NoError(t, err)
	require.Len(t, checks, 2)
	assert.Equal(t, "broken.md", checks[0].Workflow)
	assert.Equal(t, "unknown", checks[0].Status)
	assert.Contains(t, checks[0].Message, "Token discovery is incomplete")
	assert.Equal(t, []string{"VALID_TOKEN"}, checks[1].Secrets)
}

func TestDoctorTokensRepositoryRegression(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	cache := parser.NewImportCache(root)
	cache.SetReadOnly(true)
	for _, tt := range []struct{ workflow, secret string }{
		{"pr-sous-chef", "AWI_MAINTENANCE_TOKEN"},
		{"scooby-doo-worker", "GH_AW_AGENT_TOKEN"},
	} {
		names, _, err := discoverDoctorTokens(filepath.Join(root, ".github/workflows", tt.workflow+".md"), cache)
		require.NoError(t, err)
		assert.Contains(t, names, tt.secret)
	}
	names, _, err := discoverDoctorTokens(filepath.Join(root, ".github/workflows/issue-monster.md"), cache)
	require.NoError(t, err)
	assert.Equal(t, []string{"GH_AW_AGENT_TOKEN", "GH_AW_GITHUB_TOKEN"}, names)
}

func TestDoctorTokenLogEvidence(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ log, outcome string }{
		{"2026-10-31T16:45:12.5445378Z ##[error]Failed to add comment: Bad credentials - token-not-for-output", "unknown"},
		{"##[error]Failed to approve workflow run: Resource not accessible by integration", "unknown"},
		{"##[warning]Agent assignment credential validation failed: Bad credentials (HTTP 401)", "unknown"},
		{"✗ Message: Bad credentials (HTTP 401)", "unknown"},
		{"✗ Retry of message failed: Bad credentials", "unknown"},
		{"✗ Failed to submit PR review: Bad credentials", "unknown"},
		{"✗ Exception while submitting PR review: HTTP 401", "unknown"},
		{"Agent assignment failed for copilot on issue #42 due to Bad credentials", "unknown"},
		{`core.error("Failed to add comment: Bad credentials");`, "no_evidence"},
		{"OTLP export authorization failed: HTTP 401 Unauthorized", "no_evidence"},
		{"##[error]Failed to add comment: invalid issue number", "no_evidence"},
		{"Successfully added comment", "no_evidence"},
	} {
		result := classifyDoctorTokenLog(tt.log, DoctorAssignmentRunEvidence{Conclusion: "success"})
		assert.Equal(t, tt.outcome, result.Outcome)
		data, err := json.Marshal(result)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "token-not-for-output")
	}
}

func TestDoctorTokenRunEvidenceAllJobs(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	miner := doctorAssignmentRunMiner{
		ctx: context.Background(), repo: "octo/repo", host: "https://github.com",
		now: now, allJobs: true, classify: classifyDoctorTokenLog,
	}
	miner.runGH = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch {
		case strings.Contains(args[3], "/jobs?"):
			return []byte(`{"total_count":2,"jobs":[{"id":11,"run_id":42,"run_attempt":1,"name":"agent","status":"completed","conclusion":"success"},{"id":12,"run_id":42,"run_attempt":1,"name":"safe_outputs","status":"completed","conclusion":"failure"}]}`), nil
		case strings.Contains(args[3], "/jobs/11/"):
			return []byte("No credential diagnostics"), nil
		case strings.Contains(args[3], "/jobs/12/"):
			return []byte("##[error]Failed to add comment: Bad credentials"), nil
		default:
			return nil, errors.New("unexpected request")
		}
	}
	result := miner.inspect(doctorAssignmentRunMetadata{ID: 42, Attempt: 1, CreatedAt: now, Status: "completed"}, now.Add(-time.Hour))
	assert.Equal(t, "unknown", result.Outcome)
	assert.Equal(t, 3, miner.requests)
}

func TestDoctorTokenReplacementGuidance(t *testing.T) {
	t.Parallel()
	for _, message := range []string{doctorTokenReplacementGuidance, doctorAssignmentRemedy("octo/repo", "CUSTOM")} {
		assert.Contains(t, message, "must elicit the user")
		assert.Contains(t, message, "secure Actions secrets UI")
		assert.Contains(t, message, "Never run gh auth token")
		assert.Contains(t, message, "gh auth login OAuth token")
	}
	require.Error(t, doctorTokenValidationError([]DoctorTokenValidation{{Status: "credential_error"}}))
	require.Error(t, doctorTokenValidationError([]DoctorTokenValidation{{Status: "unknown"}}))
	require.NoError(t, doctorTokenValidationError([]DoctorTokenValidation{{Status: "unverified"}}))
}

func TestDoctorTokenMetadataDoesNotValidateValues(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, status string
		coverageErr  error
		history      *DoctorAssignmentRunHistory
	}{
		{name: "present remains unverified", status: "unverified"},
		{name: "metadata denied", status: "unknown", coverageErr: errors.New("HTTP 403")},
		{name: "logs denied", status: "unknown", history: &DoctorAssignmentRunHistory{Error: "HTTP 403"}},
		{name: "partial jobs", status: "unknown", history: &DoctorAssignmentRunHistory{Runs: []DoctorAssignmentRunEvidence{{Outcome: "unknown"}}}},
		{name: "green run with failure", status: "unknown", history: &DoctorAssignmentRunHistory{Runs: []DoctorAssignmentRunEvidence{{Conclusion: "success", Outcome: "credential_error"}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			check := DoctorTokenValidation{Secrets: []string{"CUSTOM", "FALLBACK"}, RecentRuns: tt.history}
			diagnoseDoctorTokenValidation(&check, map[string]struct{}{"CUSTOM": {}}, tt.coverageErr)
			assert.Equal(t, tt.status, check.Status)
			assert.Equal(t, []string{"CUSTOM"}, check.Available)
			assert.Equal(t, []string{"FALLBACK"}, check.Missing)
			assert.Contains(t, check.Message, "must elicit the user")
		})
	}
}

func TestDoctorAuthIncludesTokenValidationJSON(t *testing.T) {
	runtime := setupRepositoryRuntime{
		checkAuth:             func(context.Context) error { return nil },
		checkAgentAssignments: func(context.Context, string, string) ([]DoctorAgentAssignmentCheck, error) { return nil, nil },
		checkTokens: func(_ context.Context, repo, dir string) ([]DoctorTokenValidation, error) {
			assert.Empty(t, repo)
			assert.Equal(t, ".", dir)
			check := DoctorTokenValidation{Workflow: "pr-sous-chef.md", Secrets: []string{"AWI_MAINTENANCE_TOKEN"}}
			diagnoseDoctorTokenValidation(&check, nil, nil)
			check.Status = "credential_error"
			return []DoctorTokenValidation{check}, nil
		},
	}
	output := captureSetupStdout(t, func() error {
		err := runSetupAuthWithRuntime(SetupAuthOptions{JSON: true, CheckAgentAssignment: true}, runtime)
		require.Error(t, err)
		return nil
	})
	var result SetupAuthResult
	require.NoError(t, json.Unmarshal([]byte(output), &result))
	require.Len(t, result.TokenValidations, 1)
	assert.Equal(t, []string{"AWI_MAINTENANCE_TOKEN"}, result.TokenValidations[0].Secrets)
	assert.Contains(t, result.TokenValidations[0].Message, "gh auth login OAuth token")
}
