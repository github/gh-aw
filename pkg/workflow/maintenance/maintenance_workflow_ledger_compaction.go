package maintenance

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

// maintenanceCompactLedgerOperation is the Agentic Maintenance operation used for both
// scheduled and explicitly requested ledger compaction. The ledger_request_compaction safe
// output dispatches the maintenance workflow with this operation and a ledger name.
const maintenanceCompactLedgerOperation = "compact_ledger"

// maintenanceLedgerCompactionPlanDir is where the untrusted plan job writes, and the
// trusted apply job downloads, the per-ledger compaction plans.
const maintenanceLedgerCompactionPlanDir = "${{ runner.temp }}/gh-aw/ledger-compaction"

// collectMaintenanceCompactionLedgers returns the compaction-enabled ledgers across all
// workflows, deduplicated by ledger name (ledgers are stored on shared ledgers/<name>
// branches). When workflows declare the same ledger with different compaction policies, the
// first workflow in WorkflowID order wins and a warning is emitted.
func collectMaintenanceCompactionLedgers(workflowDataList []Input) []memory.LedgerConfig {
	sorted := slices.Clone(workflowDataList)
	slices.SortStableFunc(sorted, func(a, b Input) int { return strings.Compare(a.WorkflowID, b.WorkflowID) })
	byName := make(map[string]memory.LedgerConfig)
	owners := make(map[string]string)
	for _, workflowData := range sorted {
		for _, ledger := range workflowData.Ledgers {
			key := ledger.Name
			existing, ok := byName[key]
			if !ok {
				byName[key] = ledger
				owners[key] = workflowData.WorkflowID
				continue
			}
			if !reflect.DeepEqual(ledgerCompactionPayload(existing), ledgerCompactionPayload(ledger)) {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf(
					"Ledger '%s' is configured differently in workflows '%s' and '%s'; Agentic Maintenance uses the compaction settings from '%s'.",
					ledger.Name, owners[key], workflowData.WorkflowID, owners[key])))
			}
		}
	}
	ledgers := make([]memory.LedgerConfig, 0, len(byName))
	for _, ledger := range byName {
		ledgers = append(ledgers, ledger)
	}
	slices.SortFunc(ledgers, func(a, b memory.LedgerConfig) int { return strings.Compare(a.Name, b.Name) })
	if len(ledgers) > 0 {
		maintenanceLog.Printf("Found %d compaction-enabled ledger(s) for agentic maintenance", len(ledgers))
	}
	return ledgers
}

// ledgerCompactionPayload is the trusted per-ledger configuration consumed by
// actions/setup/js/ledger_compaction.cjs (parseCompactionConfig).
func ledgerCompactionPayload(ledger memory.LedgerConfig) map[string]any {
	payload := map[string]any{
		"name":           ledger.Name,
		"branch_name":    ledger.BranchName,
		"max_record_kb":  ledger.MaxRecordKB,
		"max_segment_kb": ledger.MaxSegmentKB,
		"max_patch_kb":   ledger.MaxPatchKB,
		"compaction":     ledger.Compaction,
	}
	if ledger.Type != "" {
		payload["type"] = ledger.Type
		payload["key"] = ledger.Key
		payload["schema"] = ledger.Schema
	}
	return payload
}

func encodeLedgerCompactionConfig(ledger memory.LedgerConfig) (string, error) {
	encoded, err := json.MarshalIndent(ledgerCompactionPayload(ledger), "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to serialize ledger compaction configuration for %s: %w", ledger.Name, err)
	}
	config := string(encoded)
	if len(config) > memory.MaxLedgerConfigBase64Bytes {
		return "", fmt.Errorf("serialized ledger compaction configuration for %s exceeds the %d-byte environment limit", ledger.Name, memory.MaxLedgerConfigBase64Bytes)
	}
	return config, nil
}

// buildLedgerCompactionStepCondition selects a ledger on scheduled maintenance,
// on a dispatch/call without an operation, or on an explicit request for that ledger.
func buildLedgerCompactionStepCondition(ledgerName string) conditions.ConditionNode {
	return conditions.BuildOr(
		conditions.BuildNotEquals(conditions.BuildPropertyAccess("inputs.operation"), conditions.BuildStringLiteral(maintenanceCompactLedgerOperation)),
		conditions.BuildOr(
			conditions.BuildEquals(conditions.BuildPropertyAccess("inputs.ledger"), conditions.BuildStringLiteral("")),
			conditions.BuildEquals(conditions.BuildPropertyAccess("inputs.ledger"), conditions.BuildStringLiteral(ledgerName)),
		),
	)
}

