package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var artifactsLog = logger.New("workflow:artifacts")

// ArtifactDownloadConfig holds configuration for building artifact download steps
type ArtifactDownloadConfig struct {
	ArtifactName     string // Name of the artifact to download (e.g., "agent-output", "prompt")
	FallbackArtifact string // Optional secondary artifact name; when set, both artifacts are matched and merged
	ArtifactFilename string // Filename inside the artifact directory (e.g., "agent_output.json", "prompt.txt")
	DownloadPath     string // Path where artifact will be downloaded (e.g., "/tmp/gh-aw/safeoutputs/")
	SetupEnvStep     bool   // Whether to add environment variable setup step
	EnvVarName       string // Environment variable name to set (e.g., "GH_AW_AGENT_OUTPUT")
	StepName         string // Optional custom step name (defaults to "Download {artifact} artifact")
	IfCondition      string // Optional conditional expression for the step (e.g., "needs.agent.outputs.has_patch == 'true'")
	StepID           string // Optional step ID; when set, the env-setup step is gated on this step's success
	ContinueOnError  *bool  // Optional; nil uses the default (emit continue-on-error: true). True emits true; false omits the key.
}

// buildArtifactDownloadSteps creates steps to download a GitHub Actions artifact.
// pinAction is used to resolve the download-artifact action reference; callers inside
// a Compiler method should pass c.getActionPin to honour the per-compilation GHES compat flag.
func buildArtifactDownloadSteps(config ArtifactDownloadConfig, pinAction func(string) string) []actions.Step {
	return buildArtifactDownloadStepsWithEnv(config, pinAction, actions.StepOptions{})
}

func buildArtifactDownloadStepsWithEnv(config ArtifactDownloadConfig, pinAction func(string) string, env actions.StepOptions) []actions.Step {
	artifactsLog.Printf("Building artifact download steps: artifact=%s, path=%s, setupEnv=%v",
		config.ArtifactName, config.DownloadPath, config.SetupEnvStep)

	step := actions.ActionStep{StepOptions: env, Uses: pinAction("actions/download-artifact")}
	step.Name = config.StepName
	if step.Name == "" {
		step.Name = fmt.Sprintf("Download %s artifact", config.ArtifactName)
	}
	step.ID = actions.StepID(config.StepID)
	if config.IfCondition != "" {
		step.If = actions.Context(config.IfCondition)
	}
	if config.ContinueOnError == nil || *config.ContinueOnError {
		step.ContinueOnError = actions.Boolean(true)
	}
	if config.FallbackArtifact != "" && downloadArtifactSupportsPattern(step.Uses) {
		// The primary artifact may be missing when its best-effort upload failed.
		step.SetWith("pattern", actions.Literal("{"+config.ArtifactName+","+config.FallbackArtifact+"}"))
		step.SetWith("merge-multiple", actions.Boolean(true))
	} else {
		step.SetWith("name", actions.Literal(config.ArtifactName))
	}
	step.SetWith("path", actions.Literal(config.DownloadPath))
	if !config.SetupEnvStep {
		return []actions.Step{step}
	}

	// Single and merged downloads both extract directly into the download path.
	setup := actions.RunStep{Run: fmt.Sprintf(`mkdir -p %[1]s
find "%[1]s" -type f -print
if [ -f "%[2]s" ]; then
  echo "%[3]s=%[2]s" >> "$GITHUB_OUTPUT"
fi
`, config.DownloadPath, config.DownloadPath+config.ArtifactFilename, config.EnvVarName)}
	setup.Name = "Setup agent output environment variable"
	setup.ID = "setup-agent-output-env"
	if config.StepID != "" {
		setup.If = actions.Context("steps." + config.StepID + ".outcome == 'success'")
	}
	return []actions.Step{step, setup}
}

func downloadArtifactSupportsPattern(actionRef string) bool {
	version := extractActionVersion(actionRef)
	return !strings.HasPrefix(version, "v3") && !strings.Contains(version, "# v3.")
}

func mergedArtifactDownload(name, artifact, dir, ref string) actions.ActionStep {
	step := actions.ActionStep{Uses: ref}
	step.Name = name
	step.ContinueOnError = actions.Boolean(true)
	if downloadArtifactSupportsPattern(ref) {
		step.SetWith("pattern", actions.Literal(artifact))
		step.SetWith("merge-multiple", actions.Boolean(true))
	} else {
		step.SetWith("name", actions.Literal(artifact))
	}
	step.SetWith("path", actions.Literal(dir))
	return step
}
