package workflow

import (
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var artifactRetentionLog = logger.New("workflow:artifact_retention")

func workflowDataWithArtifactRetention(data *WorkflowData, config *RepoConfig) *WorkflowData {
	if data.SafeOutputs == nil || data.SafeOutputs.UploadArtifact == nil {
		return data
	}
	renderData := *data
	safeOutputs := *data.SafeOutputs
	upload := *safeOutputs.UploadArtifact
	fallback := "30"
	if upload.RetentionDays != nil {
		fallback = *upload.RetentionDays
	}
	upload.RetentionDays = new(artifactRetentionDays(config, fallback))
	safeOutputs.UploadArtifact = &upload
	renderData.SafeOutputs = &safeOutputs
	return &renderData
}

func resolvedArtifactRetentionConfigWithPins(config *RepoConfig, data *WorkflowData, pins actionPinServices) (*RepoConfig, error) {
	if config == nil || len(config.ActionPins) == 0 {
		return config, nil
	}
	artifactRetentionLog.Print("Resolving upload-artifact action pins for retention mapping")
	resolved := *config
	resolved.ActionPins = maps.Clone(config.ActionPins)
	for source := range config.ActionPins {
		if !strings.EqualFold(extractActionRepo(source), "actions/upload-artifact") {
			continue
		}
		pin, err := actionpins.ResolveActionPin(extractActionRepo(source), extractActionVersion(source), pins.pinContext(data))
		if err != nil {
			return nil, fmt.Errorf("cannot resolve artifact retention action mapping for %s: %w", source, err)
		}
		if pin != "" {
			ref, _, _ := strings.Cut(pin, " #")
			artifactRetentionLog.Printf("Resolved upload-artifact mirror pin: source=%s ref=%s", source, ref)
			resolved.ActionPins[source] = ref
		}
	}
	return &resolved, nil
}

func applyArtifactRetention(content string, config *RepoConfig, fixedRetentionSteps ...string) (string, error) {
	step := enclaveDiagnosticsUploadStep()
	fields, err := actions.LowerStep(step, "", &actions.Workflow{})
	if err != nil {
		return "", err
	}
	upload, err := actions.RenderStep(step, fields)
	if err != nil {
		return "", err
	}
	return workflowyaml.ApplyArtifactRetention(content, config, append([]string{upload}, fixedRetentionSteps...)...)
}

func artifactRetentionDays(config *RepoConfig, fallback string) string {
	return workflowyaml.ArtifactRetentionDays(config, fallback)
}
