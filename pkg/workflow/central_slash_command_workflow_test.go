//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/stretchr/testify/require"
)

func centralSlashConfig(name string, events ...string) commands.Config {
	return commands.Config{
		Slash: commands.SlashConfig{
			Names:       []string{name},
			Events:      events,
			Centralized: true,
		},
	}
}

func TestGenerateCentralSlashCommandWorkflow_GeneratesWorkflow(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-slash-workflow-test")
	statusComment := activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled}
	t.Setenv("GH_AW_ACTION_MODE", "dev")
	originalVersion := compilerVersion
	originalIsRelease := isReleaseBuild
	t.Cleanup(func() {
		compilerVersion = originalVersion
		isReleaseBuild = originalIsRelease
	})
	SetVersion("c610c2a")
	SetIsRelease(false)

	data := []*WorkflowData{
		{
			WorkflowID: "triage-issue",
			Triggers: TriggerSummary{
				Commands: centralSlashConfig("triage", "issue_comment", "issues"),
				ActivationFeedback: activationfeedback.Config{
					Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
					StatusComment: statusComment,
				},
			},
			Emoji: "🤖",
		},
		{
			WorkflowID: "triage-pr",
			Triggers: TriggerSummary{
				Commands: centralSlashConfig("triage", "pull_request", "pull_request_comment"),
				ActivationFeedback: activationfeedback.Config{
					Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionRocket},
					StatusComment: statusComment,
				},
			},
		},
		{
			WorkflowID: "cloclo",
			Triggers: TriggerSummary{
				Commands: centralSlashConfig("cloclo", "discussion_comment"),
				ActivationFeedback: activationfeedback.Config{
					Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionHeart},
					StatusComment: statusComment,
				},
			},
		},
		{
			WorkflowID: "ci-doctor",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Label: commands.LabelConfig{
						Names:         []string{"ci-doctor"},
						Events:        []string{"pull_request"},
						Decentralized: true,
					},
				},
				ActivationFeedback: activationfeedback.Config{
					Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes},
					StatusComment: statusComment,
				},
			},
			Emoji: "🏷️",
		},
		{
			WorkflowID: "daily-summary",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{
						Names:       []string{"summary"},
						Centralized: false,
					},
				},
			},
			Description: "Summarize recent updates",
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
	}))

	generatedPath := filepath.Join(tmpDir, centralSlashCommandWorkflowFilename)
	content, err := os.ReadFile(generatedPath)
	require.NoError(t, err)
	text := string(content)
	lines := strings.Split(text, "\n")
	require.NotEmpty(t, lines)
	require.Contains(t, lines[0], "# gh-aw-commands: ")
	metadataJSON := strings.TrimPrefix(lines[0], "# gh-aw-commands: ")
	var metadata commandsHeaderMetadata
	require.NoError(t, json.Unmarshal([]byte(metadataJSON), &metadata))
	require.Equal(t, "v1", metadata.PayloadVersion)
	require.Equal(t, "v1", metadata.SchemaVersion)
	require.Equal(t, "dev", metadata.Compiler)
	require.Equal(t, []string{"cloclo", "triage"}, metadata.Commands)
	require.Equal(t, []string{"ci-doctor", "cloclo", "triage-issue", "triage-pr"}, metadata.Workflows)
	require.Contains(t, text, "# Routing summary (sorted):")
	require.Contains(t, text, "#   slash commands:")
	require.Contains(t, text, "#     /cloclo -> cloclo [discussion_comment] reaction=heart")
	require.Contains(t, text, "#     /triage -> triage-issue [issue_comment,issues] reaction=eyes")
	require.Contains(t, text, "#     /triage -> triage-pr [pull_request,pull_request_comment] reaction=rocket")
	require.Contains(t, text, "#   labels:")
	require.Contains(t, text, "#     ci-doctor -> ci-doctor [pull_request] reaction=eyes")

	require.Contains(t, text, "name: \"Agentic Commands\"")
	require.NotContains(t, text, "Compiler version:")
	require.Contains(t, text, "permissions: {}")
	require.Contains(t, text, "runs-on: ubuntu-slim")
	require.Contains(t, text, "timeout-minutes: 15")
	require.Contains(t, text, "    permissions:\n      actions: write # Create or update workflow runs and artifacts.\n      contents: read\n      issues: write # Create or update issues and comments.\n      pull-requests: write # Create or update pull requests and review comments.\n      discussions: write # Create or update discussions and comments.")
	require.Contains(t, text, "      - name: Setup Scripts")
	require.Contains(t, text, "        uses: ./actions/setup")
	require.Contains(t, text, "          destination: ${{ runner.temp }}/gh-aw/actions")
	require.Contains(t, text, "issues:")
	require.Contains(t, text, "issue_comment:")
	require.Contains(t, text, "pull_request:")
	require.Contains(t, text, "discussion_comment:")
	require.Contains(t, routeEnv(t, text)["GH_AW_SLASH_ROUTING"], `"triage":[{"workflow":"triage-issue","events":["issue_comment","issues"],"ai_reaction":"eyes","emoji":"🤖","status_comment":true},{"workflow":"triage-pr","events":["pull_request","pull_request_comment"],"ai_reaction":"rocket","status_comment":true}]`)
	require.Contains(t, routeEnv(t, text)["GH_AW_SLASH_ROUTING"], `"cloclo":[{"workflow":"cloclo","events":["discussion_comment"],"ai_reaction":"heart","status_comment":true}]`)
	require.Contains(t, routeEnv(t, text)["GH_AW_LABEL_ROUTING"], `"ci-doctor":[{"workflow":"ci-doctor","events":["pull_request"],"ai_reaction":"eyes","emoji":"🏷️","status_comment":true}]`)
	require.Contains(t, text, `GH_AW_HELP_COMMANDS`)
	require.Contains(t, routeEnv(t, text)["GH_AW_HELP_COMMANDS"], `"command":"summary","description":"Summarize recent updates","centralized":false,"decentralized":true`)
	require.Contains(t, routeEnv(t, text)["GH_AW_HELP_COMMANDS"], `"command":"triage","centralized":true,"decentralized":false`)
	require.Equal(t, "true", routeEnv(t, text)["GH_AW_HELP_COMMAND_ENABLED"])
	require.Equal(t, "https://github.github.com/gh-aw/reference/command-triggers/", routeEnv(t, text)["GH_AW_SLASH_COMMAND_DOCS_URL"])
	require.Contains(t, text, "GH_AW_LABEL_ROUTING")
	require.Contains(t, text, `require(path.join(actionsDir, 'setup_globals.cjs'))`)
	require.Contains(t, text, `setupGlobals(core, github, context, exec, io, getOctokit);`)
	require.Contains(t, text, `require(path.join(actionsDir, 'route_slash_command.cjs'))`)
	require.NotContains(t, text, `const routeMap = JSON.parse(process.env.GH_AW_SLASH_ROUTING || "{}");`)
	require.NotContains(t, text, `trustedAuthorAssociations`)
	require.NotContains(t, text, `isForkBasedPullRequestEvent`)
	require.NotContains(t, text, `workflow_id: route.workflow + ".lock.yml"`)
}

