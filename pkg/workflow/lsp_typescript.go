package workflow

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

const (
	typescriptLSPDir    = constants.GhAwRootDirShell + "/engine-cli/typescript-lsp"
	typescriptLSPBinDir = typescriptLSPDir + "/node_modules/.bin"
)

var typescriptLSPVersion, typescriptLSPManifestSHA256, typescriptLSPLockSHA256, typescriptLSPPinsErr = loadTypeScriptLSPPins()

func loadTypeScriptLSPPins() (version, manifestSHA256, lockSHA256 string, err error) {
	manifest, err := setup.TypeScriptLSPProject.ReadFile("typescript-lsp/package.json")
	if err != nil {
		return "", "", "", err
	}
	lock, err := setup.TypeScriptLSPProject.ReadFile("typescript-lsp/package-lock.json")
	if err != nil {
		return "", "", "", err
	}
	var project struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(manifest, &project); err != nil {
		return "", "", "", err
	}
	version = project.Dependencies["typescript-language-server"]
	if version == "" {
		return "", "", "", errors.New("embedded TypeScript LSP manifest is missing the typescript-language-server version")
	}
	return version, fmt.Sprintf("%x", sha256.Sum256(manifest)), fmt.Sprintf("%x", sha256.Sum256(lock)), nil
}

func generateTypeScriptLSPInstallStep(pin *lspReleasePin) actions.RunStep {
	command := fmt.Sprintf(`bash "%s/install_typescript_lsp.sh" %s %s`, SetupActionDestinationShell, typescriptLSPManifestSHA256, typescriptLSPLockSHA256)
	if pin != nil {
		command += " " + pin.Version + " " + pin.SHA256
	}
	var step actions.RunStep
	step.Name = "Install TypeScript LSP dependencies"
	step.Shell = "bash"
	step.Run = command + "\n"
	return step
}

func prependTypeScriptLSPPath(data *EngineRun, command string) string {
	// Restore the staged path inside sandbox and WSL shells, which may rebuild PATH.
	if _, ok := NewLSPManager(data.EffectiveTools().LSP.AgentServers).servers["typescript"]; ok {
		return `export PATH="` + typescriptLSPBinDir + `:$PATH" && ` + command
	}
	return command
}
