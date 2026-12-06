package cli

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/codemod"
)

var lspCodemodLog = logger.New("cli:codemod_lsp")

func getLSPToToolsCodemod() Codemod {
	return Codemod{
		ID:           "lsp-to-tools-lsp",
		Name:         "Migrate native Copilot LSP to read-only tools.lsp",
		Description:  "Replaces built-in Copilot language servers with read-only LSP MCP and preserves structural diff settings.",
		IntroducedIn: "1.5.0",
		Guided:       true,
		Apply: func(content string, frontmatter map[string]any) (string, bool, error) {
			engine, _ := frontmatter["engine"].(map[string]any)
			tools, _ := frontmatter["tools"].(map[string]any)
			lsp, _ := tools["lsp"].(map[string]any)
			_, topLevel := frontmatter["lsp"]
			_, nested := engine["lsp"]
			_, servers := lsp["servers"]
			_, agent := lsp["agent"]
			_, diffOptions := lsp["structural-diff"]
			hasConsumer := lsp["mcp"] == true || lsp["structural-diffs"] == true || diffOptions
			languages, _ := lsp["languages"].([]any)
			if !topLevel && !nested && !servers && !agent && (hasConsumer || len(languages) == 0) {
				return content, false, nil
			}
			return codemod.Apply(content, migrateNativeLSP)
		},
	}
}

func migrateNativeLSP(f *codemod.Frontmatter) error {
	lspPath := []string{"tools", "lsp"}
	paths := [][]string{{"lsp"}, {"engine", "lsp"}, {"tools", "lsp", "servers"}}
	var migrated []string
	found := false
	engineLSP := false
	for _, path := range paths {
		raw, exists := f.Lookup(path...)
		if !exists {
			continue
		}
		field := strings.Join(path, ".")
		if found {
			return errors.New("multiple native LSP server declarations; reconcile them manually before migrating to tools.lsp")
		}
		found = true
		engineLSP = path[0] == "engine"
		selectors, err := migrateNativeLSPServers(field, raw)
		if err != nil {
			return err
		}
		migrated = selectors
	}
	rawLSP, configured := f.Lookup(lspPath...)
	lsp, valid := rawLSP.(map[string]any)
	if configured && !valid {
		return errors.New("tools.lsp must be a mapping before native LSP can be migrated")
	}
	agent, explicitAgent := lsp["agent"]
	if _, ok := agent.(bool); explicitAgent && !ok {
		return errors.New("tools.lsp.agent must be a boolean before native LSP can be migrated")
	}
	rawLanguages, hasLanguages := lsp["languages"]
	languages, ok := rawLanguages.([]any)
	if hasLanguages && !ok {
		return errors.New("tools.lsp.languages must be a list before native LSP can be migrated")
	}
	_, diffOptions := lsp["structural-diff"]
	structural := lsp["structural-diffs"] == true || diffOptions
	if agent == false && len(migrated) > 0 {
		return errors.New("native LSP servers are configured alongside tools.lsp.agent: false; choose the intended tools.lsp languages manually")
	}
	for _, language := range migrated {
		if !slices.Contains(languages, any(language)) {
			languages = append(languages, language)
		}
	}
	mcp, explicitMCP := lsp["mcp"]
	if _, ok := mcp.(bool); explicitMCP && !ok {
		return errors.New("tools.lsp.mcp must be a boolean before native LSP can be migrated")
	}
	enableMCP := len(languages) > 0 && agent != false && (agent == true || len(migrated) > 0 || !structural)
	if enableMCP && mcp == false {
		return errors.New("native LSP has no replacement while tools.lsp.mcp is explicitly false; choose whether to enable MCP manually")
	}
	dropLanguages := agent == false && !structural && mcp != true
	proposed := make(map[string]any, len(lsp)+2)
	maps.Copy(proposed, lsp)
	delete(proposed, "agent")
	delete(proposed, "servers")
	if len(migrated) > 0 {
		proposed["languages"] = languages
	}
	if enableMCP {
		proposed["mcp"] = true
	}
	if dropLanguages {
		delete(proposed, "languages")
	}
	runsOn, _ := f.Lookup("runs-on")
	if err := workflow.ValidateLSPToolConfig(proposed, runsOn); err != nil {
		return fmt.Errorf("cannot migrate native LSP automatically: %w", err)
	}
	lspCodemodLog.Print("Migrating native Copilot LSP to read-only tools.lsp")
	if len(migrated) > 0 {
		if err := f.Set([]string{"tools", "lsp", "languages"}, languages); err != nil {
			return err
		}
	}
	if enableMCP && mcp != true {
		if err := f.Set([]string{"tools", "lsp", "mcp"}, true); err != nil {
			return err
		}
	}
	if dropLanguages {
		if err := f.Remove("tools", "lsp", "languages"); err != nil {
			return err
		}
	}
	for _, path := range append(paths, []string{"tools", "lsp", "agent"}) {
		if err := f.Remove(path...); err != nil {
			return err
		}
	}
	if engineLSP {
		if err := f.PruneEmpty("engine"); err != nil {
			return err
		}
	}
	return f.PruneEmpty(lspPath...)
}

