//go:build !integration

package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func computeRoutingHashes(t *testing.T, files map[string]string) (frontmatterHash, routingHash string) {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
	}
	workflowPath := filepath.Join(dir, "workflow.md")
	raw, err := os.ReadFile(workflowPath)
	require.NoError(t, err)
	fmText, body, err := extractFrontmatterAndBodyText(string(raw))
	require.NoError(t, err)
	var importedFiles []string
	var importedDocs []RoutingHashImport
	cache := NewImportCache(dir)
	res, err := ExtractFrontmatterFromContent(string(raw), WithFrontmatterImports(dir, cache))
	require.NoError(t, err)
	parsed := res.Frontmatter
	importsRes, err := ProcessImportsFromFrontmatterWithSource(parsed, dir, cache, workflowPath, "")
	require.NoError(t, err)
	if importsRes != nil {
		importedFiles = importsRes.ImportedFiles
		importedDocs = importsRes.RoutingHashImports
	}

	inlined := parseBoolFromFrontmatter(parsed, "inlined-imports")
	frontmatterHash, err = ComputeFrontmatterHashFromParsedContent(fmText, body, inlined, dir, NewImportCache(dir), DefaultFileReader)
	require.NoError(t, err)

	routingHash, err = ComputeRoutingFrontmatterHash(fmText, body, inlined, importedFiles, importedDocs, dir, NewImportCache(dir), DefaultFileReader)
	require.NoError(t, err)

	return frontmatterHash, routingHash
}

func TestComputeRoutingFrontmatterHashIgnoresTierAndAdaptiveChanges(t *testing.T) {
	const body = "Triage the newest issue.\n"
	baseFM, baseRouting := computeRoutingHashes(t, map[string]string{
		"workflow.md": "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  adaptive: true\n---\n" + body,
	})

	unchangedCases := []struct {
		name              string
		frontmatter       string
		expectLockChanged bool
	}{
		{
			name:              "tier economy to balanced",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/balanced\nmodel-routing:\n  adaptive: true\n",
			expectLockChanged: true,
		},
		{
			name:              "tier economy to robust",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/robust\nmodel-routing:\n  adaptive: true\n",
			expectLockChanged: true,
		},
		{
			name:              "tier economy to router",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router\nmodel-routing:\n  adaptive: true\n",
			expectLockChanged: true,
		},
		{
			name:              "implicit default routing without model or model-routing block",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\n",
			expectLockChanged: true,
		},
		{
			name:              "legacy learning true",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: true\n",
			expectLockChanged: true,
		},
		{
			name:              "legacy learning observe",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n",
			expectLockChanged: true,
		},
		{
			name:              "adaptive disabled",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  adaptive: false\n",
			expectLockChanged: true,
		},
		{
			name:              "engine.model router tier and engine map form",
			frontmatter:       "on: workflow_dispatch\npermissions:\n  contents: read\nengine:\n  id: copilot\n  model: router/robust\nmodel-routing:\n  adaptive: true\n",
			expectLockChanged: true,
		},
	}

	for _, tc := range unchangedCases {
		t.Run(tc.name, func(t *testing.T) {
			fmHash, routingHash := computeRoutingHashes(t, map[string]string{
				"workflow.md": "---\n" + tc.frontmatter + "---\n" + body,
			})
			assert.Equal(t, baseRouting, routingHash, "routing-only edit must preserve routing frontmatter hash")
			if tc.expectLockChanged {
				assert.NotEqual(t, baseFM, fmHash, "lockfile frontmatter hash must still change")
			}
		})
	}

	t.Run("legacy engine.model-routing mode edit preserves hash while removing local block changes hash", func(t *testing.T) {
		imported := "---\nengine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: robust\n    allowed-models: [claude-sonnet-5]\n---\n"
		_, legacyEconomy := computeRoutingHashes(t, map[string]string{
			"workflow.md":      "---\non: workflow_dispatch\nimports:\n  - shared/legacy.md\nengine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: economy\nmodel-routing:\n  learning: observe\n---\n" + body,
			"shared/legacy.md": imported,
		})
		_, legacyBalanced := computeRoutingHashes(t, map[string]string{
			"workflow.md":      "---\non: workflow_dispatch\nimports:\n  - shared/legacy.md\nengine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: balanced\nmodel-routing:\n  learning: true\n---\n" + body,
			"shared/legacy.md": imported,
		})
		_, removedLocalBlock := computeRoutingHashes(t, map[string]string{
			"workflow.md":      "---\non: workflow_dispatch\nimports:\n  - shared/legacy.md\nengine:\n  id: copilot\nmodel-routing:\n  learning: true\n---\n" + body,
			"shared/legacy.md": imported,
		})
		assert.Equal(t, legacyEconomy, legacyBalanced, "editing legacy engine.model-routing mode must preserve hash")
		assert.NotEqual(t, legacyEconomy, removedLocalBlock, "removing local engine.model-routing can unmask an imported shortlist and must change hash")
	})
}

