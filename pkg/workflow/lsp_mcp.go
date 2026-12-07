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

var lspMCPNavigationTools = []string{"list_symbols", "get_symbol", "find_symbol", "find_references"}

func lspMCPTools(data *WorkflowData) []string {
	if lspMCPMutationsAllowed(data) {
		return slices.Concat(lspMCPNavigationTools, []string{"refactor"})
	}
	return lspMCPNavigationTools
}

// lspMCPLanguageList names the tools.lsp.languages values that tools.lsp.mcp supports.
const lspMCPLanguageList = "csharp, go, java, javascript, markdown, python, rust, typescript, or yaml"

// goplsVersion pins gopls for native, structural, and read-only MCP Go backends. It must build with the default Go toolchain.
const goplsVersion = "0.24.0"
const goplsMCPDir = constants.GhAwRootDirShell + "/lsp-mcp/go"

// lspMCPBackend describes a built-in language backend of the LSP MCP server. The key in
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
	"csharp": csharpLSPMCPBackend,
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
		// Snapshot queries can start a second language server while the workspace server is resident.
		MemoryMB: 1024,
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
		"      - name: Install pinned gopls for LSP MCP",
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

// enabledLSPMCPBackends returns the enabled backends in their stable, sorted order.
func enabledLSPMCPBackends(data *WorkflowData) []lspMCPBackend {
	backends := make([]lspMCPBackend, 0, len(data.lspMCPBackends))
	for _, name := range data.lspMCPBackends {
		backends = append(backends, lspMCPBackends[name])
	}
	return backends
}

var lspMCPCheckoutPathPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// lspMCPWorkspaceMount exposes the primary worktree so refactoring is captured by normal patch tracking.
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
	mode := "rw"
	if !lspMCPMutationsAllowed(data) {
		mode = "ro"
	}
	return source + ":/workspace:" + mode, nil
}

// The independent MCP container must not weaken agent filesystem policy. Keep
// Cloud Hypervisor read-only too: a generated allowWrite entry does not prove
// that every path in the separate MCP checkout mount is writable in the guest.
func lspMCPMutationsAllowed(data *WorkflowData) bool {
	if !data.lspMCPRefactor || isCloudHypervisorRuntime(data) {
		return false
	}
	if data.SandboxConfig != nil && data.SandboxConfig.Config != nil && data.SandboxConfig.Config.Filesystem != nil {
		return false
	}
	return data.SandboxConfig == nil || data.SandboxConfig.Agent == nil ||
		data.SandboxConfig.Agent.Config == nil || data.SandboxConfig.Agent.Config.Filesystem == nil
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
	return nil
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

func (c *Compiler) generateLSPMCPSnapshotStep(yaml *strings.Builder, data *WorkflowData, engine CodingAgentEngine) error {
	if len(data.lspMCPExtensions) == 0 {
		return nil
	}
	extensions, err := json.Marshal(data.lspMCPExtensions)
	if err != nil {
		return fmt.Errorf("encode LSP MCP file selectors: %w", err)
	}
	checkout := normalizeCurrentCheckoutPatchPath(NewCheckoutManager(data.CheckoutConfigs).GetCurrentCheckoutPath())
	yaml.WriteString("      - name: Snapshot source for LSP MCP\n")
	yaml.WriteString("        id: capture_lsp_mcp_snapshot\n")
	yaml.WriteString("        timeout-minutes: 1\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	writeYAMLEnv(yaml, "          ", "GH_AW_LSP_MCP_EXTENSIONS", string(extensions))
	writeYAMLEnv(yaml, "          ", "GH_AW_LSP_MCP_CHECKOUT", checkout)
	var engineFiles, enginePrefixes []string
	if provider, ok := engine.(AgentFileProvider); ok {
		engineFiles = provider.GetAgentManifestFiles()
		enginePrefixes = provider.GetAgentManifestPathPrefixes()
	}
	policy, err := json.Marshal(map[string]any{
		"protectedFiles":        getAllManifestFiles(engineFiles...),
		"protectedPathPrefixes": append([]string{}, enginePrefixes...),
		"mutationsAllowed":      lspMCPMutationsAllowed(data),
	})
	if err != nil {
		return fmt.Errorf("encode LSP refactoring policy: %w", err)
	}
	writeYAMLEnv(yaml, "          ", "GH_AW_LSP_MCP_REFACTOR_POLICY", string(policy))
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
		SetupActionDestinationShell + "/lsp_refactor.cjs:/runtime/lsp_refactor.cjs:ro",
		SetupActionDestinationShell + "/symlink_guard.cjs:/runtime/symlink_guard.cjs:ro",
		SetupActionDestinationShell + "/error_codes.cjs:/runtime/error_codes.cjs:ro",
		SetupActionDestinationShell + "/mcp_logger.cjs:/runtime/mcp_logger.cjs:ro",
		SetupActionDestinationShell + "/error_helpers.cjs:/runtime/error_helpers.cjs:ro",
		lspMCPSnapshot + ":/snapshot.json:ro",
		constants.GhAwRootDirShell + "/lsp-mcp/refactor-policy.json:/refactor-policy.json:ro",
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
			"--user=${GH_AW_LSP_MCP_UID}:${GH_AW_LSP_MCP_GID}", fmt.Sprintf("--pids-limit=%d", pids), "--cpus=1", "--memory=" + memory, "--memory-swap=" + memory,
			"--tmpfs", fmt.Sprintf("/tmp:rw,noexec,nosuid,nodev,size=%dm", tmpfsMB), "--workdir", "/tmp",
		},
		"allowed": lspMCPTools(data),
	}, MCPConfigRenderer{Format: "json", IndentLevel: "                ", RequiresCopilotFields: true})
	if err != nil {
		return err
	}
	yaml.WriteString("              }" + renderMCPComma(isLast) + "\n")
	return nil
}
