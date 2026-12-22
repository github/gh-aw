package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var repoConfigLog = logger.New("workflow:repo_config")

const RepoConfigFileName = repoconfig.RepoConfigFileName
const DefaultActionFailureIssueExpiresHours = repoconfig.DefaultActionFailureIssueExpiresHours

type RepoConfig = repoconfig.RepoConfig
type MaintenanceConfig = repoconfig.MaintenanceConfig
type MaintenanceCompileConfig = repoconfig.MaintenanceCompileConfig
type RepoProtectedFilesConfig = repoconfig.RepoProtectedFilesConfig
type ContainerPinTarget = repoconfig.ContainerPinTarget
type RunsOnValue = repoconfig.RunsOnValue

// LoadRepoConfig validates repository settings without enforcing a running version.
func LoadRepoConfig(gitRoot string) (*RepoConfig, error) { return repoconfig.LoadRepoConfig(gitRoot) }

// LoadCLIRepoConfig also checks the running compiler before executing a command.
func LoadCLIRepoConfig(gitRoot string) (*RepoConfig, error) {
	return repoconfig.LoadForVersion(gitRoot, GetVersion())
}

func issueLabelEnvYAML(r *RepoConfig) string {
	return workflowyaml.IssueLabelEnv(r)
}

func shouldIncludeLockFileLogo(repoConfig *RepoConfig, noLogo ...bool) bool {
	return workflowyaml.IncludeLogo(repoConfig, noLogo...)
}
