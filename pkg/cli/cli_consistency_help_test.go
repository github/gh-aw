//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuditCommandDescriptionsAreConsistent(t *testing.T) {
	t.Parallel()
	cmd := NewAuditCommand()

	assert.Contains(t, cmd.Short, "workflow runs", "audit short description should describe multiple run inputs")
	assert.Contains(t, cmd.Long, "Audit one or more workflow runs", "audit long description should describe multiple run inputs")
	assert.Contains(t, cmd.Long, "remaining runs are compared against it", "audit help should document multi-run analysis mode")
}

func TestCLIHelpClarifiesToolsAndFilters(t *testing.T) {
	t.Parallel()

	assert.Contains(t, NewMCPServerCommand().Long, "  - audit-diff  - Compare workflow runs")
	assert.Contains(t, NewCompletionCommand().Long, "Engine name completion for --engine flag ("+engineFlagHelpList+")")
	logsCmd := NewLogsCommand()
	assert.Contains(t, logsCmd.Flags().Lookup("only-dry-run").Usage, "does not preview log collection")
	assert.Equal(t, "use --only-dry-run to filter workflow runs", logsCmd.Flags().Lookup("dry-run").Deprecated)
	assert.Contains(t, NewDeployCommand(validateEngineStub).Long, "hidden --pr alias")
	assert.Contains(t, NewEditCommand().Long, "typed bindings")

	for _, cmd := range []*cobra.Command{NewLogsCommand(), NewForecastCommand(), NewTrialCommand(validateEngineStub)} {
		assert.Contains(t, cmd.UsageString(), "--timeout minutes|duration")
	}
}

func TestCLIHelpDocumentsTimeoutUnitsAndZeroSemantics(t *testing.T) {
	t.Parallel()

	logs := NewLogsCommand()
	episode, _, err := logs.Find([]string{"episode"})
	require.NoError(t, err)

	tests := []struct {
		name string
		cmd  *cobra.Command
		want []string
	}{
		{name: "forecast", cmd: NewForecastCommand(), want: []string{"whole-minute duration", "0 = no timeout"}},
		{name: "logs", cmd: logs, want: []string{"whole-minute duration", "0 = no timeout"}},
		{name: "trial", cmd: NewTrialCommand(validateEngineStub), want: []string{"whole-minute duration", "0 = no timeout"}},
		{name: "health", cmd: NewHealthCommand(), want: []string{"30s or 5m", "0 disables the deadline"}},
		{name: "audit", cmd: NewAuditCommand(), want: []string{"50s or 5m", "0 means no additional deadline"}},
		{name: "value", cmd: NewValueCommand(), want: []string{"30s or 5m", "0 is rejected"}},
		{name: "logs episode", cmd: episode, want: []string{"30s or 5m", "0 is rejected"}},
		{name: "connector test", cmd: NewConnectorCommand(), want: []string{"positive duration", "at most 20s", "0 is rejected"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flag := tt.cmd.Flags().Lookup("timeout")
			require.NotNil(t, flag)
			for _, text := range tt.want {
				assert.Contains(t, flag.Usage, text)
			}
		})
	}
}

func TestCLIHelpCrossReferencesAutoMergeModesAndConnectorRoot(t *testing.T) {
	t.Parallel()

	autoMergePRs := NewTrialCommand(validateEngineStub).Flags().Lookup("auto-merge-prs")
	require.NotNil(t, autoMergePRs)
	assert.Contains(t, autoMergePRs.Usage, "--auto-merge")
	assert.Contains(t, autoMergePRs.Usage, "--create-pull-request")

	autoMerge := NewAddCommand(validateEngineStub).Flags().Lookup("auto-merge")
	require.NotNil(t, autoMerge)
	assert.Contains(t, autoMerge.Usage, "--auto-merge-prs")

	root := newConnectorPlanCommand().Flags().Lookup("root")
	require.NotNil(t, root)
	assert.Equal(t, ".", root.DefValue)
	assert.Contains(t, root.Usage, "current working directory")
}

