package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var commandDispatchValidationLog = logger.New("workflow:command_dispatch_validation")

// validateCommandWorkflowDispatchInputs rejects required workflow_dispatch inputs when
// slash_command or label_command triggers are configured.
// Returns an error if any workflow_dispatch input has required: true.
func validateCommandWorkflowDispatchInputs(triggers model.TriggerSummary) error {

	hasSlashCommand := triggers.Commands.Slash.Enabled()
	hasLabelCommand := triggers.Commands.Label.Enabled()
	if !hasSlashCommand && !hasLabelCommand {
		return nil
	}

	commandDispatchValidationLog.Printf("Validating workflow_dispatch inputs: slash_command=%v, label_command=%v",
		hasSlashCommand, hasLabelCommand)

	inputsMap := triggers.DispatchInputs
	// Sorted iteration keeps the error message stable when several inputs are required.
	for _, inputName := range sliceutil.SortedKeys(inputsMap) {
		if inputsMap[inputName].Required {
			var triggerNames []string
			if hasSlashCommand {
				triggerNames = append(triggerNames, "slash_command")
			}
			if hasLabelCommand {
				triggerNames = append(triggerNames, "label_command")
			}
			triggerNamesPhrase := strings.Join(triggerNames, " and ")

			commandDispatchValidationLog.Printf("Rejecting required workflow_dispatch input %q because triggers %s cannot supply manual inputs",
				inputName, triggerNamesPhrase)
			return fmt.Errorf(
				"on.workflow_dispatch.inputs.%s.required: true is not allowed when using %s; these triggers are dispatched automatically and cannot enforce required manual inputs; set required: false in workflow_dispatch.inputs",
				inputName, triggerNamesPhrase,
			)
		}
	}

	commandDispatchValidationLog.Printf("Workflow_dispatch inputs validation passed: input_count=%d", len(inputsMap))
	return nil
}