func migrateNativeLSPServers(field string, raw any) ([]string, error) {
	servers, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("cannot migrate %s: expected a language server mapping", field)
	}
	var languages []string
	seen := make(map[string]bool, len(servers))
	for _, name := range sliceutil.SortedKeys(servers) {
		server, _ := servers[name].(map[string]any)
		key := strings.ToLower(strings.TrimSpace(name))
		if seen[key] {
			return nil, fmt.Errorf("cannot migrate duplicate spellings of built-in server %s.%s; reconcile them manually", field, key)
		}
		seen[key] = true
		command := map[string]string{
			"go": "gopls", "java": "gh-aw-jdtls", "markdown": "marksman",
			"python": "pyright-langserver", "rust": "rust-analyzer",
			"typescript": "typescript-language-server", "yaml": "yaml-language-server",
		}[key]
		fail := func() ([]string, error) {
			return nil, fmt.Errorf("cannot migrate custom or unrecognized server %s.%s; select a built-in tools.lsp language or configure a separate mcp-servers entry manually", field, name)
		}
		if command == "" || server["command"] != command || server["version"] != nil {
			return fail()
		}
		for option := range server {
			if option != "command" && option != "args" && option != "fileExtensions" {
				return fail()
			}
		}
		if args, exists := server["args"]; exists {
			values, ok := args.([]any)
			expected := ""
			switch key {
			case "markdown":
				expected = "server"
			case "python", "typescript", "yaml":
				expected = "--stdio"
			}
			if !ok || len(values) > 0 && (expected == "" || len(values) != 1 || values[0] != expected) {
				return fail()
			}
		}
		extensions, _ := server["fileExtensions"].(map[string]any)
		if len(extensions) == 0 {
			return fail()
		}
		for _, ext := range sliceutil.SortedKeys(extensions) {
			selector := key
			if strings.EqualFold(strings.TrimSpace(name), "typescript") && nativeLSPExtensions["javascript"][ext] != "" {
				selector = "javascript"
			}
			if nativeLSPExtensions[selector][ext] == "" || extensions[ext] != nativeLSPExtensions[selector][ext] {
				return fail()
			}
			if !slices.Contains(languages, selector) {
				languages = append(languages, selector)
			}
		}
	}
	return languages, nil
}

var nativeLSPExtensions = map[string]map[string]string{
	"go":         {".go": "go"},
	"java":       {".java": "java"},
	"markdown":   {".md": "markdown", ".markdown": "markdown"},
	"python":     {".py": "python", ".pyi": "python"},
	"rust":       {".rs": "rust"},
	"typescript": {".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript"},
	"javascript": {".js": "javascript", ".jsx": "javascriptreact", ".cjs": "javascript", ".mjs": "javascript"},
	"yaml":       {".yaml": "yaml", ".yml": "yaml"},
}
