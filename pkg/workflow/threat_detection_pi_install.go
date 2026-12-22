package workflow

import (
	"crypto/sha256"
	"fmt"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
)

func usesLockedPiDetector(detector *EngineRun) bool {
	config := detector.EngineConfig()
	return config != nil && config.Command == "" && len(config.Extensions) == 0 &&
		(config.Version == "" || config.Version == string(constants.DefaultPiVersion))
}

func lockedPiDetectorInstallStep(detector *EngineRun) GitHubActionStep {
	return GitHubActionStep{
		"      - name: Install locked Pi detector SDK",
		"        shell: bash",
		"        env:",
		fmt.Sprintf("          NPM_CONFIG_MIN_RELEASE_AGE: '%d'", resolveEngineCooldownDays(detector)),
		"        run: |",
		fmt.Sprintf(`          bash "%s/install_pi_detection.sh" %x %x`,
			SetupActionDestinationShell, sha256.Sum256(setup.PiDetectionManifest), sha256.Sum256(setup.PiDetectionLock)),
	}
}
