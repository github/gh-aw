package workflow

import "github.com/github/gh-aw/pkg/constants"

// SetupActionDestination is the path where the setup action copies script files
// on the agent runner (e.g. ${{ runner.temp }}/gh-aw/actions).
// Used in YAML `with:` fields that need GitHub Actions expression resolution.
const SetupActionDestination = constants.GhAwRootDir + "/actions"

// SetupActionDestinationShell is the same as SetupActionDestination but uses the
// shell env var form for use inside `run:` blocks.
const SetupActionDestinationShell = constants.GhAwRootDirShell + "/actions"

// SafeOutputsDir is the directory for safe-outputs files on the runner.
// Used in YAML `with:` and `env:` fields that need GitHub Actions expression resolution.
const SafeOutputsDir = constants.GhAwRootDir + "/safeoutputs"

// SafeOutputsDirShell is the same as SafeOutputsDir but uses the shell env var form.
const SafeOutputsDirShell = constants.GhAwRootDirShell + "/safeoutputs"

// GhAwMCPScriptsDir is the directory for MCP scripts files on the runner
const GhAwMCPScriptsDir = constants.GhAwRootDirShell + "/mcp-scripts"

// GhAwBinaryPath is the path to the gh-aw binary on the runner
const GhAwBinaryPath = constants.GhAwRootDirShell + "/gh-aw"

// workQueueCLIMount exposes only the gh-aw binary read-only to the safe-outputs
// MCP server, whose queue client runs it for work-queue RPCs.
const workQueueCLIMount = GhAwBinaryPath + ":" + GhAwBinaryPath + ":ro"

// SafeJobsDownloadDir is the directory for safe job files on the runner
const SafeJobsDownloadDir = constants.GhAwRootDirShell + "/safe-jobs/"

// SafeJobsDownloadDirExpr is SafeJobsDownloadDir in Actions expression form.
// Use in YAML `with:` fields and `env:` values that need GitHub Actions expression resolution.
const SafeJobsDownloadDirExpr = constants.GhAwRootDir + "/safe-jobs/"

// SafeOutputsUploadArtifactsDir is the upload-artifacts staging directory in shell env var form.
// Used as a read-write container mount for safe_outputs upload_artifact configurations.
const SafeOutputsUploadArtifactsDir = SafeOutputsDirShell + "/upload-artifacts"
