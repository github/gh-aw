package workflow

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
)

const commandFailureStatusJob = "command_failure_status"

func usesStartedStatusComment(data *WorkflowData) bool {
	return data.StatusComment != nil && *data.StatusComment && !data.StatusCommentFailureOnly
}

func commandFailureStatusPermissions(data *WorkflowData) *Permissions {
	perms := NewPermissions()
	addEvent := func(event string) {
		switch event {
		case "discussion", "discussion_comment":
			perms.Set(PermissionDiscussions, PermissionWrite)
		default:
			perms.Set(PermissionIssues, PermissionWrite)
		}
	}
	if len(data.Command) > 0 {
		for _, event := range FilterCommentEvents(data.CommandEvents) {
			addEvent(event.EventName)
		}
	}
	if len(data.LabelCommand) > 0 {
		for _, event := range FilterLabelCommandEvents(data.LabelCommandEvents) {
			addEvent(event)
		}
	}
	return perms
}

func (c *Compiler) commandFailureStatusCondition(data *WorkflowData) (string, error) {
	var matches []ConditionNode
	if len(data.Command) > 0 {
		match := BuildNotEquals(
			BuildPropertyAccess("needs.pre_activation.outputs.matched_command"),
			BuildStringLiteral(""),
		)
		if data.CommandCentralized {
			matches = append(matches, BuildAnd(BuildEventTypeEquals("workflow_dispatch"), match))
		} else {
			matches = append(matches, BuildAnd(commandFailureStatusNativeSlashEvents(data), match))
		}
	}
	if len(data.LabelCommand) > 0 {
		if data.LabelCommandDecentralized || data.CommandCentralized {
			// Check the routed label and event in the script rather than evaluating untrusted JSON in a job if.
			matches = append(matches, BuildAnd(BuildEventTypeEquals("workflow_dispatch"), &ExpressionNode{
				Expression: "github.event.inputs != null && github.event.inputs.aw_context != ''",
			}))
		} else {
			labelMatch, err := buildLabelCommandCondition(data.LabelCommand, data.LabelCommandEvents, false)
			if err != nil {
				return "", err
			}
			matches = append(matches, BuildAnd(&ExpressionNode{Expression: "github.event.action == 'labeled' && github.event.label != null"}, labelMatch))
		}
	}
	condition := BuildAnd(
		&ExpressionNode{Expression: "failure() && !cancelled()"},
		BuildDisjunction(false, matches...),
	)
	if _, exists := c.jobManager.GetJob(string(constants.PreActivationJobName)); exists {
		condition = BuildAnd(condition, &ExpressionNode{
			Expression: "needs.pre_activation.result == 'success' && needs.pre_activation.outputs.activated == 'true'",
		})
	}
	return RenderCondition(condition), nil
}

func commandFailureStatusNativeSlashEvents(data *WorkflowData) ConditionNode {
	var events []ConditionNode
	for _, event := range FilterCommentEvents(data.CommandEvents) {
		eventCheck := ConditionNode(BuildEventTypeEquals(GetActualGitHubEventName(event.EventName)))
		if event.IsIssueComment || event.IsPRComment {
			issue := BuildPropertyAccess("github.event.issue")
			pr := BuildPropertyAccess("github.event.issue.pull_request")
			var kind ConditionNode = BuildEquals(pr, BuildNullLiteral())
			if event.IsPRComment {
				kind = BuildNotEquals(pr, BuildNullLiteral())
			}
			eventCheck = BuildAnd(BuildAnd(eventCheck, BuildNotEquals(issue, BuildNullLiteral())), kind)
		}
		events = append(events, eventCheck)
	}
	return BuildDisjunction(false, events...)
}

func (c *Compiler) addCommandFailureStatusJob(data *WorkflowData) error {
	if !data.StatusCommentFailureOnly || data.DryRun {
		return nil
	}
	if _, exists := data.Jobs[commandFailureStatusJob]; exists {
		return errors.New("jobs.command_failure_status is reserved when on.status-comment is failure-only; rename the custom job")
	}
	condition, err := c.commandFailureStatusCondition(data)
	if err != nil {
		return err
	}
	perms := commandFailureStatusPermissions(data)
	jobPerms := NewPermissions()
	jobPerms.Set(PermissionContents, PermissionRead)
	if data.Slices.ActivationCredentials.MayUseGitHubToken() {
		jobPerms.Merge(perms)
	}
	steps := c.generateCheckoutActionsFolder(data)
	setupRef := c.resolveActionReference("./actions/setup", data)
	steps = append(steps, c.generateSetupStepForJob(commandFailureStatusJob, data, setupRef, SetupActionDestination, false, "", "", "")...)
	if app := data.Slices.ActivationCredentials.GitHubApp; app != nil {
		steps = append(steps, c.buildGitHubAppTokenMintStepForJob(
			commandFailureStatusJob, app, perms, "", "",
			"Generate GitHub App token for failure status comment", "activation-app-token",
		)...)
	}
	steps = append(steps,
		"      - name: Post command failure status comment\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
	)
	env := &activationJobBuildContext{data: data}
	addActivationSafeOutputMessagesEnv(env)
	if len(data.LabelCommand) > 0 && (data.LabelCommandDecentralized || data.CommandCentralized) {
		labels, err := json.Marshal(data.LabelCommand)
		if err != nil {
			return err
		}
		events, err := json.Marshal(FilterLabelCommandEvents(data.LabelCommandEvents))
		if err != nil {
			return err
		}
		env.steps = append(env.steps,
			formatYAMLEnv("          ", "GH_AW_FAILURE_STATUS_LABELS", string(labels)),
			formatYAMLEnv("          ", "GH_AW_FAILURE_STATUS_LABEL_EVENTS", string(events)),
		)
	}
	if data.CommandCentralized {
		env.steps = append(env.steps, "          GH_AW_FAILURE_STATUS_MATCHED_COMMAND: ${{ needs.pre_activation.outputs.matched_command }}\n")
	}
	if len(env.steps) > 0 {
		steps = append(steps, "        env:\n")
		steps = append(steps, env.steps...)
	}
	steps = append(steps,
		"        with:\n",
		fmt.Sprintf("          github-token: %s\n", c.resolveActivationToken(data)),
		"          script: |\n",
		generateCommandFailureStatusScript(),
	)
	var environment string
	if activation, ok := c.jobManager.GetJob(string(constants.ActivationJobName)); ok {
		environment = activation.Environment
	}
	// Every other job must have settled, including jobs that run after conclusion.
	return c.jobManager.AddJob(&Job{
		Name:             commandFailureStatusJob,
		DisplayName:      "Command failure status",
		RunsOn:           c.formatFrameworkJobRunsOn(data),
		If:               "${{ " + condition + " }}",
		actionsCondition: true,
		Permissions:      jobPerms.RenderToYAML(),
		Environment:      environment,
		Needs:            sliceutil.SortedKeys(c.jobManager.GetAllJobs()),
		Steps:            steps,
	})
}
