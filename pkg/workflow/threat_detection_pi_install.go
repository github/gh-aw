package workflow

import (
	"crypto/sha256"
	"fmt"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

const (
	piDetectionProjectDir    = constants.GhAwRootDirShell + "/engine-cli/pi-detection"
	detectionPiInstallStepID = "detection_pi_install"
)

func usesLockedPiDetector(source *WorkflowData, detector *EngineRun) bool {
	if source == nil || detector == nil {
		return false
	}
	config := detector.EngineConfig()
	authoredConfig := resolveExternalDetectorEngineConfig(source, string(constants.PiEngine))
	return config != nil && config.ID == string(constants.PiEngine) && authoredConfig != nil &&
		config.Command == "" && authoredConfig.Command == "" && len(authoredConfig.Extensions) == 0 &&
		(config.Version == "" || config.Version == string(constants.DefaultPiVersion))
}

func lockedPiDetectorInstallStep(detector *EngineRun) actions.RunStep {
	return actions.RunStep{
		StepOptions: actions.StepOptions{
			ID:   actions.StepID(detectionPiInstallStepID),
			Name: "Install locked Pi detector SDK",
		},
		Shell: "bash",
		Run: fmt.Sprintf(`NPM_CONFIG_MIN_RELEASE_AGE='%d' bash "%s/install_pi_detection.sh" %x %x`,
			resolveEngineCooldownDays(detector),
			SetupActionDestinationShell, sha256.Sum256(setup.PiDetectionManifest), sha256.Sum256(setup.PiDetectionLock)),
	}
}
