package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

const lspMCPServerName = "lsp"
const lspMCPSnapshot = constants.GhAwRootDirShell + "/lsp-mcp/snapshot.json"
const lspMCPMinGatewayVersion = "v0.5.17"
const isolatedLSPImage = "node:24-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f"

var lspMCPTools = []string{"list_symbols", "get_symbol", "find_symbol", "find_references"}

// lspMCPLanguageList names the tools.lsp.languages values that tools.lsp.mcp supports.
const lspMCPLanguageList = "csharp, go, java, javascript, markdown, python, rust, typescript, or yaml"

// goplsVersion pins gopls for native, structural, and read-only MCP Go backends. It must build with the default Go toolchain.
const goplsVersion = "0.24.0"
const goplsMCPDir = constants.GhAwRootDirShell + "/lsp-mcp/go"

// The C# backend runs the pinned Roslyn language server on a pinned .NET SDK. The SDK provides the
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

// lspMCPBackend describes a built-in language backend of the read-only LSP MCP server. The key in
// lspMCPBackends is both the tools.lsp.languages built-in key and the runtime backend name passed
// to lsp_mcp_server.cjs. Each backend is launched only from trusted, read-only mounts.
type lspMCPBackend struct {
	// RuntimeFiles are setup-action scripts mounted read-only at /runtime/<file>.
	RuntimeFiles []string
	// Mounts returns read-only tool mounts produced by InstallSteps outside the checkout.
	Mounts func(*WorkflowData) []string
	// InstallSteps provision the pinned server before the MCP gateway starts.
	InstallSteps func(*WorkflowData) []GitHubActionStep
	// RuntimeID is a runtime manager ID that InstallSteps require.
	RuntimeID string
	// Container budget contributed by this backend; budgets of enabled backends are summed.
	MemoryMB, TmpfsMB, PIDs int
}

var lspMCPBackends = map[string]lspMCPBackend{
	"csharp": {
		RuntimeFiles: []string{"lsp_mcp_csharp.cjs"},
		Mounts: func(*WorkflowData) []string {
			return []string{csharpMCPDir + "/dotnet:/dotnet:ro", csharpMCPDir + "/roslyn:/roslyn:ro"}
		},
		InstallSteps: func(*WorkflowData) []GitHubActionStep { return []GitHubActionStep{csharpMCPInstallStep()} },
		MemoryMB:     2048,
		TmpfsMB:      256,
		PIDs:         256,
	},
	"go": {
		RuntimeFiles: []string{"lsp_mcp_go.cjs"},
		Mounts: func(*WorkflowData) []string {
			return []string{goplsMCPDir + "/bin:/gopls:ro", goplsMCPDir + "/goroot:/goroot:ro"}
		},
		InstallSteps: func(*WorkflowData) []GitHubActionStep { return []GitHubActionStep{goplsMCPInstallStep()} },
		RuntimeID:    "go",
		MemoryMB:     1024,
		TmpfsMB:      128,
		PIDs:         128,
	},
	"java": {
		RuntimeFiles: javaLSPMCPRuntimeFiles,
		Mounts:       javaLSPMCPMounts,
		InstallSteps: javaLSPMCPInstallSteps,
		MemoryMB:     javaLSPMCPMemoryMB,
		TmpfsMB:      javaLSPMCPScratchMB,
		PIDs:         javaLSPMCPPidsLimit,
	},
	"python": {
		RuntimeFiles: []string{"lsp_mcp_python.cjs", "lsp_mcp_python_guard.cjs"},
		Mounts:       pythonLSPMCPMounts,
		InstallSteps: pythonLSPMCPInstallSteps,
		RuntimeID:    "node",
		MemoryMB:     512,
		TmpfsMB:      32,
		PIDs:         64,
	},
	"rust": {
		RuntimeFiles: []string{"lsp_mcp_rust.cjs"},
		Mounts:       func(*WorkflowData) []string { return []string{rustLSPDir + ":/rust:ro"} },
		InstallSteps: func(*WorkflowData) []GitHubActionStep { return []GitHubActionStep{generateRustLSPInstallStep()} },
		MemoryMB:     1024,
		TmpfsMB:      32,
		PIDs:         64,
	},
	"typescript": {
		RuntimeFiles: []string{"lsp_mcp_typescript.cjs"},
		Mounts:       func(*WorkflowData) []string { return []string{typescriptLSPDir + ":/typescript:ro"} },
		InstallSteps: func(data *WorkflowData) []GitHubActionStep {
			return NewLSPManager(map[string]LSPServerConfig{"typescript": {}}).generateInstallSteps(nil, false, data.lspPins)
		},
		MemoryMB: 512,
		TmpfsMB:  32,
		PIDs:     64,
	},
	"markdown": {
		RuntimeFiles: markdownLSPMCPRuntimeFiles,
		Mounts:       markdownLSPMCPMounts,
		InstallSteps: markdownLSPMCPInstallSteps,
		MemoryMB:     lspMCPBackendMemoryMB,
		TmpfsMB:      32,
		PIDs:         64,
	},
	"yaml": {
		RuntimeFiles: yamlLSPMCPRuntimeFiles,
		Mounts:       yamlLSPMCPMounts,
		InstallSteps: yamlLSPMCPInstallSteps,
		RuntimeID:    "node",
		MemoryMB:     lspMCPBackendMemoryMB,
		TmpfsMB:      32,
		PIDs:         64,
	},
}

