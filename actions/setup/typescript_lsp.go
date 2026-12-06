package setup

import "embed"

// TypeScriptLSPProject is the locked npm project staged by setup.sh.
//
//go:embed typescript-lsp/package.json typescript-lsp/package-lock.json
var TypeScriptLSPProject embed.FS

//go:embed bash-lsp/package.json
var BashLSPManifest []byte

//go:embed bash-lsp/package-lock.json
var BashLSPLock []byte