func TestCLIValueAndExperimentsDocsOptions(t *testing.T) {
	t.Parallel()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	content, err := os.ReadFile(filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "src", "content", "docs", "setup", "cli.md"))
	require.NoError(t, err)
	text := string(content)
	for _, section := range []struct {
		start string
		end   string
		flags []string
	}{
		{"#### `value`", "#### `graders`", []string{"--start-date", "--end-date", "--start", "--end", "--daily", "--ref", "--timeout", "--recipe", "--evidence", "--value-function", "--logs-dir", "--repo/-r", "--json/-j"}},
		{"#### `experiments`", "#### `routing`", []string{"--adoption", "--repo/-r", "--json/-j"}},
	} {
		start := strings.Index(text, section.start)
		require.NotEqual(t, -1, start)
		end := strings.Index(text[start:], section.end)
		require.NotEqual(t, -1, end)
		for _, flag := range section.flags {
			assert.Contains(t, text[start:start+end], "`"+flag+"`", section.start)
		}
	}
}

func TestCLICommandPathUsesExtensionPrefixWhenAttached(t *testing.T) {
	root := &cobra.Command{Use: "gh aw"}
	cmd := &cobra.Command{Use: "work-queue"}
	root.AddCommand(cmd)

	assert.Equal(t, "gh aw work-queue", cliCommandPath(cmd))
}

func TestTrialCommandUsesStandardExamplesHeading(t *testing.T) {
	t.Parallel()
	cmd := NewTrialCommand(func(string) error { return nil })

	assert.NotEmpty(t, cmd.Example, "trial command should use cobra's Example field for examples")
	assert.NotContains(t, cmd.Long, "Single workflow:", "trial long help should avoid custom example section headings")
	assert.NotContains(t, cmd.Long, "Multiple workflows (for comparison):", "trial long help should avoid custom example section headings")
	assert.NotContains(t, cmd.Long, "Workflows from different repositories:", "trial long help should avoid custom example section headings")
	assert.NotContains(t, cmd.Long, "Repository mode examples:", "trial long help should avoid custom example section headings")
	assert.NotContains(t, cmd.Long, "Repeat and cleanup examples:", "trial long help should avoid custom example section headings")
	assert.NotContains(t, cmd.Long, "Auto-merge examples:", "trial long help should avoid custom example section headings")
	assert.NotContains(t, cmd.Long, "Advanced examples:", "trial long help should avoid custom example section headings")
}

func TestUpdateDocsIncludeCoolDownOption(t *testing.T) {
	t.Parallel()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "should resolve current test file path")

	docsPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "src", "content", "docs", "setup", "cli.md")
	content, err := os.ReadFile(docsPath)
	require.NoError(t, err, "should read CLI setup docs")

	text := string(content)
	updateIndex := strings.Index(text, "#### `update`")
	require.NotEqual(t, -1, updateIndex, "CLI setup docs should contain the update section")

	updateSection := text[updateIndex:]
	assert.Contains(t, updateSection, "`--cool-down`", "update docs options should include --cool-down")
}

func TestCompileDocsReflectCurrentOptions(t *testing.T) {
	t.Parallel()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "should resolve current test file path")

	docsPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "src", "content", "docs", "setup", "cli.md")
	content, err := os.ReadFile(docsPath)
	require.NoError(t, err, "should read CLI setup docs")

	text := string(content)
	compileIndex := strings.Index(text, "#### `compile`")
	require.NotEqual(t, -1, compileIndex, "CLI setup docs should contain the compile section")

	compileSection := text[compileIndex:]
	assert.NotContains(t, compileSection, "`--no-models-dev-lookup`", "compile docs options should not include removed --no-models-dev-lookup")
	assert.Contains(t, compileSection, "does not run codemods unless you pass `--fix`", "compile docs should explain --fix opt-in behavior")
}

