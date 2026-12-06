package workflow

import "github.com/github/gh-aw/pkg/constants"

// Roslyn runs on a pinned .NET SDK. The SDK provides the MSBuild that Roslyn's build host uses for
// a design-time build of the MCP backend's generated source-only project; structural diffs open
// only miscellaneous files and never load a project.
const (
	roslynMCPVersion    = "5.15.0-1.26604.7"
	roslynMCPFeed       = "https://pkgs.dev.azure.com/azure-public/3ccf6661-f8ce-4e8a-bb2e-eff943ddd3c7/_packaging/3c18fd2c-cc7c-4cef-8ed7-20227ab3275b/nuget/v3/flat2"
	dotnetMCPSDKVersion = "10.0.404"
	debianSnapshotFiles = "https://snapshot.debian.org/file/"
	csharpMCPDir        = constants.GhAwRootDirShell + "/lsp-mcp/csharp"
)

// The Node bookworm-slim image has no libssl3. Use Debian's immutable snapshot of
// libssl3 3.0.22-1~deb12u2 and verify the package before extracting its libraries.
var csharpMCPPins = []struct{ arch, rid, multiarch, sdkSHA512, roslynSHA256, sslSnapshotID, sslSHA256 string }{
	{"X64", "linux-x64", "x86_64-linux-gnu",
		"577d0eb17fec33d029104c5c63a1ab0accc3e28776274abef2218dbac5af18d2109b5406d26b31d76f5c245215e3ba0926a94c20246c672c41847c9e1eb1dc50",
		"aa6863c642261fae9517e807e97b3d87e2e4d5c536da5a9b69ca2fcd4274b8a9",
		"9646c07cf15db75bb019e7aa9bdfda2961f9addf", "cb4784740daa9b3b0eaea2b444bbefa686794afbbf3d678d238c1fd9875f2efd"},
	{"ARM64", "linux-arm64", "aarch64-linux-gnu",
		"3533a3869da219cac45c567aadac3d8e96cdf1c6a04fe1c1d5fdeefea5d45af8424488f0144730d11b4a751f7ad546fb11e4c2b2725cd8401efee726711f8f11",
		"1afd09b855b5cb0ffef850bff148cef5da5af1adbce6e982b02dde477d083f48",
		"3ab5134060ac0cccd08cc0a28c12cf68ad0c48a7", "3d04ecd8d0f57fed50d205abaeedfcc84c1960073ea085719c00add44b0ccd7f"},
}

// csharpLSPMCPBackend is the C# entry for lspMCPBackends. C# has no native agent LSP server;
// resolveLSPToolConfig already rejects it unless structural diffs or tools.lsp.mcp consume it.
var csharpLSPMCPBackend = lspMCPBackend{
	RuntimeFiles: []string{"lsp_mcp_csharp.cjs"},
	Mounts: func(*WorkflowData) []string {
		return []string{csharpMCPDir + "/dotnet:/dotnet:ro", csharpMCPDir + "/roslyn:/roslyn:ro", csharpMCPDir + "/native:/csharp-native:ro"}
	},
	InstallSteps: func(*WorkflowData) []GitHubActionStep {
		return []GitHubActionStep{csharpInstallStep("Install pinned Roslyn C# language server for read-only LSP MCP", csharpMCPDir)}
	},
	MemoryMB: 2048,
	TmpfsMB:  256,
	PIDs:     256,
}

// csharpAnalysisDir holds Roslyn for structural diffs; the analysis container mounts lspAnalysisDir at /tools.
const csharpAnalysisDir = lspAnalysisDir + "/csharp"

// csharpAnalysisArgs launch Roslyn through /usr/bin/env in the structural-diff container with the
// .NET host offline and kept in the container's temporary storage. Never add --extension.
var csharpAnalysisArgs = []string{
	"PATH=/tools/csharp/dotnet:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp", "DOTNET_CLI_HOME=/tmp", "NUGET_PACKAGES=/tmp/nuget",
	"LD_LIBRARY_PATH=/tools/csharp/native",
	"DOTNET_ROOT=/tools/csharp/dotnet", "DOTNET_MULTILEVEL_LOOKUP=0", "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1",
	"DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1", "DOTNET_gcServer=0", "DOTNET_EnableDiagnostics=0",
	"MSBUILDDISABLENODEREUSE=1",
	"/tools/csharp/dotnet/dotnet", "/tools/csharp/roslyn/Microsoft.CodeAnalysis.LanguageServer.dll",
	"--stdio", "--logLevel", "Warning", "--telemetryLevel", "off", "--extensionLogDirectory", "/tmp/logs",
}

// csharpInstallStep verifies and extracts the SDK, Roslyn, and native libraries outside the checkout.
func csharpInstallStep(name, root string) GitHubActionStep {
	step := GitHubActionStep{
		"      - name: " + name,
		"        shell: bash --noprofile --norc -eo pipefail {0}",
		"        timeout-minutes: 10",
		"        env:",
		"          BASH_ENV: ''",
		"        run: |",
		`          root="` + root + `"`,
		`          rm -rf "$root"`,
		`          mkdir -p "$root/dotnet" "$root/roslyn" "$root/native" "$root/download"`,
		`          case "$RUNNER_ARCH" in`,
	}
	for _, pin := range csharpMCPPins {
		step = append(step,
			`            `+pin.arch+`) rid=`+pin.rid+`; multiarch=`+pin.multiarch+`; sdk_sha512=`+pin.sdkSHA512+`; roslyn_sha256=`+pin.roslynSHA256+`; ssl_snapshot_id=`+pin.sslSnapshotID+`; ssl_sha256=`+pin.sslSHA256+` ;;`)
	}
	packageID := "roslyn-language-server.$rid"
	return append(step,
		`            *) echo "::error::C# LSP support requires an X64 or ARM64 Linux runner"; exit 1 ;;`,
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
		`          ssl="$root/download/libssl3.deb"`,
		`          curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 --retry 3 -o "$ssl" "`+debianSnapshotFiles+`$ssl_snapshot_id"`,
		`          echo "$ssl_sha256  $ssl" | sha256sum -c -`,
		`          dpkg-deb --extract "$ssl" "$root/download/ssl"`,
		`          install -m 0644 "$root/download/ssl/usr/lib/$multiarch/libssl.so.3" "$root/download/ssl/usr/lib/$multiarch/libcrypto.so.3" "$root/native/"`,
		`          rm -rf "$root/download"`,
		`          test -f "$root/roslyn/Microsoft.CodeAnalysis.LanguageServer.dll" && test -x "$root/dotnet/dotnet"`,
		`          chmod -R a+rX "$root"`,
	)
}