func TestGenerateCentralSlashCommandWorkflow_PinsSetupActionWithResolver(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-slash-workflow-action-pin-test")
	t.Setenv("GH_AW_ACTION_MODE", "action")
	originalVersion := compilerVersion
	originalIsRelease := isReleaseBuild
	t.Cleanup(func() {
		compilerVersion = originalVersion
		isReleaseBuild = originalIsRelease
	})
	SetVersion("v1.2.3")
	SetIsRelease(true)

	const setupSHA = "0123456789abcdef0123456789abcdef01234567"
	cache := actioncache.NewActionCache(tmpDir)
	require.True(t, cache.Set("github/gh-aw-actions/setup", "v1.2.3", setupSHA))
	resolver := actioncache.NewActionResolver(cache)
	data := []*WorkflowData{
		{
			WorkflowID: "without-resolver",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("triage", "issue_comment")},
		},
		{
			WorkflowID: "with-resolver",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("triage", "pull_request_comment")},
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
		Resolver:    resolver,
	}))
	content, err := os.ReadFile(filepath.Join(tmpDir, centralSlashCommandWorkflowFilename))
	require.NoError(t, err)
	text := string(content)
	require.Contains(t, text, "        uses: github/gh-aw-actions/setup@"+setupSHA+" # v1.2.3")
	require.NotContains(t, text, "        uses: github/gh-aw-actions/setup@v1.2.3")
}