func TestCLIDocsReflectStatusAuditExperimentsAndGradersCommands(t *testing.T) {
	t.Parallel()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "should resolve current test file path")

	docsPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "src", "content", "docs", "setup", "cli.md")
	content, err := os.ReadFile(docsPath)
	require.NoError(t, err, "should read CLI setup docs")

	text := string(content)
	assert.Contains(t, text, "#### `experiments`", "CLI setup docs should include the experiments command")
	assert.Contains(t, text, "#### `graders`", "CLI setup docs should include the graders command")
	assert.Contains(t, text, "cat aw_session.jsonl | gh aw graders run weekly-research loops", "graders docs should show unified-session input")
	assert.Contains(t, text, "Custom JavaScript uses a separate restricted worker", "graders docs should explain isolated custom replay")
	assert.NotContains(t, text, "graders operational-value", "graders docs should not advertise removed historical regrading")
	assert.Contains(t, text, "#### `doctor`", "CLI setup docs should include the doctor command")
	assert.Contains(t, text, "The `audit` command has two modes", "audit docs should describe the current two-mode behavior")
	assert.NotContains(t, text, "enabled/disabled status, schedules, and labels", "status docs should not promise schedule output in console mode")
	assert.Contains(t, text, "Use `--json` to inspect the raw `on` data, including schedules", "status docs should direct schedule inspection to JSON output")
	assert.Contains(t, text, "runs codemods, action version updates, and workflow compilation by default and uses `--no-fix` to skip all three steps", "upgrade docs should explain the inverse --fix/--no-fix behavior")
	assert.Contains(t, text, "Print the current version and build information for the gh aw CLI extension.", "version docs should match the command help text")
	assert.Contains(t, text, "**Options:** `--repo/-r`, `--dir/-d`, `--require-owner-type`, `--json/-j`", "doctor docs should include the --dir shorthand")
	assert.Contains(t, text, "`--require-owner-type` accepts `any`, `user`, or `org` and defaults to `any`", "doctor docs should document the full owner type set and default")
	assert.Contains(t, text, "`--dir` and `--require-owner-type` require `--repo`", "doctor docs should document the repo requirement for repository-only flags")
	assert.Contains(t, text, "Outside a checkout, run `gh auth login --hostname <host>` to authenticate and set `GH_HOST=<host>` so repository diagnostics target the correct host.", "doctor docs should explain that enterprise hosts outside a checkout require both authentication and host selection")
	assert.Contains(t, text, "`doctor --repo` currently accepts `owner/repo` only.", "doctor docs should explicitly distinguish their narrower repo format")
	assert.Contains(t, text, "For repository scope, `--repo` currently accepts `owner/repo` only.", "env docs should explicitly distinguish their narrower repo format")
	assert.Contains(t, text, "**Options:** `--engine/-e` ("+engineFlagHelpList+"), `--non-interactive`, `--repo/-r`", "secrets bootstrap docs should include the --repo shorthand")
	assert.Contains(t, text, "**Options:** `--concurrency`, `--days`, `--period`, `--sample`, `--eval`, `--timeout`, `--repo/-r`, `--json/-j`", "forecast docs should include --concurrency")
	assert.Contains(t, text, "| `-h`, `--help` | Show help (`gh aw help [command]` for command-specific help) |\n| `-v`, `--verbose` | Enable verbose output showing detailed information |\n| `--banner` | Display ASCII logo banner with purple GitHub color theme |", "global options table rows should remain contiguous")
}

