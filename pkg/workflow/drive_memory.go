package workflow

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

const updateDriveMemoryJobName = string(constants.UpdateDriveMemoryJobName)

// Authored actions need their own permissions and never request a generated grant.
type driveAccessByJob map[string]PermissionLevel

func (access driveAccessByJob) check(name string, step map[string]any) {
	uses, _ := step["uses"].(string)
	inputs, _ := step["with"].(map[string]any)
	write := fmt.Sprint(inputs["write"])
	access.checkAction(name, uses, strings.EqualFold(write, "true") || conditions.HasExpressionMarker(write))
}

func (access driveAccessByJob) checkAction(name, uses string, writable bool) {
	action, _, _ := strings.Cut(uses, "@")
	switch strings.ToLower(action) {
	case "actions/gh-drives-preview/commit":
		access[name] = PermissionWrite
	case "actions/gh-drives-preview/checkout":
		if access[name] == "" {
			access[name] = PermissionRead
		}
		if writable {
			access[name] = PermissionWrite
		}
	}
}

func (access driveAccessByJob) checkSteps(name string, steps []any) {
	for _, raw := range steps {
		step, _ := raw.(map[string]any)
		for child := range (aw.ExecutionStep{Fields: step}).WithParallel() {
			access.check(name, child.Fields)
		}
	}
}

func authoredDriveAccess(steps []aw.ExecutionStep, activation []map[string]any, jobs map[string]any, outputs *SafeOutputsConfig, queued bool) driveAccessByJob {
	access := driveAccessByJob{}
	for _, step := range steps {
		access.check(string(constants.AgentJobName), step.Fields)
	}
	for _, step := range activation {
		access.check(string(constants.PreActivationJobName), step)
	}
	for name, raw := range jobs {
		if name == "agent" {
			continue
		}
		config, _ := raw.(map[string]any)
		for _, field := range []string{"setup-steps", "pre-steps", "steps"} {
			steps, _ := config[field].([]any)
			access.checkSteps(normalizeBuiltinJobAlias(name), steps)
		}
	}
	if outputs != nil {
		target := func(name string) string {
			if queued {
				return workQueuePreparedJobName(stringutil.NormalizeSafeOutputIdentifier(name))
			}
			return string(constants.SafeOutputsJobName)
		}
		access.checkSteps(target("raw_steps"), outputs.Steps)
		for name, action := range outputs.Actions {
			ref := action.ResolvedRef
			if ref == "" {
				ref = action.Uses
			}
			input, writable := action.Inputs["write"]
			access.checkAction(target(name), ref, writable && !isGitHubExpressionDefault(input))
		}
		for name, job := range outputs.Jobs {
			access.checkSteps(stringutil.NormalizeSafeOutputIdentifier(name), job.Steps)
		}
		if detection := outputs.ThreatDetection; detection != nil {
			access.checkSteps(string(constants.DetectionJobName), detection.Steps)
			access.checkSteps(string(constants.DetectionJobName), detection.PostSteps)
		}
	}
	return access
}

func warnAuthoredDrivePermissions(job *Job, needed PermissionLevel, warn func(string)) {
	var missing []string
	if !job.Permissions.HasContentsReadAccess() {
		missing = append(missing, "contents: read")
	}
	if level, _ := job.Permissions.Get(PermissionIdToken); level != PermissionWrite {
		missing = append(missing, "id-token: write")
	}
	if level, _ := job.Permissions.Get(PermissionDrives); level != PermissionWrite && level != needed {
		missing = append(missing, "drives: "+string(needed))
	}
	if len(missing) > 0 {
		warn(console.FormatWarningMessageStderr(fmt.Sprintf("Job %q uses a drive action directly. Declare the missing permissions: %s.", job.Name, strings.Join(missing, ", "))))
	}
}

func driveEntries(config *DriveMemoryConfig) []DriveMemoryEntry {
	if config == nil {
		return nil
	}
	return config.Drives
}

type driveSetup struct {
	pin                    func(string) string
	integrity, prefix      string
	detection, restoreOnly bool
}

func driveInputs(drive DriveMemoryEntry, mount, ref string) actions.ActionStep {
	step := actions.ActionStep{Uses: ref}
	step.SetWith("drive-name", actions.Literal(drive.DriveName))
	step.SetWith("path", actions.Literal(mount))
	return step
}

func driveCheckout(drive DriveMemoryEntry, mount, ref string) actions.ActionStep {
	step := driveInputs(drive, mount, ref)
	if drive.DiskSize != "" {
		step.SetWith("disk-size", actions.Literal(drive.DiskSize))
	}
	return step
}

