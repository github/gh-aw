package workflowyaml

import (
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

func IssueLabelEnv(r *repoconfig.RepoConfig) string {
	if r == nil || r.IssueLabel == "" {
		return ""
	}
	return fmt.Sprintf("\nenv:\n  GH_AW_ISSUE_LABEL: %q\n", r.IssueLabel)
}
func IncludeLogo(repoConfig *repoconfig.RepoConfig, noLogo ...bool) bool {
	for _, omitLogo := range noLogo {
		if omitLogo {
			return false
		}
	}
	return repoConfig.IsLockFileLogoEnabled()
}
func FormatRunsOn(runsOn repoconfig.RunsOnValue, defaultRunsOn string) string {
	if len(runsOn) == 0 {
		return defaultRunsOn
	}
	if len(runsOn) == 1 {
		if runsOn[0] == "" {
			return defaultRunsOn
		}
		return runsOn[0]
	}
	// Multiple labels: use json.Marshal to produce a properly-escaped YAML
	// flow sequence.  A JSON array is valid YAML flow sequence notation.
	encoded, err := json.Marshal([]string(runsOn))
	if err != nil {
		// []string marshalling never fails; fall back to the default just in case.
		return defaultRunsOn
	}
	return string(encoded)
}