func TestCLIDocsDocumentTimeoutFlagFormats(t *testing.T) {
	t.Parallel()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "should resolve current test file path")

	docsPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "src", "content", "docs", "setup", "cli.md")
	content, err := os.ReadFile(docsPath)
	require.NoError(t, err, "should read CLI setup docs")

	text := string(content)
	assert.Contains(t, text, "| `audit` | Integer minutes or Go duration | `0` | `--timeout 5m` | No additional deadline |")
	assert.Contains(t, text, "| `health` | Integer minutes or Go duration | `2m` | `--timeout 5m` | Disables its collection deadline |")
	assert.Contains(t, text, "| `connector test` | Integer minutes or Go duration greater than zero and at most `20s` | `20s` | `--timeout 10s` | Rejected |")
	assert.Contains(t, text, "| `logs episode` | Integer minutes or Go duration | `5m` | `--timeout 10` or `--timeout 10m` | Rejected |")
	assert.Contains(t, text, "| `logs`, `forecast` | Integer minutes or whole-minute duration | `0` | `--timeout 5` or `--timeout 5m` | No timeout |")
	assert.Contains(t, text, "| `trial` | Integer minutes or whole-minute duration | `30` | `--timeout 10` or `--timeout 10m` | No timeout |")
	assert.Equal(t, 2, strings.Count(text, "`--repos`, `--interactive/-i`, `--dry-run`"))
}

func TestEditAndUpgradeHelpScope(t *testing.T) {
	t.Parallel()
	assert.Contains(t, NewEditCommand().Long, "gh aw update --no-merge to replace them with the upstream version")
	assert.Contains(t, NewUpgradeCommand(validateEngineStub).Long, "all Markdown files in the workflow directory (default .github/workflows)")
}

func TestCLIDocsDocumentLogsEpisodeDeliveryOptions(t *testing.T) {
	t.Parallel()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	content, err := os.ReadFile(filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "src", "content", "docs", "setup", "cli.md"))
	require.NoError(t, err)
	text := string(content)
	start := strings.Index(text, "##### `logs episode <run-id-or-url>`")
	require.NotEqual(t, -1, start)
	end := strings.Index(text[start:], "\n#### ")
	require.NotEqual(t, -1, end)
	section := text[start : start+end]
	assert.Contains(t, section, "| `--delivery` |")
	assert.Contains(t, section, "| `--adoption` |")
	assert.Contains(t, section, "| `--adoption-dir` |")
	assert.Contains(t, section, "Requires `--adoption`")
}