func TestGenerateCentralSlashCommandWorkflow_DeletesWhenUnused(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-slash-workflow-delete-test")
	generatedPath := filepath.Join(tmpDir, centralSlashCommandWorkflowFilename)
	require.NoError(t, os.WriteFile(generatedPath, []byte("stale"), 0644))

	data := []*WorkflowData{
		{
			WorkflowID: "regular",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{
						Names:       []string{"regular"},
						Events:      []string{"issue_comment"},
						Centralized: false,
					},
				},
			},
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
	}))
	_, err := os.Stat(generatedPath)
	require.Error(t, err)
	require.True(t, os.IsNotExist(err))
}

func TestGenerateCentralSlashCommandWorkflow_GeneratesForDecentralizedLabelsOnly(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-label-workflow-test")
	data := []*WorkflowData{
		{
			WorkflowID: "ci-doctor",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Label: commands.LabelConfig{
						Names:         []string{"ci-doctor"},
						Events:        []string{"pull_request"},
						Decentralized: true,
					},
				},
			},
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
	}))
	content, err := os.ReadFile(filepath.Join(tmpDir, centralSlashCommandWorkflowFilename))
	require.NoError(t, err)
	text := string(content)
	require.Contains(t, text, "GH_AW_LABEL_ROUTING")
	require.Contains(t, routeEnv(t, text)["GH_AW_LABEL_ROUTING"], `"ci-doctor":[{"workflow":"ci-doctor","events":["pull_request"]}]`)
	require.Contains(t, text, "pull_request:")
	require.Contains(t, text, "types: [labeled]")
	require.Contains(t, text, "#   slash commands:")
	require.Contains(t, text, "#     (none)")
	require.Contains(t, text, "#   labels:")
	require.Contains(t, text, "#     ci-doctor -> ci-doctor [pull_request]")
}

func TestGenerateCentralSlashCommandWorkflow_IncludesPullRequestsPermissionForIssueCommentRoutes(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-slash-workflow-issue-comment-perms")
	data := []*WorkflowData{
		{
			WorkflowID: "triage",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("triage", "issue_comment")},
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
	}))
	content, err := os.ReadFile(filepath.Join(tmpDir, centralSlashCommandWorkflowFilename))
	require.NoError(t, err)
	text := string(content)
	require.Contains(t, text, "issue_comment:")
	require.Contains(t, text, "pull-requests: write")
}

func TestCollectCentralLabelCommandRoutes_IncludesSlashCentralizedLabelCommands(t *testing.T) {
	data := []*WorkflowData{
		{
			WorkflowID: "triage",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{
						Names:       []string{"triage"},
						Events:      []string{"issue_comment"},
						Centralized: true,
					},
					Label: commands.LabelConfig{
						Names:  []string{"triage"},
						Events: []string{"issues"},
					},
				},
				ActivationFeedback: activationfeedback.Config{Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes}},
			},
		},
	}

	_, labelRoutesByCommand, mergedEvents := collectCentralCommandRoutes(CommandWorkflowInputs(data))
	require.Equal(t, []slashCommandRoute{
		{Workflow: "triage", Events: []string{"issues"}, AIReaction: "eyes"},
	}, labelRoutesByCommand["triage"])
	require.ElementsMatch(t, []string{"labeled"}, typeSetKeys(mergedEvents["issues"]))
}