// Planning reads untrusted ledger content. Only the apply job can commit, after
// revalidating each downloaded plan against the latest ledger state.
func (s maintenanceSteps) ledgerJobs(runner string, ledgers []memory.LedgerConfig) ([]maintenanceJob, error) {
	plan := maintenanceJob{id: "ledger_compaction_plan", name: "Plan ledger compaction", runner: runner,
		condition: conditions.RenderCondition(buildNotForkAndScheduleOnlyOrOperation(maintenanceCompactLedgerOperation)),
		reason:    "Planning treats ledger content as untrusted and must remain read-only.", permissions: []jobEntry{{"contents", "read"}}}
	apply := maintenanceJob{id: "ledger_compaction_apply", name: "Apply ledger compaction", runner: runner, needs: plan.id,
		condition: "!cancelled() && needs.ledger_compaction_plan.outputs.plans_uploaded == 'true' && needs.ledger_compaction_plan.outputs.plan_created == 'true'",
		reason:    "Applying a validated plan commits updated ledger content.", permissions: []jobEntry{{"contents", "write"}}}
	s.setupJob(&plan)
	s.setupJob(&apply)
	download := actions.ActionStep{Uses: s.pin("actions/download-artifact")}
	download.Name = "Download ledger compaction plans"
	download.SetWith("name", actions.Literal("ledger-compaction-plans"))
	download.SetWith("path", actions.Literal(maintenanceLedgerCompactionPlanDir))
	apply.add(download)
	var created, planFailures, applyFailures []string
	for i, ledger := range ledgers {
		config, err := encodeLedgerCompactionConfig(ledger)
		if err != nil {
			return nil, err
		}
		planID, applyID := fmt.Sprintf("plan_%d", i), fmt.Sprintf("apply_%d", i)
		created = append(created, "steps."+planID+".outputs.plan_created == 'true'")
		planFailures = append(planFailures, "steps."+planID+".outcome == 'failure'")
		applyFailures = append(applyFailures, "steps."+applyID+".outcome == 'failure'")
		plan.outputs = append(plan.outputs, jobEntry{planID + "_created", "${{ steps." + planID + ".outputs.plan_created }}"})
		read := s.script("Plan ledger compaction ("+ledger.Name+", untrusted, read-only)", plan.id, "")
		read.ID, read.TimeoutMinutes = actions.StepID(planID), 15
		read.If = actions.Context(conditions.RenderCondition(buildLedgerCompactionStepCondition(ledger.Name)))
		read.SetEnv("GH_TOKEN", actions.Literal("${{ github.token }}"))
		write := s.script("Validate and apply ledger compaction ("+ledger.Name+", trusted)", apply.id, maintenanceToken)
		write.ID = actions.StepID(applyID)
		write.If = actions.Context("needs.ledger_compaction_plan.outputs." + planID + "_created == 'true'")
		write.SetEnv("GH_TOKEN", actions.Literal(maintenanceToken))
		for _, step := range []*actions.ActionStep{&read, &write} {
			step.ContinueOnError = actions.Boolean(true)
			step.SetBlockEnv("GH_AW_LEDGER_COMPACTION_CONFIG", config)
			step.SetEnv("GH_AW_LEDGER_COMPACTION_TRIGGER", actions.Literal("${{ inputs.operation == '"+maintenanceCompactLedgerOperation+"' && 'requested' || 'scheduled' }}"))
			step.SetEnv("GH_AW_LEDGER_COMPACTION_PLAN_FILE", actions.Literal(path.Join(maintenanceLedgerCompactionPlanDir, fmt.Sprintf("plan-%d.json", i))))
		}
		plan.add(read)
		if i == len(ledgers)-1 {
			apply.add(write, ledgerFailure("application", applyFailures))
		} else {
			apply.add(write)
		}
	}
	anyCreated := strings.Join(created, " || ")
	plan.outputs = append([]jobEntry{{"plan_created", "${{ " + anyCreated + " }}"}, {"plans_uploaded", "${{ steps.upload_plans.outcome == 'success' }}"}}, plan.outputs...)
	upload := actions.ActionStep{Uses: s.pin("actions/upload-artifact")}
	upload.Name, upload.ID, upload.If = "Upload ledger compaction plans", "upload_plans", actions.Context(anyCreated)
	upload.SetWith("name", actions.Literal("ledger-compaction-plans"))
	upload.SetWith("path", actions.Literal(maintenanceLedgerCompactionPlanDir))
	upload.SetWith("retention-days", actions.Number(1))
	upload.SetWith("if-no-files-found", actions.Literal("error"))
	plan.add(upload, ledgerFailure("planning", planFailures))
	return []maintenanceJob{plan, apply}, nil
}

func ledgerFailure(phase string, failures []string) actions.RunStep {
	return actions.RunStep{StepOptions: actions.StepOptions{Name: "Report ledger compaction " + phase + " failures", If: actions.Context(strings.Join(failures, " || "))}, Run: "exit 1"}
}
