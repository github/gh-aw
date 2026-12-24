package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCSharpLSPMCPBackendProvisioning(t *testing.T) {
	step := renderedSharedStep(csharpLSPMCPBackend.InstallSteps(lspInstallOptions{})[0])
	for _, value := range []string{
		roslynMCPVersion, dotnetMCPSDKVersion, "sha512sum -c", "sha256sum -c", "--proto '=https'",
		debianSnapshotFiles, `dpkg-deb --extract "$ssl"`,
		`"$root/download/ssl/usr/lib/$multiarch/libssl.so.3" "$root/download/ssl/usr/lib/$multiarch/libcrypto.so.3" "$root/native/"`,
		`*) echo "::error::C# LSP support requires an X64 or ARM64 Linux runner"; exit 1 ;;`,
	} {
		assert.Contains(t, step, value)
	}
	for _, pin := range csharpMCPPins {
		assert.Contains(t, step, pin.arch+") rid="+pin.rid+"; multiarch="+pin.multiarch+"; sdk_sha512="+pin.sdkSHA512+"; roslyn_sha256="+pin.roslynSHA256+"; ssl_snapshot_id="+pin.sslSnapshotID+"; ssl_sha256="+pin.sslSHA256+" ;;")
	}
	assert.Less(t, strings.Index(step, `echo "$ssl_sha256  $ssl" | sha256sum -c -`), strings.Index(step, `dpkg-deb --extract "$ssl"`))
	for _, forbidden := range []string{"GITHUB_PATH", "dotnet restore", "GITHUB_WORKSPACE", "apt-get", "sudo"} {
		assert.NotContains(t, step, forbidden, "provisioning must not touch the checkout, the runner PATH, or system packages")
	}
	assert.Equal(t, []string{csharpMCPDir + "/dotnet:/dotnet:ro", csharpMCPDir + "/roslyn:/roslyn:ro", csharpMCPDir + "/native:/csharp-native:ro"}, csharpLSPMCPBackend.Mounts(nil))
	assert.Equal(t, []string{"lsp_mcp_csharp.cjs"}, csharpLSPMCPBackend.RuntimeFiles)
}