func TestCLIDocsDocumentCommandSideEffectsAndDefaults(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "should resolve current test file path")

	docsPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "src", "content", "docs", "setup", "cli.md")
	content, err := os.ReadFile(docsPath)
	require.NoError(t, err, "should read CLI setup docs")
	text := string(content)

	section := func(name, next string) string {
		start := strings.Index(text, "#### `"+name+"`")
		require.NotEqual(t, -1, start, "CLI setup docs should contain the %s section", name)
		end := strings.Index(text[start:], "#### `"+next+"`")
		require.NotEqual(t, -1, end, "CLI setup docs should contain the section after %s", name)
		return strings.Join(strings.Fields(text[start:start+end]), " ")
	}

	fixDocs := section("fix", "format")
	fixHelp := NewFixCommand().Long
	assert.Contains(t, fixHelp, "deprecated .github/aw/schemas/agentic-workflow.json")
	assert.Contains(t, fixHelp, "old template files")
	assert.Contains(t, fixHelp, "legacy files under .github/agents/")
	assert.Contains(t, fixHelp, ".github/aw/upgrade-agentic-workflow.md")
	assert.Contains(t, fixHelp, "instruction-file updates are disabled")
	assert.Contains(t, fixHelp, ".github/skills/agentic-workflows/SKILL.md")
	assert.Contains(t, fixHelp, ".github/agents/agentic-workflows.md")
	for _, path := range []string{
		".github/aw/schemas/agentic-workflow.json",
		"pkg/cli/templates/",
		".github/agents/",
		".github/aw/upgrade-agentic-workflow.md",
		".github/skills/agentic-workflows/SKILL.md",
		".github/agents/agentic-workflows.md",
		".github/agents/agentic-workflows.agent.md",
	} {
		assert.Contains(t, fixDocs, path, "fix docs should describe --write changes to %s", path)
	}
	assert.Contains(t, fixDocs, "Without `--write`, no files are modified.")
	assert.Contains(t, fixDocs, "skipped when instruction-file updates are disabled")

	trialDocs := section("trial", "run")
	trialHelp := NewTrialCommand(func(string) error { return nil })
	deleteHostRepoFlag := trialHelp.Flags().Lookup("delete-host-repo-after")
	require.NotNil(t, deleteHostRepoFlag, "trial command should define --delete-host-repo-after")
	assert.Contains(t, trialHelp.Long, "retained by default")
	assert.Contains(t, deleteHostRepoFlag.Usage, "retained by default")
	assert.Equal(t, "false", deleteHostRepoFlag.DefValue)
	assert.Contains(t, trialDocs, "the host repository is retained after the trial")
	assert.Contains(t, trialDocs, "including an existing repository supplied with `--host-repo`")

	listDocs := section("list", "status")
	t.Setenv("GH_AW_WORKFLOWS_DIR", "")
	listHelp := NewListCommand()
	staleFlag := listHelp.Flags().Lookup("stale")
	require.NotNil(t, staleFlag, "list command should define --stale")
	pathFlag := listHelp.Flags().Lookup("path")
	require.NotNil(t, pathFlag, "list command should define --path")
	assert.Contains(t, staleFlag.Usage, "(local only)")
	assert.Equal(t, "false", staleFlag.DefValue)
	assert.Contains(t, pathFlag.Usage, "remote repository")
	assert.Equal(t, ".github/workflows", pathFlag.DefValue)
	assert.Contains(t, listDocs, "Without `--repo`")
	assert.Contains(t, listDocs, "without GitHub API queries")
	assert.Contains(t, listDocs, "With `--repo`")
	assert.Contains(t, listDocs, "remote workflows directory (default: `$GH_AW_WORKFLOWS_DIR` or `.github/workflows`)")
	assert.Contains(t, listDocs, "The `--stale` filter is local-only")
	assert.NotContains(t, listDocs, "`list` enumerates workflows locally without GitHub API queries.")

	logsDocs := section("logs", "audit")
	logsCommand := NewLogsCommand()
	artifactsFlag := logsCommand.Flags().Lookup("artifacts")
	require.NotNil(t, artifactsFlag, "logs command should define --artifacts")
	assert.Equal(t, "[usage]", artifactsFlag.DefValue)
	logsHelp := logsCommand.Long
	assert.Contains(t, logsHelp, "only the compact usage artifact is downloaded")
	assert.Contains(t, logsDocs, "By default, only the compact usage")
	assert.Contains(t, logsDocs, "`--artifacts` replaces this default")
	assert.Contains(t, logsDocs, "`--artifacts agent`")
	assert.Contains(t, logsDocs, "`--artifacts firewall`")
	assert.Contains(t, logsDocs, "`--artifacts usage,agent`")
	assert.Contains(t, logsDocs, "`--only-dry-run`")
	assert.Contains(t, logsDocs, "deprecated alias for `--only-dry-run`")
	assert.Contains(t, logsDocs, "downloads only agent data")
}

func TestSubcommandListingsUseHyphenBullets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		longDoc string
	}{
		{name: "mcp", longDoc: NewMCPCommand().Long},
		{name: "project", longDoc: NewProjectCommand().Long},
		{name: "secrets", longDoc: NewSecretsCommand().Long},
		{name: "experiments", longDoc: NewExperimentsCommand().Long},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Contains(t, tt.longDoc, "Available subcommands:", "command should document available subcommands")
			assert.NotContains(t, tt.longDoc, "  • ", "subcommand list should use '-' bullet style consistently")
		})
	}
}

