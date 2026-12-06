package workflow

import "github.com/github/gh-aw/pkg/constants"

// C# provisioning for the read-only LSP MCP server. Registration (the "csharp" entry in
// lspMCPBackends, MCP-only gating in tools.lsp validation, the extension map and language list)
// belongs to the shared LSP MCP routing and must use csharpLSPMCPBackend unchanged.
//
// The backend runs the pinned Roslyn language server on a pinned .NET SDK. The SDK provides the
// MSBuild that Roslyn's build host uses for a design-time build of a generated source-only project.
const (
	roslynMCPVersion    = "5.15.0-1.26604.7"
	roslynMCPFeed       = "https://pkgs.dev.azure.com/azure-public/3ccf6661-f8ce-4e8a-bb2e-eff943ddd3c7/_packaging/3c18fd2c-cc7c-4cef-8ed7-20227ab3275b/nuget/v3/flat2"
	dotnetMCPSDKVersion = "10.0.404"
	csharpMCPDir        = constants.GhAwRootDirShell + "/lsp-mcp/csharp"
)

// csharpMCPPins holds the SHA-512 of each .NET SDK archive and the SHA-256 of each Roslyn
// language server package, keyed by GitHub runner architecture.
var csharpMCPPins = []struct{ arch, rid, sdkSHA512, roslynSHA256 string }{
	{"X64", "linux-x64",
		"577d0eb17fec33d029104c5c63a1ab0accc3e28776274abef2218dbac5af18d2109b5406d26b31d76f5c245215e3ba0926a94c20246c672c41847c9e1eb1dc50",
		"aa6863c642261fae9517e807e97b3d87e2e4d5c536da5a9b69ca2fcd4274b8a9"},
	{"ARM64", "linux-arm64",
		"3533a3869da219cac45c567aadac3d8e96cdf1c6a04fe1c1d5fdeefea5d45af8424488f0144730d11b4a751f7ad546fb11e4c2b2725cd8401efee726711f8f11",
		"1afd09b855b5cb0ffef850bff148cef5da5af1adbce6e982b02dde477d083f48"},
}

// csharpLSPMCPBackend is the C# entry for lspMCPBackends. C# has no native agent LSP server or
// structural-diff support, so registration must also reject it unless tools.lsp.mcp is true.
var csharpLSPMCPBackend = lspMCPBackend{
	RuntimeFiles: []string{"lsp_mcp_csharp.cjs"},
	Mounts: func(*WorkflowData) []string {
		return []string{csharpMCPDir + "/dotnet:/dotnet:ro", csharpMCPDir + "/roslyn:/roslyn:ro"}
	},
	InstallSteps: func(*WorkflowData) []GitHubActionStep { return []GitHubActionStep{csharpMCPInstallStep()} },
	MemoryMB:     2048,
	TmpfsMB:      256,
	PIDs:         256,
}

// csharpMCPInstallStep downloads the pinned .NET SDK and Roslyn language server outside the
// checkout and verifies both archives before extracting them for fixed read-only mounts.
func csharpMCPInstallStep() GitHubActionStep {
	step := GitHubActionStep{
		"      - name: Install pinned Roslyn C# language server for read-only LSP MCP",
		"        shell: bash --noprofile --norc -eo pipefail {0}",
		"        timeout-minutes: 10",
		"        env:",
		"          BASH_ENV: ''",
		"        run: |",
		`          root="` + csharpMCPDir + `"`,
		`          rm -rf "$root"`,
		`          mkdir -p "$root/dotnet" "$root/roslyn" "$root/download"`,
		`          case "$RUNNER_ARCH" in`,
	}
	for _, pin := range csharpMCPPins {
		step = append(step,
			`            `+pin.arch+`) rid=`+pin.rid+`; sdk_sha512=`+pin.sdkSHA512+`; roslyn_sha256=`+pin.roslynSHA256+` ;;`)
	}
	packageID := "roslyn-language-server.$rid"
	return append(step,
		`            *) echo "::error::tools.lsp.mcp C# support requires an X64 or ARM64 Linux runner"; exit 1 ;;`,
		`          esac`,
		`          sdk="$root/download/dotnet-sdk.tar.gz"`,
		`          curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$sdk" "https://builds.dotnet.microsoft.com/dotnet/Sdk/`+dotnetMCPSDKVersion+`/dotnet-sdk-`+dotnetMCPSDKVersion+`-$rid.tar.gz"`,
		`          echo "$sdk_sha512  $sdk" | sha512sum -c -`,
		`          tar -xzf "$sdk" -C "$root/dotnet" --no-same-owner`,
		`          nupkg="$root/download/roslyn.nupkg"`,
		`          curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$nupkg" "`+roslynMCPFeed+`/`+packageID+`/`+roslynMCPVersion+`/`+packageID+`.`+roslynMCPVersion+`.nupkg"`,
		`          echo "$roslyn_sha256  $nupkg" | sha256sum -c -`,
		`          unzip -q "$nupkg" "tools/net10.0/$rid/*" -d "$root/download/roslyn"`,
		`          cp -R "$root/download/roslyn/tools/net10.0/$rid/." "$root/roslyn/"`,
		`          rm -rf "$root/download"`,
		`          test -f "$root/roslyn/Microsoft.CodeAnalysis.LanguageServer.dll" && test -x "$root/dotnet/dotnet"`,
		`          chmod -R a+rX "$root"`,
	)
}
