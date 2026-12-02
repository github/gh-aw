//go:build integration

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratedSBOMPassesCycloneDXValidation(t *testing.T) {
	cyclonedxCLI, err := exec.LookPath("cyclonedx")
	if err != nil {
		t.Skip("CycloneDX CLI not found in PATH; skipping SBOM validation")
	}

	setup := setupIntegrationTest(t)
	defer setup.cleanup()

	sourcePath := filepath.Join(setup.workflowsDir, "cyclonedx-validation.md")
	source := []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\n---\nValidate generated CycloneDX SBOM.\n")
	require.NoError(t, os.WriteFile(sourcePath, source, 0o644))

	output, err := exec.Command(setup.binaryPath, "compile", "--sbom", sourcePath).CombinedOutput()
	require.NoError(t, err, "Workflow compile failed:\n%s", output)

	sbomPaths, err := filepath.Glob(filepath.Join(setup.workflowsDir, "*.cdx.json"))
	require.NoError(t, err)
	require.Len(t, sbomPaths, 1, "compile --sbom should generate one CycloneDX document")

	output, err = exec.Command(cyclonedxCLI, "validate",
		"--input-file", sbomPaths[0],
		"--input-format", "json",
		"--input-version", "v1_7",
		"--fail-on-errors",
	).CombinedOutput()
	require.NoError(t, err, "CycloneDX CLI rejected generated SBOM %s:\n%s", sbomPaths[0], output)
}