func driveMemorySteps(drives []DriveMemoryEntry, setup driveSetup) []actions.Step {
	var steps []actions.Step
	for i, drive := range drives {
		mount := driveMemoryMountPathFor(drive.ID)
		dir := driveMemoryDirFor(drive.ID)
		checkout := driveCheckout(drive, mount, setup.pin("actions/gh-drives-preview/checkout"))
		if i == 0 {
			checkout.Comment = "Experimental drive memory file share configuration"
		}
		checkout.Name = "Checkout drive-memory file share (" + drive.ID + ")"
		checkout.ID = actions.StepID(fmt.Sprintf("checkout_drive_memory_%d", i))
		if drive.Prefetch {
			checkout.SetWith("prefetch", actions.Boolean(true))
		}
		writable := !setup.restoreOnly && !drive.RestoreOnly
		checkout.SetWith("write", actions.Boolean(writable && !setup.detection))
		steps = append(steps, checkout)
		if setup.detection && writable {
			baseline := driveMemoryBaselinePathFor(drive.ID)
			capture := runnerTempScriptStep(setup.pin("actions/github-script"), driveDigestPrelude+`fs.writeFileSync(process.env.BASELINE_PATH, memoryTreeDigest(process.env.MEMORY_DIR) + '\n', 'utf8');
`)
			capture.Name = "Capture drive-memory baseline (" + drive.ID + ")"
			capture.SetEnv("MEMORY_DIR", actions.Literal("${{ github.workspace }}/"+mount))
			capture.SetEnv("BASELINE_PATH", actions.Literal(baseline))
			upload := actions.ActionStep{Uses: setup.pin("actions/upload-artifact")}
			upload.Name = "Upload drive-memory baseline (" + drive.ID + ")"
			upload.SetWith("name", actions.Literal(setup.prefix+"drive-memory-baseline-"+drive.ID))
			upload.SetWith("path", actions.Literal(baseline))
			upload.SetWith("retention-days", actions.Number(1))
			steps = append(steps, capture, upload)
		}
		link := actions.RunStep{Shell: "bash", Run: fmt.Sprintf(`rm -rf %[1]q
ln -s "$GITHUB_WORKSPACE/%[2]s" %[1]q
if [ -d "$GITHUB_WORKSPACE/.git/info" ] && ! grep -qxF '/%[2]s/' "$GITHUB_WORKSPACE/.git/info/exclude"; then
  printf '%%s\n' '/%[2]s/' >> "$GITHUB_WORKSPACE/.git/info/exclude"
fi
`, dir, mount)}
		link.Name = "Link drive-memory directory (" + drive.ID + ")"
		git := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/setup_cache_memory_git.sh"`}
		git.Name = "Setup drive-memory git repository (" + drive.ID + ")"
		git.SetEnv("GH_AW_CACHE_DIR", actions.Literal(dir))
		git.SetEnv("GH_AW_MIN_INTEGRITY", actions.Literal(setup.integrity))
		if len(drive.AllowedExtensions) > 0 {
			git.SetEnv("GH_AW_ALLOWED_EXTENSIONS", actions.Literal(strings.Join(drive.AllowedExtensions, ":")))
		}
		steps = append(steps, link, git)
	}
	return steps
}

const driveDigestPrelude = `const fs = require('fs');
const { memoryTreeDigest } = require('${{ runner.temp }}/gh-aw/actions/memory_custom_validation.cjs');
`

func driveGitCommits(drives []DriveMemoryEntry) []actions.Step {
	var steps []actions.Step
	for _, drive := range drives {
		if drive.RestoreOnly {
			continue
		}
		step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/commit_cache_memory_git.sh"`}
		step.Name = "Commit drive-memory changes (" + drive.ID + ")"
		step.If = actions.Context("always()")
		step.SetEnv("GH_AW_CACHE_DIR", actions.Literal(driveMemoryDirFor(drive.ID)))
		steps = append(steps, step)
	}
	return steps
}