func TestSubcommandListingsMatchCobraShortDescriptions(t *testing.T) {
	t.Parallel()
	t.Run("secrets bootstrap", func(t *testing.T) {
		cmd := NewSecretsCommand()
		bootstrapCmd, _, err := cmd.Find([]string{"bootstrap"})
		require.NoError(t, err)
		require.NotNil(t, bootstrapCmd)

		assert.Contains(t, cmd.Long, "  - bootstrap - "+bootstrapCmd.Short)
	})

	t.Run("mcp list-tools", func(t *testing.T) {
		cmd := NewMCPCommand()
		listToolsCmd, _, err := cmd.Find([]string{"list-tools"})
		require.NoError(t, err)
		require.NotNil(t, listToolsCmd)

		assert.Contains(t, cmd.Long, "  - list-tools - "+listToolsCmd.Short)
	})
}

func TestHelpTextUsesStandardEgPunctuation(t *testing.T) {
	t.Parallel()
	assert.Contains(t, coolDownFlagUsage, "(e.g., 7d", "--cool-down help should use e.g., punctuation")
	assert.Contains(t, NewEnvCommand().Long, "(e.g., default_max_turns)", "env help should use e.g., punctuation")
	assert.Contains(t, NewDomainsCommand().Long, "(e.g., \"node\", \"python\", \"github\", \"copilot\")", "domains help should use e.g., punctuation")
	assert.Contains(t, NewChecksCommand().Long, "(e.g., Vercel,", "checks help should use e.g., punctuation")
	assert.Contains(t, NewViewCommand().Long, "(e.g., issues,", "view help should use e.g., punctuation")
	assert.Contains(t, NewExperimentsAnalyzeSubcommand().Long, "e.g., \"my-workflow\"", "experiments analyze help should use e.g., punctuation")
}

func TestHelpTextUsesConsistentFlagDescriptions(t *testing.T) {
	t.Parallel()
	add := NewAddCommand(func(string) error { return nil })
	assert.Contains(t, add.Long, "default \"$GH_AW_WORKFLOWS_DIR\" or \".github/workflows\"")

	assert.NotContains(t, NewValueCommand().Long, "slides")

	value := NewValueCommand()
	assert.Contains(t, value.Long, "Imported evidence never substitutes for native adoption or survival proof.\n\nOne shared pipeline")
	jsonFlag := value.Flags().Lookup("json")
	require.NotNil(t, jsonFlag)
	assert.Equal(t, "Output results in JSON format", jsonFlag.Usage)
}

func TestValueDateFlagAliases(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--start-date", "2026-01-01", "--end-date", "2026-02-01"},
		{"--start", "2026-01-01", "--end", "2026-02-01"},
		{"--start", "2026-01-01", "--end-date", "2026-02-01"},
	} {
		cmd := NewValueCommand()
		require.NoError(t, cmd.ParseFlags(args))
		start, err := cmd.Flags().GetString("start-date")
		require.NoError(t, err)
		end, err := cmd.Flags().GetString("end-date")
		require.NoError(t, err)
		assert.Equal(t, "2026-01-01", start)
		assert.Equal(t, "2026-02-01", end)
		assert.True(t, cmd.Flags().Lookup("start").Hidden)
		assert.True(t, cmd.Flags().Lookup("end").Hidden)
	}

	for _, args := range [][]string{
		{"workflow", "--start-date", "2026-01-01", "--start", "2026-02-01"},
		{"workflow", "--end-date", "2026-02-01", "--end", "2026-03-01"},
	} {
		cmd := NewValueCommand()
		cmd.SetArgs(args)
		require.Error(t, cmd.Execute())
	}
}

func TestConsistencyHelpExamples(t *testing.T) {
	t.Parallel()
	assert.Contains(t, NewFixCommand().Example, "fix --dir custom/workflows # Check")
	assert.Contains(t, NewLogsCommand().Example, "Cross-run security audit report (styled console)")
	assert.Contains(t, NewMCPInspectSubcommand().Long, "tool exposed by `gh aw mcp-server`")
	assert.Contains(t, NewFormatCommand().Long, "written in place")
	assert.Contains(t, NewFixCommand().Short, "dry-run by default")
	assert.Contains(t, NewFormatCommand().Short, "writes by default")
}

