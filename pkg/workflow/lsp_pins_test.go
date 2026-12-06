package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLSPPinsCompilation(t *testing.T) {
	digest := strings.Repeat("a", 64)
	image := "node:24.1.0-bookworm-slim@sha256:" + digest
	const prefix = "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n"
	const suffix = "---\nInspect symbols.\n"
	lock, err := compileLSPMCPFixture(t, prefix+fmt.Sprintf(`    languages: [javascript]
    mcp: true
    structural-diffs: true
    pins:
      image: {version: 24.1.0-bookworm-slim, sha256: %s}
      typescript: {version: 6.2.0, sha256: %s}
`, digest, digest)+suffix)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	analysis := extractJobSection(lock, structuralDiffsJobName)
	assert.Contains(t, agent, `"container": "`+image+`"`)
	assert.Contains(t, analysis, `GH_AW_LSP_IMAGE: "`+image+`"`)
	assert.Contains(t, lock, `"pinned_image":"`+image+`"`)
	assert.NotContains(t, lock, isolatedLSPImage)
	for _, job := range []string{agent, analysis} {
		assert.Equal(t, 1, strings.Count(job, "Install TypeScript LSP dependencies"))
		assert.Contains(t, job, ` 6.2.0 `+digest)
		assert.Contains(t, job, "NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
	}

	lock, err = compileLSPMCPFixture(t, prefix+fmt.Sprintf(`    languages: [java, markdown]
    mcp: true
    pins:
      java: {version: 1.64.0-202612060730, sha256: %s}
      markdown:
        version: '2026-12-06'
        sha256: {linux-x64: %s}
`, digest, digest)+suffix)
	require.NoError(t, err)
	agent = extractJobSection(lock, "agent")
	assert.Contains(t, agent, `install_java_lsp.sh" --mcp 1.64.0-202612060730 `+digest)
	assert.Contains(t, agent, `marksman/releases/download/2026-12-06/$asset`)
	assert.Contains(t, agent, `asset=marksman-linux-x64; digest=`+digest)
}

func TestLSPPinsRejectInvalidOverrides(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for _, tc := range []struct{ name, pin, want string }{
		{"injection", `typescript: {version: '${{ inputs.version }}', sha256: ` + digest + `}`, "literal release version"},
		{"missing digest", `typescript: {version: 6.2.0}`, "sha256"},
		{"invalid digest", `image: {version: 24-bookworm-slim, sha256: invalid}`, "sha256"},
		{"custom registry", `image: {version: 'ghcr.io/example/node:24', sha256: ` + digest + `}`, "literal release version"},
		{"unused", `java: {version: 1.64.0-202612060730, sha256: ` + digest + `}`, "requires the corresponding built-in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileLSPMCPFixture(t, "---\non: workflow_dispatch\nstrict: false\ntools:\n  lsp:\n    languages: [typescript]\n    mcp: true\n    pins:\n      "+tc.pin+"\n---\nInspect symbols.\n")
			require.ErrorContains(t, err, tc.want)
		})
	}
}