func driveValidation(drive DriveMemoryEntry, dir, ref string, writeMarker bool) actions.ActionStep {
	call := "validateMemoryStep(core, { kind: 'drive' });"
	if writeMarker {
		call = "validateMemoryStep(core, { kind: 'drive', writeMarker: true });"
	}
	step := runnerTempScriptStep(ref, workflowyaml.GitHubScriptSetupBody(false)+
		"const { validateMemoryStep } = require('${{ runner.temp }}/gh-aw/actions/validate_memory_step.cjs');\n"+call+"\n")
	step.Name = "Validate drive-memory before commit (" + drive.ID + ")"
	if writeMarker {
		step.Name = "Validate drive-memory file types (" + drive.ID + ")"
		step.If = actions.Context("always()")
	}
	step.ID = actions.StepID(driveMemoryValidationStepID(drive.ID))
	extensions, _ := json.Marshal(drive.AllowedExtensions) //nolint:jsonmarshalignoredeerror
	step.SetEnv("MEMORY_DIR", actions.Literal(dir))
	step.SetEnv("MEMORY_ID", actions.Literal(drive.ID))
	step.SetEnv("ALLOWED_EXTENSIONS", actions.Literal(extensions))
	if config := drive.Validation; config != nil {
		if config.Script != "" {
			step.SetEnv("VALIDATION_SCRIPT_B64", actions.Literal(memoryValidationScriptBase64(config)))
			step.SetEnv("VALIDATION_SCRIPT_REQUIRED", actions.Literal("true"))
		}
		if len(config.JSONSchemas) > 0 {
			step.SetEnv("MEMORY_JSON_SCHEMAS_B64", actions.Literal(memoryValidationSchemasBase64(config)))
			step.SetEnv("MEMORY_JSON_SCHEMAS_REQUIRED", actions.Literal("true"))
		}
		step.SetEnv("VALIDATION_TIMEOUT_SECONDS", actions.Literal(strconv.Itoa(memoryValidationTimeoutSeconds(config))))
	}
	return step
}

func driveValidations(drives []DriveMemoryEntry, pin func(string) string) []actions.Step {
	var steps []actions.Step
	for _, drive := range drives {
		if !drive.RestoreOnly && driveHasValidationStep(drive) {
			steps = append(steps, driveValidation(drive, driveMemoryDirFor(drive.ID), pin("actions/github-script"), true))
		}
	}
	return steps
}

type drivePersistence struct {
	pin                        func(string) string
	detection                  bool
	prefix, masking, redaction string
}

func drivePersistenceSteps(drives []DriveMemoryEntry, policy drivePersistence) ([]actions.Step, bool) {
	var steps []actions.Step
	for _, drive := range drives {
		if drive.RestoreOnly {
			continue
		}
		mount := driveMemoryMountPathFor(drive.ID)
		validation := "steps." + driveMemoryValidationStepID(drive.ID) + ".outcome == 'success'"
		if !policy.detection {
			commit := driveCommit(drive, mount, policy.pin("actions/gh-drives-preview/commit"))
			if driveHasValidationStep(drive) {
				commit.If = actions.Context("success() && " + validation)
			}
			steps = append(steps, commit)
			continue
		}
		id := SanitizeWorkflowIDForCacheKey(drive.ID)
		guardID := "validate_recovery_drive_" + id
		root := "${{ github.workspace }}/" + mount
		guard := runnerTempScriptStep(policy.pin("actions/github-script"), `const { main } = require('${{ runner.temp }}/gh-aw/actions/validate_recovery_envelopes.cjs');
main({ core, additionalRoots: JSON.parse(process.env.GH_AW_RECOVERY_ADDITIONAL_ROOTS) });
`)
		guard.Name = "Validate recovery envelopes for drive memory (" + id + ")"
		guard.ID = actions.StepID(guardID)
		guard.If = actions.Context("always() && " + policy.masking)
		for _, key := range objectPackLimitEnvNames {
			guard.SetEnv(key, actions.Literal("${{ vars."+key+" }}"))
		}
		roots, _ := json.Marshal([]string{root}) //nolint:jsonmarshalignoredeerror
		guard.SetEnv("GH_AW_RECOVERY_ADDITIONAL_ROOTS", actions.Literal(roots))
		upload := actions.ActionStep{Uses: policy.pin("actions/upload-artifact")}
		upload.Name = "Upload drive-memory data as artifact (" + drive.ID + ")"
		condition := "always() && " + policy.redaction + " && steps." + guardID + ".outcome == 'success'"
		if driveHasValidationStep(drive) {
			condition += " && " + validation
		}
		upload.If = actions.Context(condition)
		upload.SetWith("name", actions.Literal(policy.prefix+"drive-memory-"+drive.ID))
		upload.SetWith("include-hidden-files", actions.Boolean(true))
		upload.SetWith("path", actions.Literal(root))
		upload.SetWith("retention-days", actions.Number(1))
		steps = append(steps, guard, upload)
	}
	return steps, !policy.detection && len(steps) > 0
}

func driveCommit(drive DriveMemoryEntry, mount, ref string) actions.ActionStep {
	step := driveInputs(drive, mount, ref)
	step.Name = "Commit drive-memory file share (" + drive.ID + ")"
	return step
}

