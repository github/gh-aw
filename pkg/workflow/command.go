package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var commandLog = logger.New("workflow:command")

func isWildcardCommandName(commandName string) bool {
	return len(commandName) > 1 && strings.HasSuffix(commandName, "*")
}

// buildEventAwareCommandCondition creates a condition that only applies command checks to comment-related events
// commandNames: list of command names that can trigger this workflow
// commandEvents: list of event identifiers where command should be active (nil = all events)
func buildEventAwareCommandCondition(commandNames []string, commandEvents []string, hasOtherEvents bool) (conditions.ConditionNode, error) {
	commandLog.Printf("Building event-aware command condition: commands=%v, event_count=%d, has_other_events=%t",
		commandNames, len(commandEvents), hasOtherEvents)

	if len(commandNames) == 0 {
		return nil, errors.New("no command names provided")
	}

	// Get the filtered events where command should be active
	filteredEvents := FilterCommentEvents(commandEvents)
	eventNames := GetCommentEventNames(filteredEvents)
	commandLog.Printf("Filtered command events: commands=%v, filtered_count=%d", commandNames, len(eventNames))

	// Build command checks for different content sources based on filtered events
	var commandChecks []conditions.ConditionNode

	// Check which events are enabled
	hasIssues := slices.Contains(eventNames, "issues")
	hasIssueComment := slices.Contains(eventNames, "issue_comment")
	hasPRComment := slices.Contains(eventNames, "pull_request_comment")
	hasPR := slices.Contains(eventNames, "pull_request")
	hasPRReview := slices.Contains(eventNames, "pull_request_review_comment")
	hasDiscussion := slices.Contains(eventNames, "discussion")
	hasDiscussionComment := slices.Contains(eventNames, "discussion_comment")

	// Helper function to build OR condition for multiple command checks
	// Uses strict matching: command at start of line only
	buildMultiCommandCheck := func(bodyAccessor string) conditions.ConditionNode {
		var commandOrChecks []conditions.ConditionNode
		for _, commandName := range commandNames {
			if isWildcardCommandName(commandName) {
				commandPrefix := "/" + strings.TrimSuffix(commandName, "*")
				commandOrChecks = append(commandOrChecks, BuildFunctionCall("startsWith",
					BuildPropertyAccess(bodyAccessor),
					BuildStringLiteral(commandPrefix),
				))
				continue
			}

			commandText := "/" + commandName
			commandWithSpace := fmt.Sprintf("/%s ", commandName)
			commandWithNewline := fmt.Sprintf("/%s\n", commandName)
			// Covers both "\r\n" (CRLF, as used by the GitHub web editor) and a bare "\r"
			commandWithCR := fmt.Sprintf("/%s\r", commandName)

			// Check for exact match (command without arguments)
			exactMatch := BuildEquals(
				BuildPropertyAccess(bodyAccessor),
				BuildStringLiteral(commandText),
			)

			// Check for command with arguments (starts with "/<command> ")
			startsWithMatch := BuildFunctionCall("startsWith",
				BuildPropertyAccess(bodyAccessor),
				BuildStringLiteral(commandWithSpace),
			)

			// Check for command followed by a newline (e.g. bot comments that append metadata after the command)
			startsWithNewlineMatch := BuildFunctionCall("startsWith",
				BuildPropertyAccess(bodyAccessor),
				BuildStringLiteral(commandWithNewline),
			)

			// Check for command followed by a carriage return (CRLF line endings, e.g. GitHub web editor)
			startsWithCRMatch := BuildFunctionCall("startsWith",
				BuildPropertyAccess(bodyAccessor),
				BuildStringLiteral(commandWithCR),
			)

			// Combine: exact match OR starts with space OR starts with newline OR starts with carriage return
			commandCheck := &conditions.OrNode{
				Left: &conditions.OrNode{
					Left: &conditions.OrNode{
						Left:  startsWithMatch,
						Right: startsWithNewlineMatch,
					},
					Right: startsWithCRMatch,
				},
				Right: exactMatch,
			}

			commandOrChecks = append(commandOrChecks, commandCheck)
		}
		// If only one command, return it directly; otherwise combine with OR
		if len(commandOrChecks) == 1 {
			return commandOrChecks[0]
		}
		return BuildDisjunction(false, commandOrChecks...)
	}

	if hasIssues {
		// issues event - check github.event.issue.body only when event is 'issues'
		issueBodyCheck := &conditions.AndNode{
			Left:  BuildEventTypeEquals("issues"),
			Right: buildMultiCommandCheck("github.event.issue.body"),
		}
		commandChecks = append(commandChecks, issueBodyCheck)
	}

	if hasIssueComment {
		// issue_comment event only on issues (not PRs)
		commentBodyCheck := &conditions.AndNode{
			Left: BuildEventTypeEquals("issue_comment"),
			Right: &conditions.AndNode{
				Left: buildMultiCommandCheck("github.event.comment.body"),
				Right: BuildEquals(
					BuildPropertyAccess("github.event.issue.pull_request"),
					BuildNullLiteral(),
				),
			},
		}
		commandChecks = append(commandChecks, commentBodyCheck)
	}

	if hasPRComment {
		// pull_request_comment event only on PRs
		prCommentBodyCheck := &conditions.AndNode{
			Left: BuildEventTypeEquals("issue_comment"),
			Right: &conditions.AndNode{
				Left: buildMultiCommandCheck("github.event.comment.body"),
				Right: BuildNotEquals(
					BuildPropertyAccess("github.event.issue.pull_request"),
					BuildNullLiteral(),
				),
			},
		}
		commandChecks = append(commandChecks, prCommentBodyCheck)
	}

	if hasPRReview {
		// pull_request_review_comment uses github.event.comment.body
		reviewCommentBodyCheck := &conditions.AndNode{
			Left:  BuildEventTypeEquals("pull_request_review_comment"),
			Right: buildMultiCommandCheck("github.event.comment.body"),
		}
		commandChecks = append(commandChecks, reviewCommentBodyCheck)
	}

	if hasPR {
		// pull_request event - check github.event.pull_request.body
		prBodyCheck := &conditions.AndNode{
			Left:  BuildEventTypeEquals("pull_request"),
			Right: buildMultiCommandCheck("github.event.pull_request.body"),
		}
		commandChecks = append(commandChecks, prBodyCheck)
	}

	if hasDiscussion {
		// discussion event - check github.event.discussion.body
		discussionBodyCheck := &conditions.AndNode{
			Left:  BuildEventTypeEquals("discussion"),
			Right: buildMultiCommandCheck("github.event.discussion.body"),
		}
		commandChecks = append(commandChecks, discussionBodyCheck)
	}

	if hasDiscussionComment {
		// discussion_comment event - check github.event.comment.body
		discussionCommentBodyCheck := &conditions.AndNode{
			Left:  BuildEventTypeEquals("discussion_comment"),
			Right: buildMultiCommandCheck("github.event.comment.body"),
		}
		commandChecks = append(commandChecks, discussionCommentBodyCheck)
	}

	// Combine all command checks with OR
	var commandCondition conditions.ConditionNode
	if len(commandChecks) == 0 {
		// No events enabled - this indicates a configuration error
		return nil, fmt.Errorf("no valid comment events specified for commands %v - at least one event must be enabled", commandNames)
	}
	commandLog.Printf("Built %d command check(s) for commands: %v", len(commandChecks), commandNames)
	commandCondition = BuildDisjunction(false, commandChecks...)

	if !hasOtherEvents {
		// If there are no other events, just use the simple command condition
		commandLog.Print("Using simple command condition (no other events)")
		return commandCondition, nil
	}
	commandLog.Print("Using event-aware condition (mixed command and non-command events)")

	// Define which events should be checked for command
	var commentEventTerms []conditions.ConditionNode
	actualEventNames := make(map[string]struct { // Use map to deduplicate
	})
	for _, eventName := range eventNames {
		actualName := GetActualGitHubEventName(eventName)
		if !setutil.Contains(actualEventNames, actualName) {
			actualEventNames[actualName] = struct {
			}{}
			commentEventTerms = append(commentEventTerms, BuildEventTypeEquals(actualName))
		}
	}

	commentEventChecks := BuildDisjunction(false, commentEventTerms...)

	// For comment events: check command; for other events: allow unconditionally
	commentEventCheck := &conditions.AndNode{
		Left:  commentEventChecks,
		Right: commandCondition,
	}

	// Allow all non-comment events to run
	nonCommentEvents := &conditions.NotNode{Child: commentEventChecks}

	// Combine: (comment events && command check) || (non-comment events)
	return &conditions.OrNode{
		Left:  commentEventCheck,
		Right: nonCommentEvents,
	}, nil
}
