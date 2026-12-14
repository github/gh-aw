package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
)

const (
	structuralDiffsJobName      = string(constants.StructuralDiffsJobName)
	structuralDiffsArtifactName = "structural-diffs"
	structuralSnapshotsArtifact = "structural-diff-snapshots"
	structuralSnapshotsPath     = constants.GhAwRootDir + "/structural-diff-input/snapshots.json"
)

func structuralDiffLanguages(data *WorkflowData) (string, error) {
	type language struct {
		Extension  string   `json:"extension"`
		LanguageID string   `json:"languageId"`
		Command    string   `json:"command"`
		Args       []string `json:"args"`
	}
	var languages []language
	servers := data.effectiveTools().LSP.AnalysisServers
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

func (c *Compiler) generateStructuralSnapshotStep(yaml *strings.Builder, data *WorkflowData, phase string) error {
	if !data.effectiveTools().LSP.StructuralDiffs || data.Slices.WorkflowPolicy.UseSamples {
		return nil
	}
	languages, err := structuralDiffLanguages(data)
	if err != nil {
		return err
	}
	filterArgument := ""
	var filtersJSON []byte
	if filters := data.effectiveTools().LSP.StructuralDiffFiles; filters != nil && (len(filters.Includes) > 0 || len(filters.Excludes) > 0) {
		filtersJSON, err = json.Marshal(LSPStructuralDiffConfig{Includes: filters.Includes, Excludes: filters.Excludes})
		if err != nil {
			return fmt.Errorf("encode structural diff file filters: %w", err)
		}
		filterArgument = " filters: JSON.parse(process.env.GH_AW_LSP_DIFF_FILES),"
	}
	yaml.WriteString("      - name: Capture structural diff snapshots (" + phase + ")\n")
	if phase == "after" {
		yaml.WriteString("        id: capture_structural_snapshots\n")
		yaml.WriteString("        if: always() && !cancelled()\n")
	}
	yaml.WriteString("        continue-on-error: true\n")
	yaml.WriteString("        timeout-minutes: 1\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString(formatYAMLEnv("          ", "GH_AW_LSP_LANGUAGES", languages))
	if len(filtersJSON) > 0 {
		yaml.WriteString(formatYAMLEnv("          ", "GH_AW_LSP_DIFF_FILES", string(filtersJSON)))
	}
	currentPath := normalizeCurrentCheckoutPatchPath(NewCheckoutManager(data.Slices.Checkout.Entries).GetCurrentCheckoutPath())
	yaml.WriteString(formatYAMLEnv("          ", "GH_AW_LSP_CHECKOUT", currentPath))
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { join } = require('node:path');\n")
	yaml.WriteString("            const { capture } = require('" + SetupActionDestination + "/lsp_snapshot_capture.cjs');\n")
	yaml.WriteString("            capture({ phase: '" + phase + "', languages: JSON.parse(process.env.GH_AW_LSP_LANGUAGES)," + filterArgument + " workspace: join(process.env.GITHUB_WORKSPACE, process.env.GH_AW_LSP_CHECKOUT), runnerTemp: process.env.RUNNER_TEMP }, { warn: core.warning, info: core.info });\n")
	return nil
}

func (c *Compiler) generateStructuralSnapshotUpload(yaml *strings.Builder, data *WorkflowData) {
	if !data.effectiveTools().LSP.StructuralDiffs || data.Slices.WorkflowPolicy.UseSamples {
		return
	}
	c.stepOrderTracker.RecordArtifactUpload("Upload structural diff snapshots", []string{structuralSnapshotsPath})
	yaml.WriteString(c.structuralSnapshotUploadStep(data))
}

func (c *Compiler) structuralSnapshotUploadStep(data *WorkflowData) string {
	if !data.effectiveTools().LSP.StructuralDiffs || data.Slices.WorkflowPolicy.UseSamples {
		return ""
	}
	var yaml strings.Builder
	yaml.WriteString("      - name: Upload structural diff snapshots\n")
	yaml.WriteString("        id: upload_structural_snapshots\n")
	yaml.WriteString("        if: always() && !cancelled() && steps.capture_structural_snapshots.outcome == 'success' && " + secretRedactionSuccessCondition(data) + "\n")
	yaml.WriteString("        continue-on-error: true\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/upload-artifact") + "\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          name: " + artifactPrefixExprForDownstreamJob(data) + structuralSnapshotsArtifact + "\n")
	yaml.WriteString("          path: " + structuralSnapshotsPath + "\n")
	yaml.WriteString("          if-no-files-found: error\n")
	yaml.WriteString("          retention-days: 1\n")
	return yaml.String()
}

func (data *WorkflowData) structuralDiffCrossRunFingerprints() bool {
	files := data.effectiveTools().LSP.StructuralDiffFiles
	return files != nil && files.CrossRunFingerprints
}

func (c *Compiler) addStructuralDiffJob(data *WorkflowData) error {
	if !data.effectiveTools().LSP.StructuralDiffs {
		return nil
	}
	if data.activationJobOmitted || data.SafeOutputs == nil || isWorkQueueParticipant(data) {
		return errors.New("structural diff capture requires a workflow with activation and unified-session publication")
	}
	languages, err := structuralDiffLanguages(data)
	if err != nil {
		return err
	}
	prefix := artifactPrefixExprForDownstreamJob(data)
	setupRef := c.resolveActionReference("./actions/setup", data)
	steps := c.generateCheckoutActionsFolder(data)
	steps = append(steps, c.generateSetupStepForJob(structuralDiffsJobName, &WorkflowData{Name: data.Name, ParsedFrontmatter: &FrontmatterConfig{}}, setupRef, SetupActionDestination, false, "", "", "")...)
	for _, step := range buildLSPAnalysisSetupSteps(data) {
		for i, line := range step {
			steps = append(steps, line+"\n")
			if i == 0 {
				steps = append(steps,
					"        if: needs.agent.outputs.structural_snapshots == 'true'\n",
					"        continue-on-error: true\n",
				)
			}
		}
	}
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: prefix + structuralSnapshotsArtifact,
		DownloadPath: "${{ runner.temp }}/gh-aw-lsp-input",
		StepName:     "Download structural diff snapshots",
		IfCondition:  "needs.agent.outputs.structural_snapshots == 'true'",
	}, c.getActionPin)...)
	crossRunFlag := ""
	if data.structuralDiffCrossRunFingerprints() {
		crossRunFlag = " --cross-run-fingerprints"
	}
	steps = append(steps,
		"      - name: Analyze structural changes offline\n",
		"        timeout-minutes: 3\n",
		"        shell: bash --noprofile --norc -eo pipefail {0}\n",
		"        env:\n",
		"          BASH_ENV: ''\n",
		formatYAMLEnv("          ", "GH_AW_LSP_LANGUAGES", languages),
		formatYAMLEnv("          ", "GH_AW_LSP_IMAGE", data.isolatedLSPImage()),
		"        run: |\n",
		"          go_root=''\n",
		"          if [[ -n \"${GOROOT:-}\" && -x \"$GOROOT/bin/go\" ]]; then\n",
		"            go_root=\"$GOROOT\"\n",
		"          fi\n",
		"          env -i PATH=/usr/bin:/bin RUNNER_TEMP=\"$RUNNER_TEMP\" GH_AW_LSP_LANGUAGES=\"$GH_AW_LSP_LANGUAGES\" \\\n",
		"            GH_AW_LSP_IMAGE=\"$GH_AW_LSP_IMAGE\" GH_AW_LSP_GO_ROOT=\"$go_root\" \\\n",
		"            \"$(command -v node)\" \""+SetupActionDestinationShell+"/lsp_structural_analysis.cjs\""+crossRunFlag+"\n",
		"      - name: Upload structural diff evidence\n",
		"        id: upload_structural_evidence\n",
		"        uses: "+c.getActionPin("actions/upload-artifact")+"\n",
		"        with:\n",
		"          name: "+prefix+structuralDiffsArtifactName+"\n",
		"          path: ${{ runner.temp }}/gh-aw-lsp-result/structural-diffs.json\n",
		"          if-no-files-found: error\n",
	)
	env := make(map[string]string)
	// Workflow-wide variables may contain secrets or alter shell/tool startup.
	for name := range parseEnvYAMLSection(data.Env) {
		env[name] = "''"
	}
	env["PATH"] = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	return c.jobManager.AddJob(&Job{
		Name:            structuralDiffsJobName,
		RunsOn:          "runs-on: ubuntu-24.04",
		Needs:           []string{string(constants.ActivationJobName), string(constants.AgentJobName)},
		If:              "always() && !cancelled() && needs.agent.result != 'skipped' && needs.agent.result != 'cancelled'",
		Permissions:     NewPermissionsContentsRead(),
		Env:             env,
		Outputs:         map[string]string{"produced": "${{ steps.upload_structural_evidence.outcome == 'success' }}"},
		TimeoutMinutes:  10,
		ContinueOnError: new(true),
		Steps:           steps,
	})
}