func TestRemoveIfExists(t *testing.T) {
	tmpDir := testutil.TempDir(t, "remove-if-exists-test")
	existingPath := filepath.Join(tmpDir, "existing.txt")
	missingPath := filepath.Join(tmpDir, "missing.txt")

	require.NoError(t, os.WriteFile(existingPath, []byte("content"), 0644))
	require.NoError(t, removeIfExists(existingPath))
	_, err := os.Stat(existingPath)
	require.Error(t, err)
	require.True(t, os.IsNotExist(err))

	require.NoError(t, removeIfExists(missingPath))
}

func TestCollectCentralSlashCommandRoutes_UnionizesMergedEvents(t *testing.T) {
	data := []*WorkflowData{
		{
			WorkflowID: "triage-issue",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("triage", "issues", "issue_comment")},
		},
		{
			WorkflowID: "triage-pr",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("triage", "pull_request", "pull_request_comment")},
		},
		{
			WorkflowID: "non-centralized",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{
						Names:       []string{"triage"},
						Events:      []string{"discussion"},
						Centralized: false,
					},
				},
			},
		},
	}

	routesByCommand, mergedEvents := collectCentralSlashCommandRoutes(CommandWorkflowInputs(data))

	require.Equal(t, []slashCommandRoute{
		{Workflow: "triage-issue", Events: []string{"issue_comment", "issues"}},
		{Workflow: "triage-pr", Events: []string{"pull_request", "pull_request_comment"}},
	}, routesByCommand["triage"])

	require.ElementsMatch(t, []string{"opened", "edited", "reopened"}, typeSetKeys(mergedEvents["issues"]))
	require.ElementsMatch(t, []string{"created", "edited"}, typeSetKeys(mergedEvents["issue_comment"]))
	require.ElementsMatch(t, []string{"opened", "edited", "reopened"}, typeSetKeys(mergedEvents["pull_request"]))
	require.NotContains(t, mergedEvents, "discussion")
}

func TestCollectCentralSlashCommandRoutes_RespectsFeedbackEventTargets(t *testing.T) {
	data := []*WorkflowData{
		{
			WorkflowID: "split-feedback",
			Triggers: TriggerSummary{
				Commands: centralSlashConfig("triage", "issue_comment", "pull_request_comment"),
				ActivationFeedback: activationfeedback.Config{
					Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionEyes, PullRequestsDisabled: true},
					StatusComment: activationfeedback.StatusCommentConfig{
						Mode:           activationfeedback.StatusCommentEnabled,
						IssuesDisabled: true,
					},
				},
			},
		},
		{
			WorkflowID: "pr-only-disabled",
			Triggers: TriggerSummary{
				Commands: centralSlashConfig("triage", "pull_request_comment"),
				ActivationFeedback: activationfeedback.Config{
					Reaction: activationfeedback.ReactionConfig{Type: activationfeedback.ReactionRocket, PullRequestsDisabled: true},
					StatusComment: activationfeedback.StatusCommentConfig{
						Mode:                 activationfeedback.StatusCommentEnabled,
						PullRequestsDisabled: true,
					},
				},
			},
		},
		{
			WorkflowID: "discussion-enabled",
			Triggers: TriggerSummary{
				Commands: centralSlashConfig("triage", "discussion_comment"),
				ActivationFeedback: activationfeedback.Config{
					Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionHeart},
					StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
				},
			},
		},
		{
			WorkflowID: "none-reaction",
			Triggers: TriggerSummary{
				Commands: centralSlashConfig("triage", "issue_comment"),
				ActivationFeedback: activationfeedback.Config{
					Reaction:      activationfeedback.ReactionConfig{Type: activationfeedback.ReactionNone},
					StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
				},
			},
		},
	}

	routesByCommand, _ := collectCentralSlashCommandRoutes(CommandWorkflowInputs(data))
	require.Len(t, routesByCommand["triage"], 5)
	routeReactions := map[string][]string{}
	for _, route := range routesByCommand["triage"] {
		routeReactions[route.Workflow] = append(routeReactions[route.Workflow], route.AIReaction+"|"+strconv.FormatBool(route.StatusComment)+"|"+strings.Join(route.Events, ","))
	}
	require.ElementsMatch(t, []string{"eyes|false|issue_comment", "|true|pull_request_comment"}, routeReactions["split-feedback"])
	require.Equal(t, []string{"|false|pull_request_comment"}, routeReactions["pr-only-disabled"])
	require.Equal(t, []string{"heart|true|discussion_comment"}, routeReactions["discussion-enabled"])
	require.Equal(t, []string{"|true|issue_comment"}, routeReactions["none-reaction"])
}

