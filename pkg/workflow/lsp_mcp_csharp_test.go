package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCSharpLSPMCPBackendProvisioning(t *testing.T) {
	step := strings.Join(csharpLSPMCPBackend.InstallSteps(nil)[0], "\n")
	for _, value := range []string{
		roslynMCPVersion, dotnetMCPSDKVersion, "sha512sum -c", "sha256sum -c", "--proto '=https'",
		`*) echo "::error::tools.lsp.mcp C# support requires an X64 or ARM64 Linux runner"; exit 1 ;;`,
	} {
		assert.Contains(t, step, value)
	}
	for _, pin := range csharpMCPPins {
		assert.Contains(t, step, pin.arch+") rid="+pin.rid+"; sdk_sha512="+pin.sdkSHA512+"; roslyn_sha256="+pin.roslynSHA256+" ;;")
	}
	for _, forbidden := range []string{"GITHUB_PATH", "dotnet restore", "GITHUB_WORKSPACE"} {
		assert.NotContains(t, step, forbidden, "provisioning must not touch the checkout or the runner PATH")
	}
	assert.Equal(t, []string{csharpMCPDir + "/dotnet:/dotnet:ro", csharpMCPDir + "/roslyn:/roslyn:ro"}, csharpLSPMCPBackend.Mounts(nil))
	assert.Equal(t, []string{"lsp_mcp_csharp.cjs"}, csharpLSPMCPBackend.RuntimeFiles)
}
