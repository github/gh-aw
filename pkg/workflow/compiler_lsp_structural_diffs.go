package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/lsp"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/workflow/permissions"
)

const (
	structuralDiffsJobName      = string(constants.StructuralDiffsJobName)
	structuralDiffsArtifactName = "structural-diffs"
	structuralSnapshotsArtifact = "structural-diff-snapshots"
	structuralSnapshotsPath     = constants.GhAwRootDir + "/structural-diff-input/snapshots.json"
)

func structuralDiffLanguages(settings lsp.Resolved) (string, error) {
	type language struct {
		Extension  string   `json:"extension"`
		LanguageID string   `json:"languageId"`
		Command    string   `json:"command"`
		Args       []string `json:"args"`
	}
	var languages []language
	servers := settings.AnalysisServers
	for _, serverID := range sliceutil.SortedKeys(servers) {
		server := servers[serverID]
		for _, extension := range sliceutil.SortedKeys(server.FileExtensions) {
			args := server.Args
			if args == nil {
				args = []string{}
			}
			languages = append(languages, language{extension, server.FileExtensions[extension], server.Command, args})
		}
	}
	if languages == nil {
		languages = []language{}
	}
	encoded, err := json.Marshal(languages)
	if err != nil {
		return "", fmt.Errorf("encode structural diff languages: %w", err)
	}
	return string(encoded), nil
}

func (c *compilation) generateStructuralSnapshotStep(result *agentResult, yaml *strings.Builder, data *WorkflowData, phase string) error {
	if !data.EffectiveTools().LSP.StructuralDiffs || c.settings.effectiveUseSamples(data) {
		return nil
	}
	languages, err := structuralDiffLanguages(data.EffectiveTools().LSP)
	if err != nil {
		return err
	}
	filterArgument := ""
	var filtersJSON []byte
	if filters := data.EffectiveTools().LSP.StructuralDiffFiles; filters != nil && (len(filters.Includes) > 0 || len(filters.Excludes) > 0) {
		filtersJSON, err = json.Marshal(LSPStructuralDiffConfig{Includes: filters.Includes, Excludes: filters.Excludes})
		if err != nil {
			return fmt.Errorf("encode structural diff file filters: %w", err)
		}
		filterArgument = " filters: JSON.parse(process.env.GH_AW_LSP_DIFF_FILES),"
	}
	step := runnerTempScriptStep(c.getActionPin("actions/github-script"),
		"const { join } = require('node:path');\n"+
			"const { capture } = require('"+SetupActionDestination+"/lsp_snapshot_capture.cjs');\n"+
			"capture({ phase: '"+phase+"', languages: JSON.parse(process.env.GH_AW_LSP_LANGUAGES),"+filterArgument+" workspace: join(process.env.GITHUB_WORKSPACE, process.env.GH_AW_LSP_CHECKOUT), runnerTemp: process.env.RUNNER_TEMP }, { warn: core.warning, info: core.info });\n")
	step.Name = "Capture structural diff snapshots (" + phase + ")"
	if phase == "after" {
		step.ID = "capture_structural_snapshots"
		step.If = actions.Context("always() && !cancelled()")
	}
	step.ContinueOnError = actions.Boolean(true)
	step.TimeoutMinutes = 1
	step.SetEnv("GH_AW_LSP_LANGUAGES", actions.Literal(languages))
	if len(filtersJSON) > 0 {
		step.SetEnv("GH_AW_LSP_DIFF_FILES", actions.Literal(filtersJSON))
	}
	step.SetEnv("GH_AW_LSP_CHECKOUT", actions.Literal(normalizeCurrentCheckoutPatchPath(data.Checkout.Merge().Workspace().CurrentPath)))
	result.insert(yaml, "structural-snapshot-"+phase, step)
	return nil
}

func (c *compilation) structuralSnapshotUploadStep(data *WorkflowData) actions.Step {
	if !data.EffectiveTools().LSP.StructuralDiffs || c.settings.effectiveUseSamples(data) {
		return nil
	}
	step := actions.ActionStep{Uses: c.getActionPin("actions/upload-artifact"), FixedRetention: true}
	step.Name = "Upload structural diff snapshots"
	step.ID = "upload_structural_snapshots"
	step.If = actions.Context("always() && !cancelled() && steps.capture_structural_snapshots.outcome == 'success' && " + secretRedactionSuccessCondition(data))
	step.ContinueOnError = actions.Boolean(true)
	step.SetWith("name", actions.Literal(artifactPrefixExprForDownstreamJob(data.Triggers.YAML)+structuralSnapshotsArtifact))
	step.SetWith("path", actions.Literal(structuralSnapshotsPath))
	step.SetWith("if-no-files-found", actions.Literal("error"))
	step.SetWith("retention-days", actions.Number(1))
	return step
}