func TestGenerateCentralSlashCommandWorkflow_UsesCentralizedRunsOnResolution(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-slash-workflow-runs-on-test")
	data := []*WorkflowData{
		{
			WorkflowID: "one",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("one", "issue_comment")},
			RunsOnSlim: "ubuntu-latest",
		},
		{
			WorkflowID:  "two",
			Triggers:    TriggerSummary{Commands: centralSlashConfig("two", "issue_comment")},
			SafeOutputs: &SafeOutputsConfig{RunsOn: "self-hosted"},
		},
		{
			WorkflowID:  "three",
			Triggers:    TriggerSummary{Commands: centralSlashConfig("three", "issue_comment")},
			SafeOutputs: &SafeOutputsConfig{RunsOn: "self-hosted"},
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
	}))
	content, err := os.ReadFile(filepath.Join(tmpDir, centralSlashCommandWorkflowFilename))
	require.NoError(t, err)
	require.Contains(t, string(content), "runs-on: self-hosted")
}

func TestCentralRunnerValue(t *testing.T) {
	tests := []struct {
		name   string
		runsOn any
		want   string
	}{
		{
			name:   "plain label",
			runsOn: "ubuntu-latest",
			want:   "ubuntu-latest",
		},
		{
			name:   "rendered string snippet",
			runsOn: "self-hosted",
			want:   "self-hosted",
		},
		{
			name:   "rendered array snippet",
			runsOn: []any{"self-hosted", "linux"},
			want:   "\n      - self-hosted\n      - linux",
		},
		{
			name:   "rendered object snippet",
			runsOn: map[string]any{"group": "runner-group", "labels": []any{"linux"}},
			want:   "\n      group: runner-group\n      labels:\n        - linux",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := centralRunnerValue(tt.runsOn)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestBuildCommandsHeaderMetadata_UsesReleaseVersionOnlyForReleaseBuilds(t *testing.T) {
	originalVersion := compilerVersion
	originalIsRelease := isReleaseBuild
	t.Cleanup(func() {
		compilerVersion = originalVersion
		isReleaseBuild = originalIsRelease
	})

	routesByCommand := map[string][]slashCommandRoute{
		"triage": {
			{Workflow: "triage-issue", Events: []string{"issues"}},
		},
	}

	SetVersion("abc1234")
	SetIsRelease(false)
	metadata := buildCommandsHeaderMetadata(routesByCommand, nil)
	require.Equal(t, "dev", metadata.Compiler)

	SetVersion("v1.2.3")
	SetIsRelease(true)
	metadata = buildCommandsHeaderMetadata(routesByCommand, nil)
	require.Equal(t, "v1.2.3", metadata.Compiler)
}

func TestGenerateCentralSlashCommandWorkflow_DisablesHelpCommandViaRepoConfig(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-slash-workflow-help-config-test")
	disabled := false
	data := []*WorkflowData{
		{
			WorkflowID: "triage",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("triage", "issue_comment")},
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
		RepoConfig:  &RepoConfig{HelpCommand: &disabled},
	}))
	content, err := os.ReadFile(filepath.Join(tmpDir, centralSlashCommandWorkflowFilename))
	require.NoError(t, err)
	require.Equal(t, "false", routeEnv(t, string(content))["GH_AW_HELP_COMMAND_ENABLED"])
}

func TestBuildHelpCommandEntries(t *testing.T) {
	data := []*WorkflowData{
		{
			WorkflowID: "triage",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{Names: []string{"triage", "helpful"}, Centralized: true},
				},
			},
			Description: "Triage work items",
		},
		{
			WorkflowID: "triage-inline",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{Names: []string{"triage"}, Centralized: false},
				},
			},
		},
		{
			WorkflowID: "summary",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Slash: commands.SlashConfig{Names: []string{"summary"}, Centralized: false},
				},
			},
			Description: "Summarize latest updates",
		},
		{
			WorkflowID: "label-triage",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Label: commands.LabelConfig{Names: []string{"triage-label", "urgent"}},
				},
			},
			Description: "Triage via label",
		},
		{
			WorkflowID: "label-duplicate",
			Triggers: TriggerSummary{
				Commands: commands.Config{
					Label: commands.LabelConfig{Names: []string{"triage-label"}},
				},
			},
		},
	}

	require.Equal(t, []helpCommandEntry{
		{Command: "helpful", Description: "Triage work items", Centralized: true, SourceFile: "triage"},
		{Command: "summary", Description: "Summarize latest updates", Decentralized: true, SourceFile: "summary"},
		{Command: "triage", Description: "Triage work items", Centralized: true, Decentralized: true, SourceFile: "triage"},
		{Command: "triage-label", Description: "Triage via label", Label: true, SourceFile: "label-triage"},
		{Command: "urgent", Description: "Triage via label", Label: true, SourceFile: "label-triage"},
	}, buildHelpCommandEntries(CommandWorkflowInputs(data)))
}

