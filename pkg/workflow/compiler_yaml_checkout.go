package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

// generateInitialAndCheckoutSteps emits the OTLP mask step, pre-steps, all checkout steps
// (default workspace checkout, dev-mode CLI build, additional checkouts), repository import
// checkouts, legacy agent import checkout, and the merge-.github-folder step.
// It returns the CheckoutManager (needed later for token invalidation and dev-mode restore)
// and a flag indicating whether the default workspace checkout was emitted.
// generateOTLPTelemetrySteps emits the OTLP masking and validation steps that must run
// before any other work in the agent job.
//
// Masking happens first so authentication tokens cannot leak in runner debug logs: the
// workflow-level OTEL_EXPORTER_OTLP_HEADERS env var is available from the very first step.
// The credentials check then fails fast when the enterprise default OTLP endpoint is
// configured without the matching credentials secret; it is a no-op when the endpoint
// variable is unset.
func generateOTLPTelemetrySteps(result *agentResult, yaml *strings.Builder, data *WorkflowData) {
	if isOTLPHeadersPresent(data) {
		result.addGenerated(yaml, []actions.Step{generateOTLPHeadersMaskStep()})
	}
	if isOTLPDefaultCredentialsCheckNeeded(data) {
		result.addGenerated(yaml, []actions.Step{generateOTLPDefaultCredentialsCheckStep()})
	}
	// Mask custom OTLP attribute values so user-supplied values cannot leak into runner logs.
	if isOTLPAttributesPresent(data) {
		result.addGenerated(yaml, []actions.Step{generateOTLPAttributesMaskStep()})
	}
}

func (c *compilation) generateInitialAndCheckoutSteps(result *agentResult, appTokens *appTokenOrigins, yaml *strings.Builder, data *WorkflowData, preSteps stepList) (*CheckoutManager, bool, error) {
	generateOTLPTelemetrySteps(result, yaml, data)

	// Add pre-steps before checkout and the subsequent built-in steps in this agent job.
	// This allows users to mint short-lived tokens (via custom actions) in the same
	// job as checkout, so the tokens are never dropped by the GitHub Actions runner's
	// add-mask behaviour that silently suppresses masked values across job boundaries.
	// Step outputs are available as ${{ steps.<id>.outputs.<name> }} and can be
	// referenced directly in checkout.token. Some compiler-injected setup steps may
	// still be emitted earlier than these pre-steps.
	if err := writeAgentSection(yaml, data, "pre-steps", preSteps); err != nil {
		return nil, false, err
	}

	// Determine if we need to add a checkout step
	needsCheckout := c.shouldAddCheckoutStep(data)
	compilerYamlLog.Printf("Checkout step needed: %t", needsCheckout)

	// Build a CheckoutManager with any user-configured checkouts
	checkoutMgr := NewCheckoutManager(data.Checkout.Entries)

	// Propagate the platform (host) repo resolved by the activation job so that
	// checkout steps in this job and in safe_outputs can use the correct repository
	// for .github/.agents sparse checkouts when called cross-repo.
	// The activation job exposes this as needs.activation.outputs.target_repo.
	if hasWorkflowCallTrigger(data.Triggers.YAML) && !data.Prompt.InlinedImports {
		checkoutMgr.SetCrossRepoTargetRepo("${{ needs.activation.outputs.target_repo }}")
	}

	checkoutMgr.SetSkipDefaultCheckout(!needsCheckout)
	if checkoutMgr.HasAppAuth() {
		result.addGenerated(yaml, checkoutMgr.generateCheckoutAppTokenStepsForJob(appTokens, c.jobRefs(), resolveCheckoutAppTokenPermissions(data.Permissions), "agent"))
	}
	if needsCheckout {
		result.insertCheckout(yaml, "default-checkout", checkoutMgr.defaultCheckoutSteps(c.settings.trialMode, c.settings.trialLogicalRepoSlug, c.getActionPin).list())
		if c.settings.GetActionMode().IsDev() && data.Tools.HasTool("agentic-workflows") {
			result.addGenerated(yaml, devModeCLIBuildSteps(c.getActionPin))
		}
	}
	result.insertCheckout(yaml, "additional-checkouts", checkoutMgr.additionalCheckoutSteps(c.getActionPin).list())
	result.insertCheckout(yaml, "checkout-manifest", checkoutMgr.checkoutManifest(c.getActionPin))
	imports, err := importCheckoutAndMergeSteps(c.getActionPin, c.getCachedActionPin, data)
	if err != nil {
		return nil, false, err
	}
	result.addGenerated(yaml, imports)
	return checkoutMgr, needsCheckout, nil
}

func (result *agentResult) insertCheckout(yaml *strings.Builder, name string, steps jobsteps.List) {
	if steps.Len() != 0 || steps.Err() != nil {
		result.insertions = append(result.insertions, agentInsertion{name: name, offset: yaml.Len(), steps: steps})
	}
}

