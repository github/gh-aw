package workflow

import (
	"fmt"
	"math"
	"path"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
)

var pluginInstallationLog = logger.New("workflow:plugin_installation")

// Engine plugin installers still require the resolved workflow and pin services.
func (c *Compiler) buildPluginAgentSteps(data *WorkflowData, engine CodingAgentEngine, pins actionPinServices) agentStepSlots {
	if _, ok := engine.(PluginInstallationProvider); !ok {
		return agentStepSlots{}
	}
	auth := c.generatePluginAuthTokenSteps(data)
	install := getEnginePluginInstallationStepsWithPins(engine, data, pins)
	for i, ref := range data.Slices.Plugins.References {
		if ref.GitHubApp == nil {
			continue
		}
		stepID := pluginAppTokenStepID(i)
		for _, step := range install {
			if strings.Contains(strings.Join(step, "\n"), "id: "+stepID+"\n") {
				c.recordGeneratedWildcardAppTokenStep("agent", ref.GitHubApp, stepID)
				break
			}
		}
	}
	return agentStepSlots{afterEngineInstall: append(auth, install...)}
}

// pluginDiagnosticsLogPath is the path where per-plugin filesystem diagnostics are appended
// during plugin installation. It lives inside the Copilot engine's declared logs folder so it
// is automatically picked up by the unified agent artifact upload and is readable by the
// conclusion job's failure-issue script (handle_agent_failure.cjs) when the engine reports
// that a configured agent could not be found at startup.
const pluginDiagnosticsLogPath = logsFolder + "plugin-diagnostics.log"

const pluginInstallationsPath = "/tmp/gh-aw/plugin-installations.jsonl"

// pluginInstallSpec describes how an engine consumes checked-out Agent Plugins.
//
// Every engine with Agent Plugins support checks each plugin out at its pinned SHA.
// Engines whose CLI exposes a plugin installation command additionally run
// "<Command> <InstallArgs...> <plugin path>" for each plugin. Engines that discover
// plugins from a well-known workspace folder instead set Directory, and each plugin
// is staged into "<Directory>/<plugin name>". Engines whose installation flow does not
// fit either shape (for example one that requires resolving the plugin's own manifest
// name) instead set CustomInstall.
type pluginInstallSpec struct {
	// Command is the engine CLI executable used for CLI-based installation.
	Command string
	// InstallArgs are the CLI arguments placed before the local plugin path.
	InstallArgs []string
	// Directory is the folder the engine scans for plugins. It is either
	// workspace-relative (for example ".kiro/powers") or home-relative
	// (for example "~/.cursor/plugins/local").
	Directory string
	// CustomInstall, when set, replaces the Directory/Command handling above and is
	// invoked once per checked-out plugin to produce any additional installation steps.
	CustomInstall func(parsed parsedSkillRefSpec, checkoutPath, installPath string, index int) []GitHubActionStep
	// Diagnostics, when true, adds a step after each installed plugin that inspects the
	// checked-out plugin's filesystem contents and appends a summary to
	// pluginDiagnosticsLogPath. This surfaces, at install time, whether the pinned ref
	// actually materialized loadable agent/skill files (as opposed to a source-only
	// manifest), which is a common cause of "No such agent" failures at engine startup.
	Diagnostics bool
	// DeferRecording is used by engines that install plugins after configuration.
	DeferRecording bool
}

// pluginDirectoryRegexp restricts plugin staging directories to a safe character set so
// the generated shell commands cannot be manipulated through an engine definition.
var pluginDirectoryRegexp = regexp.MustCompile(`^(?:~/)?[A-Za-z0-9._-][A-Za-z0-9_./-]*$`)

// resolvePluginDirectory validates the declared plugin directory and expands a leading
// "~/" to "$HOME/" so the generated shell commands resolve it at runtime.
func resolvePluginDirectory(directory string) (string, bool) {
	if !pluginDirectoryRegexp.MatchString(directory) || strings.Contains(directory, "..") {
		return "", false
	}
	if rest, found := strings.CutPrefix(directory, "~/"); found {
		return "$HOME/" + rest, true
	}
	return directory, true
}

// pluginLocalPaths returns the workspace-relative directory of each checked-out plugin,
// in resolved plugin order. Invalid entries are rejected earlier by the plugins slice.
func pluginLocalPaths(workflowData *EngineRun) []string {
	if workflowData == nil {
		return nil
	}
	refs := workflowData.Slices.Plugins.References
	paths := make([]string, 0, len(refs))
	for i, ref := range refs {
		parsed := parseSkillRefSpec(ref.Plugin)
		if !parsed.isRemote || parsed.ref == "" {
			continue
		}
		paths = append(paths, pluginCheckoutSubpath(parsed, i))
	}
	return paths
}