func TestComputeRoutingFrontmatterHashPreservesShortlistAndTaskChanges(t *testing.T) {
	const body = "Triage the newest issue.\n"
	_, withShortlistObserve := computeRoutingHashes(t, map[string]string{
		"workflow.md": "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\n---\n" + body,
	})
	_, withShortlistLive := computeRoutingHashes(t, map[string]string{
		"workflow.md": "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/balanced\nmodel-routing:\n  learning: true\n  allowed-models: [gpt-5.6-luna]\n---\n" + body,
	})
	assert.Equal(t, withShortlistObserve, withShortlistLive, "tier and learning edits alongside allowed-models must preserve hash")

	changedCases := []struct {
		name        string
		frontmatter string
	}{
		{
			name:        "model-routing.allowed-models changed",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna, claude-sonnet-5.5]\n",
		},
		{
			name:        "models.blocked added",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\nmodels:\n  blocked: [claude-opus-*]\n",
		},
		{
			name:        "models.allowed added",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\nmodels:\n  allowed: [gpt-5.6-luna]\n",
		},
		{
			name:        "engine changed",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\nengine: claude\nmodel: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\n",
		},
		{
			name:        "permissions changed",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\n  issues: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\n",
		},
		{
			name:        "tools changed",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\ntools:\n  bash: [\"echo\"]\nmodel: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\n",
		},
		{
			name:        "pinned model replaces router value",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: gpt-5.6-luna\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\n",
		},
		{
			name:        "dynamic expression model",
			frontmatter: "on: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: ${{ inputs.level || 'router/balanced' }}\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\n",
		},
	}

	for _, tc := range changedCases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := computeRoutingHashes(t, map[string]string{
				"workflow.md": "---\n" + tc.frontmatter + "---\n" + body,
			})
			assert.NotEqual(t, withShortlistObserve, got, "task-defining or policy edit must change routing frontmatter hash")
		})
	}
}

