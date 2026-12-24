package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/model/engine"
)

const copilotSDKNodeTargetDir = constants.GhAwRootDirShell + "/engine-cli/copilot-sdk"
const copilotSDKNodeInstallCommand = `bash "${RUNNER_TEMP}/gh-aw/actions/install_copilot_sdk.sh"`

type copilotSDKNPMProject struct {
	variant string
	digest  string
	version string
}

type copilotSDKNPMProjectPin = engine.CopilotSDKNPMProjectPin

func validateCopilotSDKPin(data *WorkflowData) error {
	if data == nil || data.Engine == nil || data.Engine.CopilotSDKPin == nil {
		return nil
	}
	if !data.Engine.CopilotSDKPin.Valid() {
		return errors.New("engine.copilot-sdk requires an exact stable version and a lowercase 64-character sha256")
	}
	if runEngineID(workflowEngineSettings(data)) != "copilot" || selectDefaultCopilotSDKInstallSpec(data.Engine).npm == nil {
		return errors.New("engine.copilot-sdk version and sha256 are supported only for npm-backed Copilot SDK drivers")
	}
	if data.Checkout.Disabled {
		return errors.New("engine.copilot-sdk version and sha256 require a checkout containing .github/aw/copilot-sdk")
	}
	return nil
}

var (
	copilotSDKNodeProject       = newCopilotSDKNPMProject("node", setup.CopilotSDKNodeManifest, setup.CopilotSDKNodeLock)
	copilotSDKTypeScriptProject = newCopilotSDKNPMProject("typescript", setup.CopilotSDKTypeScriptManifest, setup.CopilotSDKTypeScriptLock)
)

func newCopilotSDKNPMProject(variant, manifest, lock string) *copilotSDKNPMProject {
	digest := sha256.Sum256([]byte(manifest + "\x00" + lock))
	return &copilotSDKNPMProject{variant: variant, digest: hex.EncodeToString(digest[:])}
}

func (project *copilotSDKNPMProject) installCommand() string {
	command := copilotSDKNodeInstallCommand + " " + project.variant + " " + project.digest
	if project.version != "" {
		command += " " + project.version
	}
	return command
}
