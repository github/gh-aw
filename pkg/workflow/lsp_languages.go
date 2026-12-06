package workflow

// LSPServerConfig describes a trusted language server used in structural analysis.
type LSPServerConfig struct {
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	FileExtensions map[string]string `json:"fileExtensions,omitempty"`
}

const pyrightLSPVersion = "1.1.399"

type lspInstallSpec struct {
	AnalysisCommand string
	AnalysisArgs    []string
	AnalysisNpmArgs []string
	Languages       map[string]map[string]string
	StepName        string
	NpmPackage      string
	RuntimeID       string
}

var lspInstallSpecs = map[string]lspInstallSpec{
	"csharp": {
		AnalysisCommand: "/usr/bin/env",
		AnalysisArgs:    csharpAnalysisArgs,
		Languages:       map[string]map[string]string{"csharp": {".cs": "csharp"}},
		StepName:        "Install pinned Roslyn C# language server",
	},
	"go": {
		AnalysisCommand: "/tools/bin/gopls",
		Languages:       map[string]map[string]string{"go": {".go": "go"}},
		StepName:        "Install Go LSP dependencies",
		RuntimeID:       "go",
	},
	"java": {
		Languages: map[string]map[string]string{"java": {".java": "java"}},
	},
	"markdown": {
		AnalysisCommand: "/tools/bin/marksman",
		AnalysisArgs:    []string{"server"},
		Languages:       map[string]map[string]string{"markdown": {".md": "markdown", ".markdown": "markdown"}},
		StepName:        "Install Markdown LSP dependencies",
	},
	"python": {
		// Pyright otherwise looks up a Python interpreter on PATH.
		AnalysisCommand: "/usr/bin/env",
		AnalysisArgs:    []string{"PATH=/nonexistent", "/usr/local/bin/node", "/tools/bin/pyright-langserver", "--stdio"},
		AnalysisNpmArgs: []string{"--omit=optional"},
		Languages:       map[string]map[string]string{"python": {".py": "python", ".pyi": "python"}},
		StepName:        "Install Python LSP dependencies",
		NpmPackage:      "pyright@" + pyrightLSPVersion,
		RuntimeID:       "node",
	},
	"rust": {
		Languages: map[string]map[string]string{"rust": {".rs": "rust"}},
	},
	"typescript": {
		AnalysisCommand: "/typescript/node_modules/.bin/typescript-language-server",
		AnalysisArgs:    []string{"--stdio"},
		Languages: map[string]map[string]string{
			"javascript": {".js": "javascript", ".jsx": "javascriptreact", ".mjs": "javascript", ".cjs": "javascript"},
			"typescript": {".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript"},
		},
		RuntimeID: "node",
	},
	"yaml": {
		AnalysisCommand: "/tools/bin/yaml-language-server",
		AnalysisArgs:    []string{"--stdio"},
		Languages:       map[string]map[string]string{"yaml": {".yaml": "yaml", ".yml": "yaml"}},
		StepName:        "Install YAML LSP dependencies",
		NpmPackage:      "yaml-language-server@1.15.0",
		RuntimeID:       "node",
	},
}