// pluginCheckoutPath returns the workspace-relative checkout folder of the index-th plugin.
func pluginCheckoutPath(index int) string {
	return fmt.Sprintf(".gh-aw-plugins/plugin-%d", index)
}

// pluginCheckoutSubpath returns the workspace-relative path of the plugin directory
// inside its checkout folder.
func pluginCheckoutSubpath(parsed parsedSkillRefSpec, index int) string {
	repoParts := strings.Split(parsed.repoPath, "/")
	if len(repoParts) < 2 {
		// Guarded by the plugins slice, which requires an owner/repo path; this
		// is a defensive fallback in case that invariant ever changes.
		return pluginCheckoutPath(index)
	}
	return path.Join(pluginCheckoutPath(index), strings.Join(repoParts[2:], "/"))
}

// pluginRepoSubpath returns the path of the plugin directory relative to its checked-out
// repository root, in the "./..." form expected by tooling that references a plugin by a
// path relative to another root (for example a generated Codex marketplace entry). It
// returns "." when the plugin is the repository root itself.
func pluginRepoSubpath(parsed parsedSkillRefSpec) string {
	repoParts := strings.Split(parsed.repoPath, "/")
	if len(repoParts) <= 2 {
		return "."
	}
	return "./" + strings.Join(repoParts[2:], "/")
}

// pluginStagingName returns a collision-safe destination name for staging a
// plugin into a directory-based engine's plugin folder. It uses the full
// sub-path beneath "owner/repo" (joined with "__") so that two plugins with
// the same basename but different sub-paths (for example "org/a/plugins/foo"
// and "org/b/plugins/foo") stage to distinct destinations instead of one
// silently overwriting the other.
func pluginStagingName(parsed parsedSkillRefSpec, index int) string {
	repoParts := strings.Split(parsed.repoPath, "/")
	if len(repoParts) <= 2 {
		return fmt.Sprintf("plugin-%d-%s", index, strings.Join(repoParts, "__"))
	}
	return fmt.Sprintf("plugin-%d-%s", index, strings.Join(repoParts[2:], "__"))
}

// pluginAppTokenStepID returns the step ID used to mint (and later reference) the
// GitHub App installation token for the index-th plugin's github-app credential.
func pluginAppTokenStepID(index int) string {
	return fmt.Sprintf("plugin-app-token-%d", index)
}

// pluginTokenExpression resolves the checkout token expression for the index-th plugin,
// based on its optional per-plugin github-token/github-app credential. Returns an empty
// string when no credential is configured, in which case the checkout step omits the
// "token" input entirely and actions/checkout falls back to the workflow's default token.
func pluginTokenExpression(ref plugins.Reference, index int) string {
	if ref.GitHubApp != nil {
		token := fmt.Sprintf("${{ steps.%s.outputs.token }}", pluginAppTokenStepID(index))
		if ref.GitHubApp.ShouldIgnoreMissingKey() {
			token = combineTokenExpressions(token, resolveGitHubToken(""))
		}
		return token
	}
	return ref.GitHubToken
}

// generatePluginAuthTokenSteps mints GitHub App installation tokens for every plugin
// whose github-app credential is configured. Each minting step is emitted before the
// engine's plugin installation steps (which include the checkout step consuming the
// minted token), regardless of which agentic engine is selected: the checkout of a
// plugin's pinned commit is engine-agnostic and always happens before any
// engine-specific installation command runs.
func (c *Compiler) generatePluginAuthTokenSteps(workflowData *WorkflowData) []GitHubActionStep {
	if !isPluginsEnabled(workflowData) {
		return nil
	}

	var steps []GitHubActionStep
	for i, ref := range workflowData.Slices.Plugins.References {
		if ref.GitHubApp == nil {
			continue
		}
		owner, repoRest, ok := strings.Cut(parseSkillRefSpec(ref.Plugin).repoPath, "/")
		if !ok || owner == "" || repoRest == "" {
			continue
		}
		repoName, _, _ := strings.Cut(repoRest, "/")
		if repoName == "" {
			continue
		}
		repository := path.Join(owner, repoName)
		lines := c.buildGitHubAppTokenMintStepWithMeta(
			ref.GitHubApp,
			nil,
			repoName,
			repository,
			fmt.Sprintf("Generate GitHub App token for agent plugin %d", i+1),
			pluginAppTokenStepID(i),
		)
		steps = append(steps, GitHubActionStep(strings.Split(strings.TrimSuffix(strings.Join(lines, ""), "\n"), "\n")))
	}
	return steps
}

