package setup

import "embed"

// YAMLLSPProject is the locked yaml-language-server npm project staged by setup.sh.
//
//go:embed yaml-lsp/package.json yaml-lsp/package-lock.json
var YAMLLSPProject embed.FS
