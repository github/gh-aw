package setup

import "embed"

// TypeScriptLSPProject is the locked npm project staged by setup.sh.
//
//go:embed typescript-lsp/package.json typescript-lsp/package-lock.json
var TypeScriptLSPProject embed.FS

// YAMLLSPProject is the locked yaml-language-server npm project staged by setup.sh.
//
//go:embed yaml-lsp/package.json yaml-lsp/package-lock.json
var YAMLLSPProject embed.FS