func TestComputeRoutingFrontmatterHashHandlesImportsAndUnresolvedAliases(t *testing.T) {
	t.Run("imported routing tier and adaptive changes preserve hash", func(t *testing.T) {
		_, hashA := computeRoutingHashes(t, map[string]string{
			"workflow.md":       "---\non: workflow_dispatch\nengine: copilot\nimports:\n  - shared/routing.md\n---\nWork.\n",
			"shared/routing.md": "---\nmodel: router/economy\nmodel-routing:\n  adaptive: false\n---\n",
		})
		_, hashB := computeRoutingHashes(t, map[string]string{
			"workflow.md":       "---\non: workflow_dispatch\nengine: copilot\nimports:\n  - shared/routing.md\n---\nWork.\n",
			"shared/routing.md": "---\nmodel: router/balanced\nmodel-routing:\n  adaptive: true\n---\n",
		})
		_, hashC := computeRoutingHashes(t, map[string]string{
			"workflow.md":       "---\non: workflow_dispatch\nengine: copilot\nimports:\n  - shared/routing.md\n---\nWork.\n",
			"shared/routing.md": "---\nmodel: router/balanced\nmodel-routing:\n  adaptive: true\ntools:\n  edit:\n---\n",
		})
		assert.Equal(t, hashA, hashB, "imported tier and adaptive edits must preserve routing frontmatter hash")
		assert.NotEqual(t, hashA, hashC, "imported tool edits must change routing frontmatter hash")
	})

	t.Run("flow-style imports track shortlist changes and ignore tier or adaptive edits", func(t *testing.T) {
		_, hashA := computeRoutingHashes(t, map[string]string{
			"workflow.md":       "---\non: workflow_dispatch\nengine: copilot\nmodel: router/economy\nimports: [shared/routing.md]\n---\nWork.\n",
			"shared/routing.md": "---\nmodel-routing:\n  adaptive: false\n  allowed-models: [gpt-5.6-luna]\n---\n",
		})
		_, hashB := computeRoutingHashes(t, map[string]string{
			"workflow.md":       "---\non: workflow_dispatch\nengine: copilot\nmodel: router/balanced\nimports: [shared/routing.md]\n---\nWork.\n",
			"shared/routing.md": "---\nmodel-routing:\n  adaptive: true\n  allowed-models: [gpt-5.6-luna]\n---\n",
		})
		_, hashC := computeRoutingHashes(t, map[string]string{
			"workflow.md":       "---\non: workflow_dispatch\nengine: copilot\nmodel: router/balanced\nimports: [shared/routing.md]\n---\nWork.\n",
			"shared/routing.md": "---\nmodel-routing:\n  adaptive: true\n  allowed-models: [gpt-5.6-luna, claude-sonnet-5.5]\n---\n",
		})
		_, hashBodyEdited := computeRoutingHashes(t, map[string]string{
			"workflow.md":       "---\non: workflow_dispatch\nengine: copilot\nmodel: router/balanced\nimports: [shared/routing.md]\n---\nWork.\n",
			"shared/routing.md": "---\nmodel-routing:\n  adaptive: true\n  allowed-models: [gpt-5.6-luna]\n---\nFollow stricter triage rules.\n",
		})
		assert.Equal(t, hashA, hashB, "flow-style imported tier and adaptive edits must preserve routing hash")
		assert.NotEqual(t, hashA, hashC, "flow-style imported shortlist edits must change routing hash")
		assert.NotEqual(t, hashA, hashBodyEdited, "flow-style imported markdown body edits must change routing hash")
	})

	t.Run("parameterized nested imports reflect leaf shortlist changes", func(t *testing.T) {
		wrapper := "---\ninputs:\n  target:\n    type: string\nimports:\n  - ./${{ github.aw.import-inputs.target }}.md\n---\n"
		main := "---\non: workflow_dispatch\nengine: copilot\nmodel: router/economy\nimports:\n  - uses: shared/wrapper.md\n    with:\n      target: leaf\n---\nWork.\n"
		_, hashA := computeRoutingHashes(t, map[string]string{
			"workflow.md":       main,
			"shared/wrapper.md": wrapper,
			"shared/leaf.md":    "---\nmodel-routing:\n  allowed-models: [gpt-5.6-luna]\n---\n",
		})
		_, hashB := computeRoutingHashes(t, map[string]string{
			"workflow.md":       main,
			"shared/wrapper.md": wrapper,
			"shared/leaf.md":    "---\nmodel-routing:\n  allowed-models: [gpt-5.6-luna, claude-sonnet-5.5]\n---\n",
		})
		assert.NotEqual(t, hashA, hashB, "parameterized nested import shortlist edits must change routing hash")
	})

	t.Run("nested import resolves file-relative constants for tier filtering", func(t *testing.T) {
		constantsFile := "---\nconstants:\n  economy: &economy router/economy\n  robust: &robust router/robust\n---\n"
		main := "---\non: workflow_dispatch\nengine: copilot\nimports:\n  - shared/routing.md\n---\nWork.\n"
		_, hashA := computeRoutingHashes(t, map[string]string{
			"workflow.md":         main,
			"shared/routing.md":   "---\nimports:\n  - ./constants.md\nmodel: *economy\n---\n",
			"shared/constants.md": constantsFile,
		})
		_, hashB := computeRoutingHashes(t, map[string]string{
			"workflow.md":         main,
			"shared/routing.md":   "---\nimports:\n  - ./constants.md\nmodel: *robust\n---\n",
			"shared/constants.md": constantsFile,
		})
		assert.Equal(t, hashA, hashB, "nested import alias-to-alias tier edits must preserve routing hash")
	})

	t.Run("unclosed imported frontmatter cannot disappear from the hash", func(t *testing.T) {
		_, err := ComputeRoutingFrontmatterHash("", "", false, []string{"broken.md"},
			[]RoutingHashImport{{Path: "broken.md", Document: "---\nmodel-routing:\n  allowed-models: [gpt-5.6-luna]"}},
			t.TempDir(), nil, DefaultFileReader)
		require.ErrorContains(t, err, `extracting routing hash frontmatter from import "broken.md"`)
	})

	t.Run("swapping imported engine budgets changes the hash", func(t *testing.T) {
		main := "---\non: workflow_dispatch\nengine: copilot\nimports: [first.md, second.md]\n---\nWork.\n"
		low := "---\nengine:\n  max-turns: 5\n---\n"
		high := "---\nengine:\n  max-turns: 10\n---\n"
		_, hashBefore := computeRoutingHashes(t, map[string]string{"workflow.md": main, "first.md": low, "second.md": high})
		_, hashAfter := computeRoutingHashes(t, map[string]string{"workflow.md": main, "first.md": high, "second.md": low})
		assert.NotEqual(t, hashBefore, hashAfter, "the first import's effective engine budget changed")
	})

	t.Run("shared YAML anchors keep non-routing references intact", func(t *testing.T) {
		_, hashEconomy := computeRoutingHashes(t, map[string]string{
			"workflow.md": "---\non: workflow_dispatch\nconstants:\n  routing: &routing\n    goal: cost\n    mode: economy\nengine:\n  id: copilot\n  model-routing: *routing\nenv: *routing\n---\nWork.\n",
		})
		_, hashRobust := computeRoutingHashes(t, map[string]string{
			"workflow.md": "---\non: workflow_dispatch\nconstants:\n  routing: &routing\n    goal: cost\n    mode: robust\nengine:\n  id: copilot\n  model-routing: *routing\nenv: *routing\n---\nWork.\n",
		})
		assert.NotEqual(t, hashEconomy, hashRobust, "stripping engine.model-routing must not strip shared anchor fields used by env or constants")
	})

	t.Run("imported constant aliases resolve router values before filtering", func(t *testing.T) {
		constantsFile := "---\nconstants:\n  economy: &economy router/economy\n  robust: &robust router/robust\n  shared_tools: &shared_tools\n    edit:\n---\n"
		_, hashA := computeRoutingHashes(t, map[string]string{
			"workflow.md":         "---\non: workflow_dispatch\nimports:\n  - shared/constants.md\nengine: copilot\nmodel: *economy\nmodel-routing:\n  learning: observe\ntools: *shared_tools\n---\nWork.\n",
			"shared/constants.md": constantsFile,
		})
		_, hashB := computeRoutingHashes(t, map[string]string{
			"workflow.md":         "---\non: workflow_dispatch\nimports:\n  - shared/constants.md\nengine: copilot\nmodel: *robust\nmodel-routing:\n  learning: true\ntools: *shared_tools\n---\nWork.\n",
			"shared/constants.md": constantsFile,
		})
		_, hashC := computeRoutingHashes(t, map[string]string{
			"workflow.md":         "---\non: workflow_dispatch\nimports:\n  - shared/constants.md\nengine: copilot\nmodel: *robust\nmodel-routing:\n  learning: true\nmodels:\n  blocked: [claude-opus-*]\ntools: *shared_tools\n---\nWork.\n",
			"shared/constants.md": constantsFile,
		})
		assert.Equal(t, hashA, hashB, "alias-to-alias router tier edits with unchanged exports must preserve routing hash")
		assert.NotEqual(t, hashA, hashC, "policy edits alongside imported aliases must change routing hash")
	})
}
