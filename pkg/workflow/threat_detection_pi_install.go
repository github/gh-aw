package workflow

import (
	"crypto/sha256"
	"fmt"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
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

func lockedPiDetectorInstallStep(detector *EngineRun) GitHubActionStep {
	return GitHubActionStep{
		"      - name: Install locked Pi detector SDK",
		"        id: " + detectionPiInstallStepID,
		"        shell: bash",
		"        env:",
		fmt.Sprintf("          NPM_CONFIG_MIN_RELEASE_AGE: '%d'", resolveEngineCooldownDays(detector)),
		"        run: |",
		fmt.Sprintf(`          bash "%s/install_pi_detection.sh" %x %x`,
			SetupActionDestinationShell, sha256.Sum256(setup.PiDetectionManifest), sha256.Sum256(setup.PiDetectionLock)),
	}
}