func importCheckoutAndMergeSteps(pin, cached func(string) string, data *WorkflowData) ([]actions.Step, error) {
	legacy := data.AgentFile != "" && data.Document.AgentImportSpec != ""
	imports := data.Document.RepositoryImports
	if len(imports) == 0 && !legacy {
		return nil, nil
	}
	if strings.Contains(strings.ToLower(data.RunsOn), "windows") {
		return nil, errors.New("remote .github imports require a Linux runner for symlink-safe merging; Windows runners are unsupported")
	}
	var steps []actions.Step
	for _, spec := range imports {
		steps = append(steps, importCheckout(pin, spec, "repository", ".github/aw/imports")...)
	}
	if legacy {
		steps = append(steps, importCheckout(pin, data.Document.AgentImportSpec, "agent", "/tmp/gh-aw/repo-imports")...)
	}
	merge := actions.GitHubScript(cached("actions/github-script"), workflowyaml.RunnerTempScript(`const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
setupGlobals(core, github, context, exec, io, getOctokit);
const { main } = require('${{ runner.temp }}/gh-aw/actions/merge_remote_agent_github_folder.cjs');
await main();
`))
	merge.Name = "Merge remote .github folder"
	if len(imports) > 0 {
		encoded, err := json.Marshal(imports)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal repository imports for merge step: %w", err)
		}
		merge.SetEnv("GH_AW_REPOSITORY_IMPORTS", actions.Literal(encoded))
	}
	if legacy {
		merge.SetEnv("GH_AW_AGENT_FILE", actions.Literal(data.AgentFile))
		merge.SetEnv("GH_AW_AGENT_IMPORT_SPEC", actions.Literal(data.Document.AgentImportSpec))
	}
	return append(steps, merge), nil
}

func importCheckout(pin func(string) string, spec, kind, dir string) []actions.Step {
	owner, repo, ref := parseRepositoryImportSpec(spec)
	if owner == "" || repo == "" {
		compilerYamlLog.Printf("Warning: failed to parse %s import: %s", kind, spec)
		return nil
	}
	step := actions.ActionStep{Uses: pin("actions/checkout")}
	step.Name = fmt.Sprintf("Checkout %s import %s/%s@%s", kind, owner, repo, ref)
	step.SetWith("repository", actions.Literal(owner+"/"+repo))
	step.SetWith("ref", actions.Literal(ref))
	step.SetWith("path", actions.Literal(fmt.Sprintf("%s/%s-%s-%s", dir, owner, repo, sanitizeRefForPath(ref))))
	step.SetWith("sparse-checkout", actions.Literal(".github/\n"))
	step.SetWith("persist-credentials", actions.Boolean(false))
	return []actions.Step{step}
}

func parseRepositoryImportSpec(importSpec string) (owner, repo, ref string) {
	// Remove section reference if present (file.md#Section)
	cleanSpec := importSpec
	if before, _, ok := strings.Cut(importSpec, "#"); ok {
		cleanSpec = before
	}

	// Split on @ to get path and ref
	parts := strings.Split(cleanSpec, "@")
	pathPart := parts[0]
	ref = "main" // default ref
	if len(parts) > 1 {
		ref = parts[1]
	}

	// Parse path: owner/repo
	slashParts := strings.Split(pathPart, "/")
	if len(slashParts) != 2 {
		return "", "", ""
	}

	owner = slashParts[0]
	repo = slashParts[1]

	return owner, repo, ref
}

func devModeCLIBuildSteps(pin func(string) string) []actions.Step {
	setup := actions.ActionStep{Uses: pin("actions/setup-go")}
	setup.Name = "Setup Go for CLI build"
	setup.SetWith("go-version-file", actions.Literal("go.mod"))
	setup.SetWith("cache", actions.Boolean(true))
	build := actions.RunStep{Run: `echo "Building gh-aw CLI for linux/amd64..."
mkdir -p dist
VERSION=$(git describe --tags --always --dirty)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -ldflags "-s -w -X main.version=${VERSION}" \
  -o dist/gh-aw-linux-amd64 \
  ./cmd/gh-aw
# Copy binary to root for direct execution in user-defined steps
cp dist/gh-aw-linux-amd64 ./gh-aw
chmod +x ./gh-aw
echo "✓ Built gh-aw CLI successfully"
`}
	build.Name = "Build gh-aw CLI"
	buildx := actions.ActionStep{Uses: pin("docker/setup-buildx-action")}
	buildx.Name = "Setup Docker Buildx"
	image := actions.ActionStep{Uses: pin("docker/build-push-action")}
	image.Name = "Build gh-aw Docker image"
	image.SetWith("context", actions.Literal("."))
	image.SetWith("platforms", actions.Literal("linux/amd64"))
	image.SetWith("push", actions.Boolean(false))
	image.SetWith("load", actions.Boolean(true))
	image.SetWith("tags", actions.Literal("localhost/gh-aw:dev"))
	image.SetWith("build-args", actions.Literal("BINARY=dist/gh-aw-linux-amd64\n"))
	return []actions.Step{setup, build, buildx, image}
}