func TestCommandExamplesDoNotEndWithTrailingNewline(t *testing.T) {
	t.Parallel()
	logs := NewLogsCommand()
	episode, _, err := logs.Find([]string{"episode"})
	require.NoError(t, err)
	tests := []struct {
		name string
		cmd  *cobra.Command
	}{
		{name: "env", cmd: NewEnvCommand()},
		{name: "env get", cmd: newDefaultsGetCommand()},
		{name: "env update", cmd: newDefaultsUpdateCommand()},
		{name: "graders", cmd: NewGradersCommand()},
		{name: "connectors", cmd: NewConnectorsCommand()},
		{name: "connectors invoke", cmd: newConnectorInvokeCommand()},
		{name: "connectors serve", cmd: newConnectorServeCommand()},
		{name: "logs episode", cmd: episode},
		{name: "sessions", cmd: NewSessionsCommand()},
		{name: "work-queue", cmd: NewWorkCommand()},
		{name: "work-queue replay", cmd: workReplayCommand()},
		{name: "work-queue stats", cmd: workStatsCommand()},
		{name: "work-queue compact", cmd: workCompactCommand()},
		{name: "work-queue state", cmd: workStateCommand()},
		{name: "work-queue inspect", cmd: workInspectCommand()},
		{name: "work-queue tui", cmd: workTUICommand()},
		{name: "work-queue submit-work", cmd: workSubmitCommand()},
		{name: "work-queue submit-graph", cmd: workSubmitGraphCommand()},
		{name: "work-queue cancel-work", cmd: workCancelCommand()},
		{name: "work-queue release", cmd: workReleaseCommand()},
		{name: "work-queue clear", cmd: workClearCommand()},
		{name: "work-queue dispatch", cmd: workDispatchCommandWithRunner(nil)},
		{name: "work-queue graph", cmd: workGraphCommand()},
		{name: "add", cmd: NewAddCommand(func(string) error { return nil })},
		{name: "add-wizard", cmd: NewAddWizardCommand(func(string) error { return nil })},
		{name: "logs", cmd: NewLogsCommand()},
		{name: "trial", cmd: NewTrialCommand(func(string) error { return nil })},
		{name: "mcp add", cmd: NewMCPAddSubcommand()},
		{name: "mcp list", cmd: NewMCPListSubcommand()},
		{name: "mcp inspect", cmd: NewMCPInspectSubcommand()},
		{name: "mcp list-tools", cmd: NewMCPListToolsSubcommand()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotEmpty(t, tt.cmd.Example, "%s command should have examples", tt.name)
			assert.False(t, strings.HasSuffix(tt.cmd.Example, "\n"), "%s command Example should not end with a trailing newline, otherwise help output renders a double blank line before Flags:", tt.name)
		})
	}
}

func TestLegacyNestedGHHelpIsRejected(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		newCmd  func() *cobra.Command
		cmdName string
		args    []string
	}{
		{name: "secrets", newCmd: NewSecretsCommand, cmdName: "secrets", args: []string{"gh", "--help"}},
		{name: "secrets gh with args", newCmd: NewSecretsCommand, cmdName: "secrets", args: []string{"gh", "set", "--help"}},
		{name: "mcp", newCmd: NewMCPCommand, cmdName: "mcp", args: []string{"gh", "--help"}},
		{name: "project", newCmd: NewProjectCommand, cmdName: "project", args: []string{"gh", "--help"}},
		{name: "pr", newCmd: NewPRCommand, cmdName: "pr", args: []string{"gh", "--help"}},
		{name: "env", newCmd: NewEnvCommand, cmdName: "env", args: []string{"gh", "--help"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := tt.newCmd()
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			require.Error(t, err)
			assert.Equal(t, `unknown command "gh" for "gh aw `+tt.cmdName+`"`, err.Error())
		})
	}
}
