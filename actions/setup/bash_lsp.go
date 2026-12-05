package setup

import _ "embed"

//go:embed bash-lsp/package.json
var BashLSPManifest []byte

//go:embed bash-lsp/package-lock.json
var BashLSPLock []byte
