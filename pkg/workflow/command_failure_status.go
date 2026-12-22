package workflow

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

const commandFailureStatusJob = "command_failure_status"

func commandFailureStatusPermissions(data *WorkflowData) *Permissions {
	perms := permissions.New()
	addEvent := func(event string) {
		switch event {
		case "discussion", "discussion_comment":
			perms.Set(PermissionDiscussions, PermissionWrite)
		default:
			perms.Set(PermissionIssues, PermissionWrite)
		}
	}
	cmds := data.Triggers.Commands
	if cmds.Slash.Enabled() {
		for _, event := range FilterCommentEvents(cmds.Slash.Events) {
			addEvent(event.EventName)
		}
	}
	if cmds.Label.Enabled() {
		for _, event := range FilterLabelCommandEvents(cmds.Label.Events) {
			addEvent(event)
		}
	}
	return perms
}

func commandFailureStatusCondition(jobs *JobManager, data *WorkflowData) (string, error) {
	cmds := data.Triggers.Commands
	var matches []conditions.ConditionNode
	if cmds.Slash.Enabled() {
		match := BuildNotEquals(
			BuildPropertyAccess("needs.pre_activation.outputs.matched_command"),
			BuildStringLiteral(""),
		)
		if cmds.Slash.Centralized {
			matches = append(matches, BuildAnd(BuildEventTypeEquals("workflow_dispatch"), match))
		} else {
			matches = append(matches, BuildAnd(commandFailureStatusNativeSlashEvents(data), match))
		}
	}
	if cmds.Label.Enabled() {
		if cmds.Label.Decentralized || cmds.Slash.Centralized {
			// Check the routed label and event in the script rather than evaluating untrusted JSON in a job if.
			matches = append(matches, BuildAnd(BuildEventTypeEquals("workflow_dispatch"), &conditions.ExpressionNode{
				Expression: "github.event.inputs != null && github.event.inputs.aw_context != ''",
			}))
		} else {
			labelMatch, err := buildLabelCommandCondition(cmds.Label.Names, cmds.Label.Events, false)
			if err != nil {
				return "", err
			}
			matches = append(matches, BuildAnd(&conditions.ExpressionNode{Expression: "github.event.action == 'labeled' && github.event.label != null"}, labelMatch))
		}
	}
	condition := BuildAnd(
		&conditions.ExpressionNode{Expression: "failure() && !cancelled()"},
		BuildDisjunction(false, matches...),
	)
	if _, exists := jobs.GetJob(string(constants.PreActivationJobName)); exists {
		condition = BuildAnd(condition, &conditions.ExpressionNode{
			Expression: "needs.pre_activation.result == 'success' && needs.pre_activation.outputs.activated == 'true'",
		})
	}
	return RenderCondition(condition), nil
}

func commandFailureStatusNativeSlashEvents(data *WorkflowData) conditions.ConditionNode {
	var events []conditions.ConditionNode
	for _, event := range FilterCommentEvents(data.Triggers.Commands.Slash.Events) {
		eventCheck := conditions.ConditionNode(BuildEventTypeEquals(GetActualGitHubEventName(event.EventName)))
		if event.IsIssueComment || event.IsPRComment {
			issue := BuildPropertyAccess("github.event.issue")
			pr := BuildPropertyAccess("github.event.issue.pull_request")
			var kind conditions.ConditionNode = BuildEquals(pr, BuildNullLiteral())
			if event.IsPRComment {
				kind = BuildNotEquals(pr, BuildNullLiteral())
			}
			eventCheck = BuildAnd(BuildAnd(eventCheck, BuildNotEquals(issue, BuildNullLiteral())), kind)
		}
		events = append(events, eventCheck)
	}
	return BuildDisjunction(false, events...)
}