func generatePluginInstallationSteps(workflowData *WorkflowData, spec pluginInstallSpec, pins ...actionPinServices) []GitHubActionStep {
	if !isPluginsEnabled(workflowData) {
		return nil
	}
	var activePins actionPinServices
	if len(pins) > 0 {
		activePins = pins[0]
	}

	refs := workflowData.Slices.Plugins.References
	steps := make([]GitHubActionStep, 0, pluginInstallationStepCapacity(len(refs)))
	checkoutAction := getActionPinForDataWithPins("actions/checkout", workflowData, activePins)
	for i, ref := range refs {
		parsed := parseSkillRefSpec(ref.Plugin)
		if !parsed.isRemote || parsed.ref == "" {
			pluginInstallationLog.Printf("Skipping invalid plugin reference after validation: %q", ref.Plugin)
			continue
		}

		repoParts := strings.Split(parsed.repoPath, "/")
		if len(repoParts) < 2 {
			pluginInstallationLog.Printf("Skipping malformed plugin path %q", parsed.repoPath)
			continue
		}
		repository := strings.Join(repoParts[:2], "/")
		checkoutPath := pluginCheckoutPath(i)
		installPath := pluginCheckoutSubpath(parsed, i)

		steps = append(steps, newPluginCheckoutStep(checkoutAction, parsed, repository, checkoutPath, pluginTokenExpression(ref, i)))

		if spec.CustomInstall != nil {
			steps = append(steps, spec.CustomInstall(parsed, checkoutPath, installPath, i)...)
			if !spec.DeferRecording {
				steps = append(steps, newPluginInstallationRecordStep(parsed, repository, installPath))
			}
			continue
		}

		if spec.Directory != "" {
			stageDirectory, ok := resolvePluginDirectory(spec.Directory)
			if !ok {
				pluginInstallationLog.Printf("Skipping unsupported plugin directory: %q", spec.Directory)
			} else {
				targetPath := path.Join(stageDirectory, pluginStagingName(parsed, i))
				stageCommand := strings.Join([]string{
					fmt.Sprintf("mkdir -p %q", stageDirectory),
					fmt.Sprintf("rm -rf %q", targetPath),
					fmt.Sprintf("cp -R %q %q", "./"+installPath, targetPath),
				}, "\n")
				if (spec.Command == "" || len(spec.InstallArgs) == 0) && !spec.DeferRecording {
					stageCommand += "\n" + pluginInstallationRecordCommand(parsed, repository, installPath)
				}
				stageStep := []string{"      - name: Stage agent plugin " + parsed.repoPath}
				steps = append(steps, FormatStepWithCommandAndEnv(stageStep, stageCommand, nil))
			}
		}

		steps = append(steps, newPluginInstallCommandSteps(spec, parsed, repository, installPath)...)
		if spec.Directory == "" && (spec.Command == "" || len(spec.InstallArgs) == 0) && !spec.DeferRecording {
			steps = append(steps, newPluginInstallationRecordStep(parsed, repository, installPath))
		}
	}

	return steps
}

// newPluginInstallCommandSteps builds the engine install command step (when configured) followed
// by the optional diagnostics step for a single plugin.
func newPluginInstallCommandSteps(spec pluginInstallSpec, parsed parsedSkillRefSpec, repository, installPath string) []GitHubActionStep {
	var steps []GitHubActionStep

	if spec.Command != "" && len(spec.InstallArgs) > 0 {
		installArgs := make([]string, 0, len(spec.InstallArgs)+2)
		installArgs = append(installArgs, spec.Command)
		installArgs = append(installArgs, spec.InstallArgs...)
		installArgs = append(installArgs, "./"+installPath)
		installCommand := shellJoinArgs(installArgs)
		if !spec.DeferRecording {
			installCommand += "\n" + pluginInstallationRecordCommand(parsed, repository, installPath)
		}
		installStep := []string{"      - name: Install agent plugin " + parsed.repoPath}
		steps = append(steps, FormatStepWithCommandAndEnv(installStep, installCommand, nil))
	}

	if spec.Diagnostics {
		steps = append(steps, newPluginDiagnosticsStep(parsed, installPath))
	}

	return steps
}