func buildDriveMemoryPromptSection(config *DriveMemoryConfig) *PromptSection {
	if config == nil || len(config.Drives) == 0 {
		return nil
	}
	var content strings.Builder
	content.WriteString("## Experimental Drive Memory\n\n")
	content.WriteString("Persistent GitHub Drive storage is available at:\n")
	for _, drive := range config.Drives {
		fmt.Fprintf(&content, "- **%s**: `%s/`", drive.ID, driveMemoryDirFor(drive.ID))
		if drive.Description != "" {
			fmt.Fprintf(&content, " - %s", drive.Description)
		}
		if drive.RestoreOnly {
			content.WriteString(" (read-only persistence; local changes are not saved)")
		}
		content.WriteByte('\n')
	}
	content.WriteString("\nRead and write memory files only in these folders. Files persist across workflow runs after validation.")
	return &PromptSection{Content: content.String()}
}

func buildUpdateDriveMemoryJob(refs actionrefs.References, setup setupResult, drives []DriveMemoryEntry, prefix string) *Job {
	var steps []actions.Step

	for _, drive := range drives {
		if drive.RestoreOnly {
			continue
		}

		steps = append(steps, buildDriveMemoryUpdateSteps(refs, prefix, drive)...)
	}
	if len(steps) == 0 {
		return nil
	}

	agentSucceeded := BuildEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.AgentJobName)),
		BuildStringLiteral("success"),
	)
	condition := RenderCondition(BuildAnd(BuildAnd(BuildFunctionCall("always"), buildDetectionAcceptedCondition()), agentSucceeded))
	job := &Job{
		Name:    updateDriveMemoryJobName,
		storage: storageRequirements{drive: PermissionWrite},
		RunsOn:  "runs-on: ubuntu-latest",
		If:      condition,
		Needs:   []string{string(constants.AgentJobName), string(constants.DetectionJobName), string(constants.ActivationJobName)},
	}
	job.addSetup(setup)
	job.steps.Append(generatedSteps(steps))
	return job
}

func buildDriveMemoryUpdateSteps(refs actionrefs.References, prefix string, drive DriveMemoryEntry) []actions.Step {
	mount := driveMemoryMountPathFor(drive.ID)
	root := "${{ github.workspace }}/" + mount
	baselineDir := "${{ runner.temp }}/gh-aw/drive-memory-baseline-" + drive.ID
	checkout := driveCheckout(drive, mount, refs.StrictPin("actions/gh-drives-preview/checkout"))
	checkout.Name = "Checkout drive-memory for update (" + drive.ID + ")"
	checkout.ID = actions.StepID(memoryValidationStepID("checkout_drive", drive.ID))
	checkout.SetWith("write", actions.Boolean(true))
	baseline := actions.ActionStep{Uses: refs.StrictPin("actions/download-artifact")}
	baseline.Name = "Download drive-memory baseline (" + drive.ID + ")"
	baseline.SetWith("name", actions.Literal(prefix+"drive-memory-baseline-"+drive.ID))
	baseline.SetWith("path", actions.Literal(baselineDir))
	check := runnerTempScriptStep(refs.StrictPin("actions/github-script"), driveDigestPrelude+`const expected = fs.readFileSync(process.env.BASELINE_PATH, 'utf8').trim();
const actual = memoryTreeDigest(process.env.MEMORY_DIR);
if (actual !== expected) core.setFailed('Drive memory changed during threat detection; refusing to overwrite a newer version');
`)
	check.Name = "Check drive-memory for concurrent updates (" + drive.ID + ")"
	check.SetEnv("MEMORY_DIR", actions.Literal(root))
	check.SetEnv("BASELINE_PATH", actions.Literal(baselineDir+"/"+driveMemoryBaselineFilenameFor(drive.ID)))
	clear := actions.RunStep{Shell: "bash", Run: fmt.Sprintf(`find "$GITHUB_WORKSPACE/%s" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +`+"\n", mount)}
	clear.Name = "Clear drive-memory before update (" + drive.ID + ")"
	download := actions.ActionStep{Uses: refs.StrictPin("actions/download-artifact")}
	download.Name = "Download drive-memory artifact (" + drive.ID + ")"
	download.SetWith("name", actions.Literal(prefix+"drive-memory-"+drive.ID))
	download.SetWith("path", actions.Literal(root))
	steps := []actions.Step{checkout, baseline, check, clear, download}
	commit := driveCommit(drive, mount, refs.StrictPin("actions/gh-drives-preview/commit"))
	if driveHasValidationStep(drive) {
		steps = append(steps, driveValidation(drive, root, refs.Pin("actions/github-script"), false))
		commit.If = actions.Context("steps." + driveMemoryValidationStepID(drive.ID) + ".outcome == 'success'")
	}
	return append(steps, commit)
}