func (c *compilation) addCommandFailureStatusJob(jobs *JobManager, data *WorkflowData) error {
	if !data.Triggers.ActivationFeedback.StatusComment.FailureOnly() {
		return nil
	}
	if _, exists := data.Jobs[commandFailureStatusJob]; exists {
		return errors.New("jobs.command_failure_status is reserved when on.status-comment is failure-only; rename the custom job")
	}
	condition, err := commandFailureStatusCondition(jobs, data)
	if err != nil {
		return err
	}
	checkout := c.generateCheckoutActionsFolder(data)
	setupRef := c.resolveActionReference("./actions/setup", data)
	setup := c.generateSetupStepForJob(checkout, commandFailureStatusJob, data, setupRef, SetupActionDestination, false, "", "", "")
	var environment string
	if activation, ok := jobs.GetJob(string(constants.ActivationJobName)); ok {
		environment = activation.Environment
	}

	placement := stateJobPlacement{runsOn: c.formatFrameworkJobRunsOn(data), environment: environment}
	// Every other job must have settled, including jobs that run after conclusion.
	needs := sliceutil.SortedKeys(jobs.GetAllJobs())
	job, origins, err := buildCommandFailureStatusJob(c.jobRefs(), setup, placement, data, condition, needs)
	if err != nil {
		return err
	}
	c.compileState.wildcardAppTokenSteps.merge(origins)
	return jobs.AddJob(job)
}

func buildCommandFailureStatusJob(refs jobActionRefs, setup setupResult, placement stateJobPlacement, data *WorkflowData, condition string, needs []string) (*Job, appTokenOrigins, error) {
	var origins appTokenOrigins
	perms := commandFailureStatusPermissions(data)
	jobPerms := permissions.New()
	jobPerms.Set(PermissionContents, PermissionRead)
	if data.Triggers.ActivationCredentials.MayUseGitHubToken() {
		jobPerms.Merge(perms)
	}
	steps := setup.steps
	if app := data.Triggers.ActivationCredentials.GitHubApp; app != nil {
		steps = append(steps, refs.mint(&origins, commandFailureStatusJob, app, perms, appTokenMintOptions{
			name: "Generate GitHub App token for failure status comment", id: "activation-app-token",
		})...)
	}
	steps = append(steps,
		"      - name: Post command failure status comment\n",
		fmt.Sprintf("        uses: %s\n", refs.Pin("actions/github-script")),
	)
	env := &activationJobBuildContext{data: data}
	addActivationSafeOutputMessagesEnv(env)
	cmds := data.Triggers.Commands
	if cmds.Label.Enabled() && (cmds.Label.Decentralized || cmds.Slash.Centralized) {
		labels, err := json.Marshal(cmds.Label.Names)
		if err != nil {
			return nil, nil, err
		}
		events, err := json.Marshal(FilterLabelCommandEvents(cmds.Label.Events))
		if err != nil {
			return nil, nil, err
		}
		env.steps = append(env.steps,
			formatYAMLEnv("          ", "GH_AW_FAILURE_STATUS_LABELS", string(labels)),
			formatYAMLEnv("          ", "GH_AW_FAILURE_STATUS_LABEL_EVENTS", string(events)),
		)
	}
	if cmds.Slash.Centralized {
		env.steps = append(env.steps, "          GH_AW_FAILURE_STATUS_MATCHED_COMMAND: ${{ needs.pre_activation.outputs.matched_command }}\n")
	}
	if len(env.steps) > 0 {
		steps = append(steps, "        env:\n")
		steps = append(steps, env.steps...)
	}
	steps = append(steps,
		"        with:\n",
		fmt.Sprintf("          github-token: %s\n", resolveActivationToken(data)),
		"          script: |\n",
		generateCommandFailureStatusScript(),
	)
	return &Job{
		Name:             commandFailureStatusJob,
		DisplayName:      "Command failure status",
		RunsOn:           placement.runsOn,
		If:               "${{ " + condition + " }}",
		actionsCondition: true,
		Permissions:      jobPerms,
		Environment:      placement.environment,
		Needs:            needs,
		steps:            jobsteps.LegacyText(steps, nil),
		setup:            setup.requirements,
	}, origins, nil
}