func newPluginInstallationRecordStep(parsed parsedSkillRefSpec, repository, installPath string) GitHubActionStep {
	return FormatStepWithCommandAndEnv(
		[]string{"      - name: Record agent plugin installation " + parsed.repoPath},
		pluginInstallationRecordCommand(parsed, repository, installPath),
		nil,
	)
}

func pluginInstallationRecordCommand(parsed parsedSkillRefSpec, repository, installPath string) string {
	return strings.Join([]string{
		"test -d " + shellEscapeArg("./"+installPath),
		fmt.Sprintf("mkdir -p %q", path.Dir(pluginInstallationsPath)),
		fmt.Sprintf(
			`jq -cn --arg timestamp "$(date -u +%%Y-%%m-%%dT%%H:%%M:%%SZ)" --arg plugin %s --arg repository %s --arg ref %s --arg path %s '{timestamp: $timestamp, plugin: $plugin, repository: $repository, ref: $ref, path: $path, status: "installed"}' >> %s`,
			shellEscapeArg(parsed.repoPath+"@"+parsed.ref), shellEscapeArg(repository), shellEscapeArg(parsed.ref), shellEscapeArg(installPath), pluginInstallationsPath,
		),
	}, "\n")
}

// pluginDiagnosticsMaxDepth bounds the `find` traversal used by newPluginDiagnosticsStep.
// 6 levels comfortably covers observed plugin layouts (e.g. a repo subpath plugin like
// "owner/repo/plugins/example" plus nested "agents/" or "skills/" directories) without
// letting diagnostics scan unrelated deeply-nested vendor/build directories that may be
// checked out alongside the plugin.
const pluginDiagnosticsMaxDepth = 6

// newPluginDiagnosticsStep generates a step that records the checked-out plugin's file layout
// to pluginDiagnosticsLogPath. Awesome Copilot-style plugins that pin a source-only ref (for
// example a manifest-only default branch instead of a published "marketplace" branch) install
// successfully but expose no loadable agent, which only surfaces later as a
// "No such agent: <name>, available: ..." failure at engine startup. Recording what was
// actually materialized on disk at install time gives the conclusion job's failure-issue
// reporting something concrete to show alongside that runtime error.
func newPluginDiagnosticsStep(parsed parsedSkillRefSpec, installPath string) GitHubActionStep {
	quotedInstallPath := fmt.Sprintf("%q", "./"+installPath)
	pluginLabel := parsed.repoPath + "@" + parsed.ref
	headerEcho := "echo " + shellEscapeArg("=== Agent plugin diagnostics: "+pluginLabel+" ===")
	warningEcho := "echo " + shellEscapeArg(fmt.Sprintf("::warning::Agent plugin %s has no markdown files after installation; it may not expose any loadable Copilot agents. Verify the plugin ref points to the branch that publishes materialized agent/skill files (for example a 'marketplace' branch) rather than a source-only manifest branch.", pluginLabel))
	diagnosticsCommand := strings.Join([]string{
		fmt.Sprintf("mkdir -p %q", path.Dir(pluginDiagnosticsLogPath)),
		"{",
		"  " + headerEcho,
		fmt.Sprintf("  find %s -maxdepth %d -type f | sort", quotedInstallPath, pluginDiagnosticsMaxDepth),
		fmt.Sprintf("  md_count=$(find %s -maxdepth %d -type f -name '*.md' | wc -l)", quotedInstallPath, pluginDiagnosticsMaxDepth),
		"  echo \"Markdown files found: ${md_count}\"",
		"  echo",
		fmt.Sprintf("} >> %q", pluginDiagnosticsLogPath),
		"if [ \"${md_count}\" -eq 0 ]; then",
		"  " + warningEcho,
		"fi",
	}, "\n")
	diagnosticsStep := []string{"      - name: Diagnose agent plugin " + parsed.repoPath}
	return FormatStepWithCommandAndEnv(diagnosticsStep, diagnosticsCommand, nil)
}

func pluginInstallationStepCapacity(pluginCount int) int {
	if pluginCount <= math.MaxInt/2 {
		return pluginCount * 2
	}
	return pluginCount
}

func newPluginCheckoutStep(checkoutAction string, parsed parsedSkillRefSpec, repository, checkoutPath, tokenExpr string) GitHubActionStep {
	step := GitHubActionStep{
		"      - name: Checkout agent plugin " + parsed.repoPath,
		"        uses: " + checkoutAction,
		"        with:",
		"          repository: " + repository,
		"          ref: " + parsed.ref,
		"          path: " + checkoutPath,
		"          persist-credentials: false",
	}
	if tokenExpr != "" {
		step = append(step, "          token: "+tokenExpr)
	}
	return step
}