func (c *compilation) addStructuralDiffJob(jobs *JobManager, data *WorkflowData, hasActivation bool) error {
	if !data.EffectiveTools().LSP.StructuralDiffs {
		return nil
	}
	if !hasActivation || data.SafeOutputs == nil || isWorkQueueParticipant(data) {
		return errors.New("structural diff capture requires a workflow with activation and unified-session publication")
	}
	languages, err := structuralDiffLanguages(data.EffectiveTools().LSP)
	if err != nil {
		return err
	}
	setup := c.identitySetup(c.setupSource(data), data.DisplayName, "", nil)
	job, err := buildStructuralDiffJob(c.references().generated, setup, data, languages, c.workflowEnvForJobs(data.Env).names)
	if err != nil {
		return err
	}
	return jobs.AddJob(job)
}

func buildStructuralDiffJob(refs actionrefs.References, setup setupResult, data *WorkflowData, languages string, envNames []string) (*Job, error) {
	prefix := artifactPrefixExprForDownstreamJob(data.Triggers.YAML)
	steps := setup.generatedSteps()
	runtimes, installers := buildLSPAnalysisSetupSteps(data.EffectiveTools().LSP)
	const gate = "needs.agent.outputs.structural_snapshots == 'true'"
	for _, runtime := range runtimes {
		switch step := runtime.typed.(type) {
		case actions.ActionStep:
			step.If = actions.Context(gate)
			step.ContinueOnError = actions.Boolean(true)
			steps = append(steps, step)
		case actions.RunStep:
			step.If = actions.Context(gate)
			step.ContinueOnError = actions.Boolean(true)
			steps = append(steps, step)
		default:
			return nil, fmt.Errorf("unsupported structural diff runtime step %T", runtime.typed)
		}
	}
	for _, step := range installers {
		step.If = actions.Context(gate)
		step.ContinueOnError = actions.Boolean(true)
		steps = append(steps, step)
	}
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: prefix + structuralSnapshotsArtifact,
		DownloadPath: "${{ runner.temp }}/gh-aw-lsp-input",
		StepName:     "Download structural diff snapshots",
		IfCondition:  gate,
	}, refs.StrictPin)...)
	crossRunFlag := ""
	if data.StructuralDiffCrossRunFingerprints() {
		crossRunFlag = " --cross-run-fingerprints"
	}
	analysis := actions.RunStep{Shell: "bash --noprofile --norc -eo pipefail {0}"}
	analysis.Name = "Analyze structural changes offline"
	analysis.TimeoutMinutes = 3
	analysis.SetEnv("BASH_ENV", actions.Literal(""))
	analysis.SetEnv("GH_AW_LSP_LANGUAGES", actions.Literal(languages))
	analysis.SetEnv("GH_AW_LSP_IMAGE", actions.Literal(workflowLSPImage(data)))
	analysis.Run = `go_root=''
if [[ -n "${GOROOT:-}" && -x "$GOROOT/bin/go" ]]; then
  go_root="$GOROOT"
fi
env -i PATH=/usr/bin:/bin RUNNER_TEMP="$RUNNER_TEMP" GH_AW_LSP_LANGUAGES="$GH_AW_LSP_LANGUAGES" \
  GH_AW_LSP_IMAGE="$GH_AW_LSP_IMAGE" GH_AW_LSP_GO_ROOT="$go_root" \
  "$(command -v node)" "` + SetupActionDestinationShell + `/lsp_structural_analysis.cjs"` + crossRunFlag + "\n"
	upload := actions.ActionStep{Uses: refs.StrictPin("actions/upload-artifact")}
	upload.Name = "Upload structural diff evidence"
	upload.ID = "upload_structural_evidence"
	upload.SetWith("name", actions.Literal(prefix+structuralDiffsArtifactName))
	upload.SetWith("path", actions.Literal("${{ runner.temp }}/gh-aw-lsp-result/structural-diffs.json"))
	upload.SetWith("if-no-files-found", actions.Literal("error"))
	env := make(map[string]string)
	// Workflow-wide variables may contain secrets or alter shell/tool startup.
	for _, name := range envNames {
		env[name] = "''"
	}
	env["PATH"] = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	return &Job{
		Name:            structuralDiffsJobName,
		RunsOn:          "ubuntu-24.04",
		Needs:           []string{string(constants.ActivationJobName), string(constants.AgentJobName)},
		If:              "always() && !cancelled() && needs.agent.result != 'skipped' && needs.agent.result != 'cancelled'",
		Permissions:     permissions.NewContentsRead(),
		Env:             env,
		Outputs:         map[string]string{"produced": "${{ steps.upload_structural_evidence.outcome == 'success' }}"},
		TimeoutMinutes:  10,
		ContinueOnError: new(true),
		steps:           generatedSteps(append(steps, analysis, upload)),
		setup:           setup.requirements,
	}, nil
}
