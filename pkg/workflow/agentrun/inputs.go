// Package agentrun projects resolved workflows into read-only execution inputs.
package agentrun

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/evals"
)

// DecisionsInput is for standalone evals and the routing judge, not skip-if-decision.
type DecisionsInput struct {
	model                     string
	questions                 []evals.Question
	provider, baseURL, apiKey string
}

func NewDecisions(model string, questions []evals.Question, copilotKey string) DecisionsInput {
	input := DecisionsInput{
		model: model, questions: slices.Clone(questions),
		provider: "github-copilot", baseURL: "https://api.githubcopilot.com/v1", apiKey: copilotKey,
	}
	if strings.HasPrefix(model, "openai/") || strings.HasPrefix(model, "codex/") {
		input.provider = "openai"
		input.baseURL = "https://api.openai.com/v1"
		input.apiKey = "${{ secrets.CODEX_API_KEY || secrets.OPENAI_API_KEY }}"
	}
	return input
}

func (d DecisionsInput) Model() string               { return d.model }
func (d DecisionsInput) Questions() []evals.Question { return slices.Clone(d.questions) }
func (d DecisionsInput) Provider() string            { return d.provider }
func (d DecisionsInput) BaseURL() string             { return d.baseURL }
func (d DecisionsInput) APIKey() string              { return d.apiKey }

// GraderJobInput excludes workflow authentication, environment and telemetry.
type GraderJobInput struct {
	workflowName, actionTag, setupRef, artifactPrefix, manifestJSON string
}

func NewGraderJob(workflowName, actionTag, setupRef, artifactPrefix, manifestJSON string) *GraderJobInput {
	return &GraderJobInput{workflowName, actionTag, setupRef, artifactPrefix, manifestJSON}
}

func (g *GraderJobInput) WorkflowName() string   { return g.workflowName }
func (g *GraderJobInput) ActionTag() string      { return g.actionTag }
func (g *GraderJobInput) SetupRef() string       { return g.setupRef }
func (g *GraderJobInput) ArtifactPrefix() string { return g.artifactPrefix }
func (g *GraderJobInput) ManifestJSON() string   { return g.manifestJSON }
