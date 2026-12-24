package workflow

import (
	"encoding/json"
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// Recovery validation is shared with the remaining legacy staging and drive uploads.
type memoryUploads struct {
	prefix, redaction string
	pin               func(string) string
	add               func(actions.Step)
	recovery          func(id, target, dir string)
}

func repoMemoryLabel(memory RepoMemoryEntry) string {
	if memory.Wiki {
		return "wiki-memory"
	}
	return "repo-memory"
}

func repoMemoryBaseline(ref string, memory RepoMemoryEntry, check bool) actions.ActionStep {
	method, name := "validateRepoMemoryBaseline", "Validate"
	if check {
		method, name = "checkRepoMemoryBaseline", "Check"
	}
	script := "const { " + method + " } = require('${{ runner.temp }}/gh-aw/actions/validate_memory_step.cjs');\n" + method + "(core);\n"
	step := actions.GitHubScript(ref, workflowyaml.RunnerTempScript(script))
	step.Name = name + " repo-memory baseline (" + memory.ID + ")"
	step.SetEnv("MEMORY_DIR", actions.Literal(constants.TmpRepoMemoryDir+memory.ID))
	step.SetEnv("MEMORY_ID", actions.Literal(memory.ID))
	if check {
		step.ID = actions.StepID(memoryValidationStepID("check_repo_memory_baseline", memory.ID))
		step.If = actions.Context("always()")
	} else {
		setMemoryValidationEnv(&step, memory.Validation)
	}
	return step
}

func (out memoryUploads) repo(config *RepoMemoryConfig) {
	if config == nil {
		return
	}
	comment := "Upload repo memory as artifacts for push job"
	for _, memory := range config.Memories {
		dir := constants.TmpRepoMemoryDir + memory.ID
		label := repoMemoryLabel(memory)
		id := SanitizeWorkflowIDForCacheKey(memory.ID)
		condition := "always()"
		if memory.Validation != nil {
			check := repoMemoryBaseline(out.pin("actions/github-script"), memory, true)
			check.Comment = comment
			comment = ""
			out.add(check)
			condition += " && steps." + string(check.ID) + ".outputs.skip != 'true'"
		}
		sanitize := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/sanitize_repo_memory_filenames.sh"`}
		sanitize.Comment = comment
		comment = ""
		sanitize.Name = fmt.Sprintf("Sanitize %s filenames (%s)", label, memory.ID)
		sanitize.If = actions.Context(condition)
		sanitize.ContinueOnError = actions.Boolean(true)
		sanitize.SetEnv("MEMORY_DIR", actions.Literal(dir))
		out.add(sanitize)
		if len(memory.AllowedExtensions) > 0 || len(memory.FileGlob) > 0 {
			filter := actions.GitHubScript(out.pin("actions/github-script"), workflowyaml.RunnerTempScript(workflowyaml.GitHubScriptSetupBody(false)+
				"const { main } = require('"+SetupActionDestination+"/memory_file_eligibility.cjs');\nawait main();\n"))
			filter.Name = fmt.Sprintf("Filter %s files (%s)", label, memory.ID)
			filter.ID = actions.StepID(repoMemoryFilterStepID(memory.ID))
			filter.If = actions.Context(condition)
			filter.SetEnv("MEMORY_DIR", actions.Literal(dir))
			setRepoMemoryFilters(&filter, memory)
			out.add(filter)
			condition += " && steps." + string(filter.ID) + ".outcome == 'success'"
		}
		if memory.Validation != nil {
			validate := memoryValidationStep(out.pin("actions/github-script"), "kind: 'repo', formatJSON: process.env.FORMAT_JSON === 'true', requireValidationScript: process.env.VALIDATION_SCRIPT_REQUIRED === 'true'")
			validate.Name = fmt.Sprintf("Validate %s domain content (%s)", label, memory.ID)
			validate.ID = actions.StepID(repoMemoryValidationStepID(memory.ID))
			validate.If = actions.Context(condition)
			validate.SetEnv("MEMORY_DIR", actions.Literal(dir))
			validate.SetEnv("MEMORY_ID", actions.Literal(memory.ID))
			setMemoryValidationEnv(&validate, memory.Validation)
			if memory.FormatJSON {
				validate.SetEnv("FORMAT_JSON", actions.Literal("true"))
			}
			out.add(validate)
			condition += " && steps." + string(validate.ID) + ".outcome == 'success'"
		}
		recovery := "validate_recovery_repo_" + id
		out.recovery(recovery, "repo memory ("+id+")", dir)
		upload := actions.ActionStep{Uses: out.pin("actions/upload-artifact")}
		upload.Name = fmt.Sprintf("Upload %s artifact (%s)", label, memory.ID)
		upload.ID = actions.StepID(repoMemoryUploadStepID(memory.ID))
		upload.If = actions.Context("always() && " + out.redaction + " && steps." + recovery + ".outcome == 'success'" + strings.TrimPrefix(condition, "always()"))
		upload.SetWith("name", actions.Literal(out.prefix+"repo-memory-"+id))
		upload.SetWith("path", actions.Literal(dir))
		upload.SetWith("retention-days", actions.Number(1))
		upload.SetWith("if-no-files-found", actions.Literal("ignore"))
		out.add(upload)
	}
}

func setRepoMemoryFilters(step *actions.ActionStep, memory RepoMemoryEntry) {
	allowed, _ := json.Marshal(memory.AllowedExtensions)
	step.SetEnv("ALLOWED_EXTENSIONS", actions.Literal(allowed))
	if len(memory.FileGlob) > 0 {
		step.SetEnv("FILE_GLOB_FILTER", actions.Literal(strings.Join(memory.FileGlob, " ")))
	}
}

func repoMemoryFilterStepID(memoryID string) string {
	return memoryValidationStepID("filter_repo_memory", memoryID)
}

func repoMemoryValidationStepID(memoryID string) string {
	return memoryValidationStepID("validate_repo_memory", memoryID)
}

func repoMemoryUploadStepID(memoryID string) string {
	return "upload_repo_memory_" + memoryID
}

func repoMemoryEmptyUploadOutput(memoryID string) string {
	return "repo_memory_empty_upload_" + memoryID
}

// repoMemoryCloneStepID identifies the agent job step that clones a memory branch.
// Its head output is the commit the agent starts from.
func repoMemoryCloneStepID(memoryID string) string {
	return "clone_repo_memory_" + memoryID
}

// repoMemoryBaseCommitOutput names the agent job output that passes the cloned
// commit to push_repo_memory, so the push replays only this run's changes.
func repoMemoryBaseCommitOutput(memoryID string) string {
	return "repo_memory_base_commit_" + memoryID
}

// addRepoMemoryOutputs exposes each memory's starting commit and whether its upload found no files.
func addRepoMemoryOutputs(outputs map[string]string, config *RepoMemoryConfig) {
	if config == nil {
		return
	}
	for _, memory := range config.Memories {
		outputs[repoMemoryBaseCommitOutput(memory.ID)] = fmt.Sprintf("${{ steps.%s.outputs.head }}", repoMemoryCloneStepID(memory.ID))
		uploadID := repoMemoryUploadStepID(memory.ID)
		// With if-no-files-found: ignore, only a successful upload without an artifact ID confirms an empty upload.
		outputs[repoMemoryEmptyUploadOutput(memory.ID)] = fmt.Sprintf("${{ steps.%s.outcome == 'success' && steps.%s.outputs.artifact-id == '' }}", uploadID, uploadID)
	}
}

func repoMemorySteps(config *RepoMemoryConfig, tokens *appTokenOrigins, job string, federatedPin func() string) []actions.Step {
	if config == nil {
		return nil
	}
	var steps []actions.Step
	for i, memory := range config.Memories {
		clone := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/clone_repo_memory_branch.sh"`}
		token := "${{ github.token }}"
		if memory.GitHubAppForRead() != nil && (memory.TargetRepo != "" || memory.GitHubAppRead != nil) {
			mint, origins := repoMemoryMint(memory, PermissionRead, job, federatedPin)
			tokens.merge(origins)
			steps = append(steps, mint...)
			token = repoMemoryAppToken(memory, PermissionRead)
		}
		if i == 0 {
			clone.Comment = "Repo memory git-based storage configuration from frontmatter processed below"
		}
		clone.Name = fmt.Sprintf("Clone %s branch (%s)", repoMemoryLabel(memory), memory.ID)
		if job == string(constants.AgentJobName) {
			clone.ID = actions.StepID(repoMemoryCloneStepID(memory.ID))
		}
		if condition := repoMemoryAppTargetCondition(memory, PermissionRead); condition != "" {
			clone.If = actions.Context(condition)
		}
		clone.SetEnv("GH_TOKEN", actions.Literal(token))
		clone.SetEnv("GITHUB_SERVER_URL", actions.Context("github.server_url"))
		clone.SetEnv("BRANCH_NAME", actions.Literal(memory.BranchName))
		clone.SetEnv("TARGET_REPO", actions.Literal(repoMemoryTargetRepo(memory, PermissionRead)))
		clone.SetEnv("MEMORY_DIR", actions.Literal(constants.TmpRepoMemoryDir+memory.ID))
		clone.SetEnv("CREATE_ORPHAN", actions.Literal(fmt.Sprint(memory.CreateOrphan)))
		steps = append(steps, clone)
	}
	return steps
}

func repoMemoryBaselines(config *RepoMemoryConfig, pin func(string) string) []actions.Step {
	if config == nil {
		return nil
	}
	var steps []actions.Step
	for _, memory := range config.Memories {
		if memory.Validation != nil {
			steps = append(steps, repoMemoryBaseline(pin("actions/github-script"), memory, false))
		}
	}
	return steps
}
