package workflow

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
)

// Custom read-only LSP MCP backends wrap author-provided language servers. With tools.lsp.agent: false
// and tools.lsp.mcp: true, each tools.lsp.servers entry runs inside the hardened LSP MCP container,
// launched from lspMCPCustomToolsDir/<name>, which is mounted read-only at /lsp-mcp/custom/<name>.
// Workflow steps install the server there before the MCP gateway starts.
const (
	lspMCPCustomToolsDir      = lspMCPToolsDir + "/custom"
	lspMCPCustomContainerRoot = "/lsp-mcp/custom"
	lspMCPCustomBackendPrefix = "custom:"
)

var (
	lspMCPCustomNamePattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	lspMCPCustomCommandPattern    = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
	lspMCPCustomExtensionPattern  = regexp.MustCompile(`^\.[a-z0-9_+-]{1,16}$`)
	lspMCPCustomLanguageIDPattern = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)
)

// lspMCPCustomSpec is the launch specification passed to lsp_mcp_custom.cjs.
type lspMCPCustomSpec struct {
	Name       string            `json:"name"`
	Command    string            `json:"command"`
	Args       []string          `json:"args"`
	Extensions map[string]string `json:"extensions"`
}

// resolveLSPMCPCustomServers validates tools.lsp.servers entries used as custom read-only MCP backends.
// Extensions must not overlap each other or the extensions of selected built-in backends.
func resolveLSPMCPCustomServers(servers map[string]LSPServerConfig, builtinExtensions map[string]string) (map[string]LSPServerConfig, error) {
	owners := make(map[string]string, len(builtinExtensions))
	for extension := range builtinExtensions {
		owners[strings.ToLower(extension)] = "tools.lsp.languages"
	}
	result := make(map[string]LSPServerConfig, len(servers))
	for _, name := range sliceutil.SortedKeys(servers) {
		server := servers[name]
		field := "tools.lsp.servers." + name
		if !lspMCPCustomNamePattern.MatchString(name) {
			return nil, NewValidationError(field, name, "custom LSP MCP server names must be lowercase letters, digits, '-' or '_' (at most 64 characters)",
				"Rename the server, for example 'vue' or 'my-lsp'.")
		}
		if err := validateLSPMCPCustomCommand(name, server.Command); err != nil {
			return nil, err
		}
		for index, arg := range server.Args {
			if arg == "" || strings.ContainsAny(arg, "\x00\r\n") {
				return nil, fmt.Errorf("%s.args[%d] must be a nonempty single-line string", field, index)
			}
		}
		if server.Version != "" {
			return nil, NewValidationError(field+".version", server.Version, "custom LSP MCP servers are not installed by the compiler",
				fmt.Sprintf("Remove version and install the server under %s/%s in workflow steps.", lspMCPCustomToolsDir, name))
		}
		if len(server.FileExtensions) == 0 {
			return nil, fmt.Errorf("%s.fileExtensions must define at least one file extension mapping", field)
		}
		for _, extension := range sliceutil.SortedKeys(server.FileExtensions) {
			if !lspMCPCustomExtensionPattern.MatchString(extension) {
				return nil, NewValidationError(field+".fileExtensions", extension, "file extensions must be lowercase, start with '.', and contain only letters, digits, '_', '+' or '-'",
					"Use an extension such as '.vue'.")
			}
			if languageID := server.FileExtensions[extension]; !lspMCPCustomLanguageIDPattern.MatchString(languageID) {
				return nil, NewValidationError(field+".fileExtensions."+extension, languageID, "language IDs must contain only letters, digits, '.', '_', '+' or '-'",
					"Use an LSP language ID such as 'vue'.")
			}
			if owner, exists := owners[extension]; exists {
				return nil, fmt.Errorf("%s.fileExtensions: %q is already served by %s; each extension must belong to one LSP MCP backend", field, extension, owner)
			}
			owners[extension] = field
		}
		result[name] = server
	}
	return result, nil
}

// validateLSPMCPCustomCommand accepts a bare executable name resolved on the container PATH, or an
// absolute path inside the server's read-only tool mount.
func validateLSPMCPCustomCommand(name, command string) error {
	field := "tools.lsp.servers." + name + ".command"
	root := lspMCPCustomContainerRoot + "/" + name + "/"
	switch {
	case command == "":
		return fmt.Errorf("%s is required", field)
	case lspMCPCustomCommandPattern.MatchString(command) && command != "." && command != "..":
		return nil
	case strings.HasPrefix(command, root):
		for part := range strings.SplitSeq(strings.TrimPrefix(command, root), "/") {
			if part == "" || part == "." || part == ".." || !lspMCPCustomCommandPattern.MatchString(part) {
				return NewValidationError(field, command, "the command path must be normalized", "Use a path such as '"+root+"bin/server'.")
			}
		}
		return nil
	default:
		return NewValidationError(field, command,
			"custom LSP MCP servers run in an isolated container and can only launch an executable name or a path under "+root,
			fmt.Sprintf("Install the server under %s/%s in workflow steps and set command to '%sbin/<executable>' or the executable name.", lspMCPCustomToolsDir, name, root))
	}
}

// customLSPMCPBackends returns the enabled custom backends and their server entrypoint arguments, sorted by name.
func customLSPMCPBackends(data *WorkflowData) ([]lspMCPBackend, []string, error) {
	names := sliceutil.SortedKeys(data.lspMCPCustomServers)
	backends := make([]lspMCPBackend, 0, len(names))
	args := make([]string, 0, len(names))
	for _, name := range names {
		server := data.lspMCPCustomServers[name]
		spec, err := json.Marshal(lspMCPCustomSpec{Name: name, Command: server.Command, Args: append([]string{}, server.Args...), Extensions: server.FileExtensions})
		if err != nil {
			return nil, nil, fmt.Errorf("encode custom LSP MCP server %q: %w", name, err)
		}
		// Base64 keeps author-provided commands and arguments inert in every rendered config format.
		args = append(args, lspMCPCustomBackendPrefix+base64.RawURLEncoding.EncodeToString(spec))
		backends = append(backends, lspMCPCustomBackend(name))
	}
	return backends, args, nil
}

func lspMCPCustomBackend(name string) lspMCPBackend {
	dir := lspMCPCustomToolsDir + "/" + name
	return lspMCPBackend{
		RuntimeFiles: []string{"lsp_mcp_custom.cjs"},
		Mounts: func(*WorkflowData) []string {
			return []string{dir + ":" + lspMCPCustomContainerRoot + "/" + name + ":ro"}
		},
		// Workflow steps install the server; ensure the mount source exists so Docker does not create it as root.
		InstallSteps: func(*WorkflowData) []GitHubActionStep {
			return []GitHubActionStep{{
				"      - name: Prepare custom LSP MCP server " + name,
				"        shell: bash",
				"        run: mkdir -p \"" + dir + "\"",
			}}
		},
		MemoryMB: lspMCPBackendMemoryMB,
		TmpfsMB:  64,
		PIDs:     64,
	}
}