func TestBuildHelpCommandEntries_ConflictingDescriptions(t *testing.T) {
	// Two workflows register the same command with different descriptions — first-wins.
	data := []*WorkflowData{
		{
			WorkflowID:  "deploy-a",
			Triggers:    TriggerSummary{Commands: centralSlashConfig("deploy")},
			Description: "Deploy service A",
		},
		{
			WorkflowID:  "deploy-b",
			Triggers:    TriggerSummary{Commands: centralSlashConfig("deploy")},
			Description: "Deploy service B",
		},
	}
	entries := buildHelpCommandEntries(CommandWorkflowInputs(data))
	require.Len(t, entries, 1)
	require.Equal(t, "Deploy service A", entries[0].Description, "first description should win on conflict")
	require.Equal(t, "deploy-a", entries[0].SourceFile, "source file should be from first workflow")
}

func TestBuildHelpCommandEntries_ReservedHelpCommandName(t *testing.T) {
	// The 'help' command name is reserved for the builtin handler; it should still be
	// included in entries so the metadata accurately reflects the registered commands.
	data := []*WorkflowData{
		{WorkflowID: "custom-help", Triggers: TriggerSummary{Commands: centralSlashConfig("help")}},
	}
	entries := buildHelpCommandEntries(CommandWorkflowInputs(data))
	require.Len(t, entries, 1)
	require.Equal(t, "help", entries[0].Command)
}

func typeSetKeys(typeSet map[string]struct{}) []string {
	out := make([]string, 0, len(typeSet))
	for key := range typeSet {
		out = append(out, key)
	}
	return out
}

func TestGenerateCentralSlashCommandWorkflow_CheckoutDoesNotPersistCredentials(t *testing.T) {
	tmpDir := testutil.TempDir(t, "central-slash-workflow-persist-creds")
	data := []*WorkflowData{
		{
			WorkflowID: "triage",
			Triggers:   TriggerSummary{Commands: centralSlashConfig("triage", "issue_comment")},
		},
	}

	require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
		Inputs:      CommandWorkflowInputs(data),
		WorkflowDir: tmpDir,
	}))
	content, err := os.ReadFile(filepath.Join(tmpDir, centralSlashCommandWorkflowFilename))
	require.NoError(t, err)
	text := string(content)

	require.Contains(t, text, "      - name: Checkout repository\n        uses: "+getActionPin("actions/checkout")+"\n        with:\n          persist-credentials: false\n")
	require.NotContains(t, text, "persist-credentials: true")
}

