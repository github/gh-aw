package model

import (
	"github.com/github/gh-aw/pkg/types"
)

// InputDefinition defines an input parameter for workflows, safe-jobs, and imported workflows.
// This is a unified type that consolidates the common input schema used across:
// - workflow_dispatch inputs (GitHub Actions native)
// - safe-jobs inputs (safe-outputs.jobs.[name].inputs)
// - imported workflow inputs (imports with inputs parameter)
//
// The structure follows the workflow_dispatch input schema from GitHub Actions:
// https://docs.github.com/en/actions/using-workflows/workflow-syntax-for-github-actions#onworkflow_dispatchinputs
type InputDefinition = types.InputDefinition

// SafeJobConfig defines a safe job configuration with GitHub Actions job properties
type SafeJobConfig struct {
	Authorization *SafeOutputAuthorization `yaml:"authorization,omitempty"`
	Staged        *TemplatableBool         `yaml:"staged,omitempty"`
	// Standard GitHub Actions job properties
	Name           string            `yaml:"name,omitempty"`
	Description    string            `yaml:"description,omitempty"`
	RunsOn         string            `yaml:"runs-on,omitempty"`
	If             string            `yaml:"if,omitempty"`
	Needs          []string          `yaml:"needs,omitempty"`
	Steps          []any             `yaml:"steps,omitempty"`
	Env            map[string]string `yaml:"env,omitempty"`
	Outputs        map[string]string `yaml:"outputs,omitempty"`
	Permissions    map[string]string `yaml:"permissions,omitempty"`
	RawPermissions any               `yaml:"-"`

	// Additional safe-job specific properties
	Inputs      map[string]*InputDefinition `yaml:"inputs,omitempty"`
	GitHubToken string                      `yaml:"github-token,omitempty"`
	GitHubApp   *GitHubAppConfig            `yaml:"github-app,omitempty" json:"github-app,omitempty"`
	Output      string                      `yaml:"output,omitempty"`
	Max         int                         `yaml:"max,omitempty"` // Maximum number of times this output type may be emitted per run (default: 1)
	// Artifacts declares additional agent-job filesystem paths (files, directories, or globs
	// rooted under /tmp/gh-aw/) that this job's steps depend on. The compiler persists these
	// paths in the unified "agent" artifact upload so the job can read them after the agent
	// job completes. Without declaring a path here, any file the agent writes outside the
	// compiler's built-in known paths is silently dropped and never reaches this job.
	Artifacts      []string `yaml:"artifacts,omitempty"`
	RunsOnError    error    `json:"-" yaml:"-"`
	ArtifactsError error    `json:"-" yaml:"-"`
}
