package workflow

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/sliceutil"
)

const testedCandidateField = "safe-outputs.create-pull-request.tested-candidate"

// A Docker repository (optionally registry:port), never an option, tag, URL,
// expression, or bare digest.
const testedRepoPart = `[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*`

var testedImagePattern = regexp.MustCompile(`^(?:[a-z0-9][a-z0-9.-]*:[0-9]+/)?` + testedRepoPart + `(?:/` + testedRepoPart + `)*@sha256:[a-f0-9]{64}$`)

func testedCandidateError(reason string) error {
	return NewValidationError(testedCandidateField, "", reason, "Use one same-repository signed draft PR with a static test policy on a branch push or workflow_dispatch.")
}

func validateTestedCandidateTrigger(on any) error {
	switch triggers := on.(type) {
	case string:
		if triggers == "push" || triggers == "workflow_dispatch" {
			return nil
		}
	case map[string]any:
		if len(triggers) == 0 {
			break
		}
		for event, value := range triggers {
			switch event {
			case "push":
				opts, _ := value.(map[string]any)
				for _, key := range []string{"tags", "tags-ignore"} {
					if _, ok := opts[key]; ok {
						return testedCandidateError("tag push filters are not supported")
					}
				}
			case "workflow_dispatch":
			default:
				return testedCandidateError("unsupported trigger or on option: " + event)
			}
		}
		return nil
	}
	return testedCandidateError("expected on: push or on: workflow_dispatch")
}

func validateTestedPolicy(policy *TestedCandidateConfig) error {
	if policy == nil || len(policy.Image) > 512 || !testedImagePattern.MatchString(policy.Image) {
		return testedCandidateError("expected image: registry/repository@sha256:<64 lowercase hex digits>")
	}
	if len(policy.Command) == 0 || len(policy.Command) > 64 || strings.TrimSpace(policy.Command[0]) == "" {
		return testedCandidateError("expected a command with 1–64 literal arguments, e.g. command: [go, test, ./...]")
	}
	for _, arg := range policy.Command {
		if arg == "" || utf8.RuneCountInString(arg) > 4096 || strings.Contains(arg, "${{") || strings.ContainsRune(arg, '\x00') {
			return testedCandidateError("command arguments must be nonempty literal strings of at most 4096 characters without NULs or expressions")
		}
	}
	return nil
}

// Use an allowlist on authored options, not the typed handler after permissive
// legacy parsing has dropped/coerced unsupported values or applied defaults.
func validateTestedPRFields(opts map[string]any) error {
	for _, key := range sliceutil.SortedKeys(opts) {
		value := fmt.Sprint(opts[key])
		if strings.Contains(value, "${{") {
			return testedCandidateError("expected static create-pull-request option: " + key)
		}
		switch key {
		case "tested-candidate", "max-patch-size", "max-patch-files", "allowed-files", "protected-files":
			continue
		case "preserve-branch-name":
			if _, ok := opts[key].(bool); ok {
				continue
			}
		case "draft", "signed-commits":
			if value == "true" {
				continue
			}
		case "max":
			if value == "1" {
				continue
			}
		case "patch-format":
			if value == "bundle" {
				continue
			}
		case "fallback-as-issue", "stacked", "auto-merge":
			if value == "false" {
				continue
			}
		}
		return testedCandidateError("unsupported create-pull-request option: " + key)
	}
	return nil
}

func (c *Compiler) validateTestedCandidate(data *WorkflowData) error {
	authored := data.RawFrontmatter
	if data.SourceDocument != nil {
		authored = data.SourceDocument.Frontmatter
	}
	so, _ := authored["safe-outputs"].(map[string]any)
	pr, _ := so["create-pull-request"].(map[string]any)
	raw, declared := pr["tested-candidate"]
	if !declared && testedCandidatePolicy(data) == nil {
		return nil
	}
	// V1 accepts only locally declared config. This prevents imports, @includes,
	// and alternate mutation routes from bypassing the bounded option allowlist.
	if !declared || len(data.ImportedFiles)+len(data.IncludedFiles) != 0 {
		return testedCandidateError("declare the policy directly without imports or includes")
	}
	if err := validateTestedCandidateTrigger(authored["on"]); err != nil {
		return err
	}
	cfg, ok := raw.(map[string]any)
	args, argsOK := cfg["command"].([]any)
	if !ok || len(cfg) != 2 || !argsOK || testedCandidatePolicy(data) == nil {
		return testedCandidateError("expected exactly image and command: [executable, argument, ...]")
	}
	for _, arg := range args {
		if _, ok := arg.(string); !ok {
			return testedCandidateError("command arguments must be literal strings")
		}
	}
	if err := validateTestedPolicy(testedCandidatePolicy(data)); err != nil {
		return err
	}
	if err := validateTestedPRFields(pr); err != nil {
		return err
	}
	for _, key := range sliceutil.SortedKeys(so) {
		switch key {
		case "create-pull-request":
		case "threat-detection":
			if _, ok := so[key].(bool); !ok {
				return testedCandidateError("only boolean threat-detection is supported")
			}
		case "report-failure-as-issue", "report-issues":
			if so[key] != false {
				return testedCandidateError("separate issue reporting is not supported")
			}
		default:
			return testedCandidateError("additional safe-outputs options are not supported: " + key)
		}
	}
	if c.environmentOverride != "" || c.dryRun || c.trialMode || c.forceStaged || c.useSamples || data.UseSamples || len(data.Jobs) != 0 || isWorkQueueEnabled(data) || len(data.ActionPinMappings)+len(data.ActionPinPrefixes) != 0 {
		return testedCandidateError("job, environment, action redirection, execution mode or work queue overrides are not supported")
	}
	for _, key := range sliceutil.SortedKeys(authored) {
		switch key {
		case "name", "description", "intent", "emoji", "labels", "metadata", "source", "source-sha",
			"on", "if", "concurrency", "permissions", "timeout-minutes", "network", "strict", "engine", "model", "tools", "safe-outputs",
			"tracker-id", "run-name", "max-ai-credits", "max-daily-ai-credits", "max-runs", "max-tool-calls", "max-turns":
		default:
			return testedCandidateError("workflow override is not supported: " + key)
		}
	}
	if engine, ok := authored["engine"].(map[string]any); ok {
		for key := range engine {
			if key != "id" && key != "model" {
				return testedCandidateError("custom engine configuration is not supported: " + key)
			}
		}
	}
	if tools, ok := authored["tools"].(map[string]any); ok {
		for _, key := range sliceutil.SortedKeys(tools) {
			switch key {
			case "bash", "edit":
			case "github":
				opts, _ := tools[key].(map[string]any)
				for option, value := range opts {
					if option == "toolsets" || (option == "read-only" && value == true) {
						continue
					}
					return testedCandidateError("custom GitHub tool credentials or writes are not supported: tools.github." + option)
				}
			default:
				return testedCandidateError("additional tool is not supported: tools." + key)
			}
		}
	}
	if perms := NewPermissionsParserFromValue(authored["permissions"]).ToPermissions(); perms.HasAnyWriteScope() {
		return testedCandidateError("the agent must have read-only permissions")
	}
	// Effective checks are independent of frontmatter spelling and defaults.
	other := *data.SafeOutputs
	other.CreatePullRequests = nil
	if hasNonBuiltinSafeOutputsEnabled(&other) || other.Authorization != nil || other.TokenBroker || other.GitHubApp != nil || other.GitHubToken != "" {
		return testedCandidateError("additional mutation handlers or custom publisher credentials are not supported")
	}
	return nil
}