func TestBatchCompileAndCentralSlashCommandSharePinsAndWarnings(t *testing.T) {
	tmpDir := testutil.TempDir(t, "batch-compile-central-slash-shared-pins")
	t.Setenv("GH_AW_ACTION_MODE", "action")
	originalVersion := compilerVersion
	originalIsRelease := isReleaseBuild
	t.Cleanup(func() {
		compilerVersion = originalVersion
		isReleaseBuild = originalIsRelease
	})
	SetVersion("v1.2.3")
	SetIsRelease(true)

	workflowsDir := filepath.Join(tmpDir, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))

	const setupSHA = "0123456789abcdef0123456789abcdef01234567"
	const mirrorCheckoutSHA = "1111111111111111111111111111111111111111"
	const githubScriptSHA = "2222222222222222222222222222222222222222"
	checkoutKey := "actions/checkout@" + latestActionVersionForRepo(t, "actions/checkout")
	repoConfig := &RepoConfig{
		ActionPins: map[string]string{
			checkoutKey: "mirror/checkout@v9",
		},
	}

	awJSON, err := json.Marshal(map[string]any{
		"action_pins": repoConfig.ActionPins,
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, RepoConfigFileName), awJSON, 0o600))

	wfContent := func(name, cmd string) string {
		return "---\nname: " + name + "\non:\n  slash_command:\n    name: " + cmd + "\n    strategy: centralized\nengine: copilot\n---\n\nRun " + cmd + ".\n"
	}
	wf1Path := filepath.Join(workflowsDir, "wf-one.md")
	wf2Path := filepath.Join(workflowsDir, "wf-two.md")
	require.NoError(t, os.WriteFile(wf1Path, []byte(wfContent("Workflow One", "one")), 0o600))
	require.NoError(t, os.WriteFile(wf2Path, []byte(wfContent("Workflow Two", "two")), 0o600))

	compiler := NewCompiler(WithVersion("v1.2.3"))
	compiler.gitRoot = tmpDir
	compiler.actionMode = ActionModeAction
	compiler.skipValidation = true
	cache := compiler.GetSharedActionCache()
	require.True(t, cache.Set("github/gh-aw-actions/setup", "v1.2.3", setupSHA))
	require.True(t, cache.Set("mirror/checkout", "v9", mirrorCheckoutSHA))
	require.True(t, cache.Set("actions/github-script", "v999.0.0", githubScriptSHA))

	var workflowDataList []*WorkflowData
	stderr := captureStderrOutput(t, func() {
		for _, wfPath := range []string{wf1Path, wf2Path} {
			data, parseErr := compiler.ParseWorkflowFile(wfPath)
			require.NoError(t, parseErr)
			require.NoError(t, compiler.CompileWorkflowData(data, wfPath))
			workflowDataList = append(workflowDataList, data)
		}

		require.NoError(t, GenerateCentralSlashCommandWorkflow(context.Background(), GenerateCentralSlashCommandWorkflowOptions{
			Inputs:      CommandWorkflowInputs(workflowDataList),
			WorkflowDir: workflowsDir,
			RepoConfig:  repoConfig,
			Resolver:    compiler.GetSharedActionResolver(),
			PinWarnings: compiler.GetSharedActionPinWarnings(),
		}))
	})

	// Both compiled workflows and the centralized slash-command workflow reuse the
	// cached setup and mapped checkout pins from the compiler's shared cache/resolver.
	for _, lockPath := range []string{
		filepath.Join(workflowsDir, "wf-one.lock.yml"),
		filepath.Join(workflowsDir, "wf-two.lock.yml"),
		filepath.Join(workflowsDir, centralSlashCommandWorkflowFilename),
	} {
		raw, readErr := os.ReadFile(lockPath)
		require.NoError(t, readErr, lockPath)
		text := string(raw)
		require.Contains(t, text, "github/gh-aw-actions/setup@"+setupSHA+" # v1.2.3", lockPath)
		require.Contains(t, text, "mirror/checkout@"+mirrorCheckoutSHA, lockPath)
		require.Contains(t, text, "actions/github-script@"+githubScriptSHA+" # v999.0.0", lockPath)
	}

	// The action-pin mapping notice is deduplicated once across both workflows and the
	// standalone centralized slash-command workflow generator.
	require.Equal(t, 1, strings.Count(stderr, "Action pin mapping applied: "+checkoutKey+" →"), stderr)
}