// goplsMCPInstallStep builds pinned gopls with the trusted runner toolchain in a directory outside
// the checkout, so repository go.mod, go.work, toolchain directives, and env files do not apply.
// It links the toolchain's GOROOT next to gopls for a fixed read-only mount.
func goplsMCPInstallStep() GitHubActionStep {
	return GitHubActionStep{
		"      - name: Install pinned gopls for read-only LSP MCP",
		"        shell: bash --noprofile --norc -eo pipefail {0}",
		"        timeout-minutes: 10",
		"        env:",
		"          BASH_ENV: ''",
		"        run: |",
		`          root="` + goplsMCPDir + `"`,
		`          rm -rf "$root"`,
		`          mkdir -p "$root/bin" "$root/build"`,
		`          cd "$root/build"`,
		`          go_root="$(env -u GOROOT -u GOFLAGS GOENV=off GOWORK=off GOTOOLCHAIN=local go env GOROOT)"`,
		`          if [[ ! "$go_root" =~ ^/[A-Za-z0-9._/+-]+$ || ! -x "$go_root/bin/go" ]]; then`,
		`            echo "::error::tools.lsp.mcp could not locate a trusted Go toolchain"`,
		`            exit 1`,
		`          fi`,
		`          env -u GOROOT GOBIN="$root/bin" GOPATH="$root/build/gopath" GOMODCACHE="$root/build/gopath/pkg/mod" GOCACHE="$root/build/cache" \`,
		`            GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS= CGO_ENABLED=0 GOPRIVATE= GONOPROXY= GONOSUMDB= GOINSECURE= \`,
		`            GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org "$go_root/bin/go" install golang.org/x/tools/gopls@v` + goplsVersion,
		`          ln -s "$go_root" "$root/goroot"`,
		`          cd "$root"`,
		`          chmod -R u+w "$root/build"`,
		`          rm -rf "$root/build"`,
	}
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

// enabledLSPMCPBackends returns the enabled backends in their stable, sorted order.
func enabledLSPMCPBackends(data *WorkflowData) []lspMCPBackend {
	backends := make([]lspMCPBackend, 0, len(data.lspMCPBackends))
	for _, name := range data.lspMCPBackends {
		backends = append(backends, lspMCPBackends[name])
	}
	return backends
}

var lspMCPCheckoutPathPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// lspMCPWorkspaceMount mounts the live primary checkout read-only at /workspace for workspace symbol queries.
func lspMCPWorkspaceMount(data *WorkflowData) (string, error) {
	raw := strings.TrimSpace(NewCheckoutManager(data.CheckoutConfigs).GetCurrentCheckoutPath())
	checkout := normalizeCurrentCheckoutPatchPath(raw)
	if checkout == "" && raw != "" && raw != "." && raw != "./" {
		return "", fmt.Errorf("tools.lsp.mcp requires the primary checkout path to stay inside the workspace (found %q)", raw)
	}
	if checkout != "" && (!lspMCPCheckoutPathPattern.MatchString(checkout) || strings.HasPrefix(checkout, "-")) {
		return "", fmt.Errorf("tools.lsp.mcp requires a primary checkout path of letters, digits, '.', '_', '-', and '/' (found %q)", raw)
	}
	source := "${GITHUB_WORKSPACE}"
	if checkout != "" {
		source += "/" + checkout
	}
	return source + ":/workspace:ro", nil
}

func validateLSPMCPEngine(engine string) error {
	switch engine {
	case "", "copilot", "claude", "codex":
		return nil
	default:
		return fmt.Errorf("tools.lsp.mcp is supported only by the Copilot, Claude, and Codex engines (found %q)", engine)
	}
}

func validateLSPMCPRunner(runsOn any, backends []string) error {
	for _, label := range extractRunnerLabels(runsOn) {
		label = strings.ToLower(label)
		if strings.HasPrefix(label, "macos") || strings.HasPrefix(label, "windows") || label == "ubuntu-slim" {
			return errors.New("tools.lsp.mcp requires a Linux runner with Docker; use ubuntu-latest")
		}
		// The pinned rust-analyzer release is the Linux x64 build only.
		if slices.Contains(backends, "rust") && (strings.Contains(label, "arm") || strings.Contains(label, "aarch64")) {
			return errors.New("tools.lsp.mcp with rust requires a Linux x64 runner; use ubuntu-latest")
		}
	}
	return nil
}

func validateLSPMCPWorkflow(data *WorkflowData) error {
	if len(data.lspMCPExtensions) == 0 {
		return nil
	}
	if typescriptLSPPinsErr != nil {
		return fmt.Errorf("load bundled TypeScript LSP pins: %w", typescriptLSPPinsErr)
	}
	if yamlLSPPinsErr != nil && slices.Contains(data.lspMCPBackends, "yaml") {
		return fmt.Errorf("load bundled YAML LSP pins: %w", yamlLSPPinsErr)
	}
	hasCurrentCheckout := false
	for _, checkout := range data.CheckoutConfigs {
		if checkout.Current {
			hasCurrentCheckout = true
			break
		}
	}
	switch {
	case data.CheckoutDisabled || (data.CheckoutSkipDefault && !hasCurrentCheckout):
		return errors.New("tools.lsp.mcp requires a primary repository checkout")
	case enclavesEnabled(data):
		return errors.New("tools.lsp.mcp is not supported with enclaves")
	}
	if data.SandboxConfig != nil && data.SandboxConfig.MCP != nil {
		gateway := data.SandboxConfig.MCP
		if (gateway.Container != "" && gateway.Container != constants.DefaultMCPGatewayContainer) ||
			gateway.Entrypoint != "" || len(gateway.EntrypointArgs) > 0 || len(gateway.Args) > 0 {
			return errors.New("tools.lsp.mcp requires the built-in MCP gateway container and startup command")
		}
	}
	if _, err := lspMCPWorkspaceMount(data); err != nil {
		return err
	}
	version := effectiveMCPGatewayVersion(data)
	if strings.EqualFold(version, "latest") || !versionAtLeast(version, string(constants.DefaultMCPGatewayVersion), lspMCPMinGatewayVersion) {
		return fmt.Errorf("tools.lsp.mcp requires a pinned MCP Gateway version %s or newer", lspMCPMinGatewayVersion)
	}
	return validateLSPMCPEngine(ResolveEngineID(data))
}

func agentLSPInstallSteps(data *WorkflowData) []GitHubActionStep {
	manager := NewLSPManager(data.LSP)
	if len(data.lspMCPExtensions) == 0 {
		return manager.GenerateInstallSteps(data)
	}
	// The pinned MCP TypeScript install also serves the agent's TypeScript server.
	if slices.Contains(data.lspMCPBackends, "typescript") {
		delete(manager.servers, "typescript")
	}
	steps := manager.GenerateInstallSteps(data)
	for _, backend := range enabledLSPMCPBackends(data) {
		steps = append(steps, backend.InstallSteps(data)...)
	}
	return steps
}

func (c *Compiler) generateLSPMCPSnapshotStep(yaml *strings.Builder, data *WorkflowData) error {
	if len(data.lspMCPExtensions) == 0 {
		return nil
	}
	extensions, err := json.Marshal(data.lspMCPExtensions)
	if err != nil {
		return fmt.Errorf("encode LSP MCP file selectors: %w", err)
	}
	checkout := normalizeCurrentCheckoutPatchPath(NewCheckoutManager(data.CheckoutConfigs).GetCurrentCheckoutPath())
	yaml.WriteString("      - name: Snapshot source for read-only LSP MCP\n")
	yaml.WriteString("        id: capture_lsp_mcp_snapshot\n")
	yaml.WriteString("        timeout-minutes: 1\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	writeYAMLEnv(yaml, "          ", "GH_AW_LSP_MCP_EXTENSIONS", string(extensions))
	writeYAMLEnv(yaml, "          ", "GH_AW_LSP_MCP_CHECKOUT", checkout)
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { main } = require('" + SetupActionDestination + "/lsp_mcp_snapshot.cjs');\n")
	yaml.WriteString("            main(core);\n")
	return nil
}

func renderLSPMCP(yaml *strings.Builder, data *WorkflowData, isLast bool) error {
	workspaceMount, err := lspMCPWorkspaceMount(data)
	if err != nil {
		return err
	}
	entrypointArgs := []any{"/runtime/lsp_mcp_server.cjs"}
	mounts := []any{
		SetupActionDestinationShell + "/lsp_mcp_server.cjs:/runtime/lsp_mcp_server.cjs:ro",
		SetupActionDestinationShell + "/lsp_mcp_common.cjs:/runtime/lsp_mcp_common.cjs:ro",
		SetupActionDestinationShell + "/lsp_client.cjs:/runtime/lsp_client.cjs:ro",
		lspMCPSnapshot + ":/snapshot.json:ro",
	}
	memoryMB, tmpfsMB, pids := 0, 0, 0
	for i, backend := range enabledLSPMCPBackends(data) {
		entrypointArgs = append(entrypointArgs, data.lspMCPBackends[i])
		for _, file := range backend.RuntimeFiles {
			mounts = append(mounts, SetupActionDestinationShell+"/"+file+":/runtime/"+file+":ro")
		}
		for _, mount := range backend.Mounts(data) {
			mounts = append(mounts, mount)
		}
		memoryMB += backend.MemoryMB
		tmpfsMB += backend.TmpfsMB
		pids += backend.PIDs
	}
	mounts = append(mounts, workspaceMount)
	memory := fmt.Sprintf("%dm", memoryMB)
	yaml.WriteString("              \"lsp\": {\n")
	err = renderSharedMCPConfig(yaml, lspMCPServerName, map[string]any{
		"type":           "stdio",
		"container":      data.isolatedLSPImage(),
		"entrypoint":     "/usr/local/bin/node",
		"entrypointArgs": entrypointArgs,
		"mounts":         mounts,
		"args": []any{
			"--pull=never", "--network", "none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
			"--user=65532:65532", fmt.Sprintf("--pids-limit=%d", pids), "--cpus=1", "--memory=" + memory, "--memory-swap=" + memory,
			"--tmpfs", fmt.Sprintf("/tmp:rw,noexec,nosuid,nodev,size=%dm", tmpfsMB), "--workdir", "/tmp",
		},
		"allowed": lspMCPTools,
	}, MCPConfigRenderer{Format: "json", IndentLevel: "                ", RequiresCopilotFields: true})
	if err != nil {
		return err
	}
	yaml.WriteString("              }" + renderMCPComma(isLast) + "\n")
	return nil
}
