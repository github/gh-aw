package lint

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
)

// ActionAdvisory is a GitHub Security Advisory matching one action reference.
// Callers resolve advisories outside the rule so that linting stays offline and pure.
type ActionAdvisory struct {
	// ID is the GHSA identifier, for example GHSA-mrrh-fwg8-r2c3.
	ID string `json:"id"`
	// Severity is the advisory severity: critical, high, medium or low.
	Severity string `json:"severity"`
	// Package is the advisory package name, for example tj-actions/changed-files.
	Package string `json:"package"`
	// Version is the resolved action version that falls inside VulnerableRange.
	Version         string `json:"version"`
	VulnerableRange string `json:"vulnerable_range"`
	// FixedVersion is the first patched version; empty when no patch exists.
	FixedVersion string `json:"fixed_version,omitempty"`
	URL          string `json:"url,omitempty"`
	// RangeUnsupported marks advisories whose range cannot be evaluated safely.
	RangeUnsupported bool `json:"range_unsupported,omitempty"`
	// RecommendedVersion is the lowest patched version outside every active
	// advisory range for the action; it is the same for all advisories of a reference.
	RecommendedVersion string `json:"recommended_version,omitempty"`
	// NoSafeVersion reports that no patched version clears every active advisory.
	NoSafeVersion bool `json:"no_safe_version,omitempty"`
}

// KnownVulnerableActionsRule reports action references whose version falls in a
// GitHub Security Advisory affected range. It consumes Input.ActionAdvisories
// and is a no-op when no advisory index was supplied (offline, no token, WASM).
func KnownVulnerableActionsRule() Rule {
	return Rule{
		ID:          "known-vulnerable-actions",
		Description: "Report action versions affected by GitHub Security Advisories",
		Severity:    Error,
		Targets:     ActionsAST | AWAST,
		Check:       checkKnownVulnerableActions,
	}
}

func checkKnownVulnerableActions(ctx context.Context, input Input) ([]Diagnostic, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(input.ActionAdvisories) == 0 {
		return nil, nil
	}
	var diagnostics []Diagnostic
	var ownership *actionUseOwnership
	var ownershipErr error
	if input.Workflow != nil {
		resolved, err := newActionUseOwnership(ctx, input)
		ownership, ownershipErr = &resolved, err
	}
	report := func(raw any, path string) {
		uses, ok := raw.(string)
		if !ok {
			return
		}
		advisories := sortedActionAdvisories(input.ActionAdvisories[uses])
		if len(advisories) == 0 {
			return
		}
		// Authored AW sites are never generated; compiled sites are decided per use.
		generated := ownership != nil && ownership.generatedSite(uses, advisories)
		diagnostics = append(diagnostics, knownVulnerableActionDiagnostic(uses, advisories, generated, path))
	}
	var err error
	if input.Workflow != nil {
		err = visitWorkflowActionUses(ctx, input.Workflow, report)
	} else if input.Document != nil {
		err = visitDocumentActionUses(ctx, input.Document, report)
	}
	return diagnostics, errors.Join(err, ownershipErr)
}

func visitWorkflowActionUses(ctx context.Context, workflow *actions.Workflow, report func(any, string)) error {
	for _, job := range workflow.Jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if job == nil {
			continue
		}
		path := "jobs." + string(job.ID)
		if job.Uses != "" {
			report(job.Uses, path+".uses")
		}
		for index, step := range job.Steps {
			// Malformed steps are reported by action-pin; skip them here.
			fields, err := actions.StepForInspection(step, job.ID, workflow)
			if err != nil {
				continue
			}
			entry := aw.ExecutionStep{Path: path + ".steps[" + strconv.Itoa(index) + "]", Fields: fields}
			for step := range entry.WithParallel() {
				if value, exists := step.Fields["uses"]; exists {
					report(value, step.Path+".uses")
				}
			}
		}
	}
	return ctx.Err()
}

func visitDocumentActionUses(ctx context.Context, document *aw.Document, report func(any, string)) error {
	blocks, err := aw.ExecutionBlocks(ctx, document)
	for _, block := range blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if block.Path != "" {
			if value, exists := block.Fields["uses"]; exists {
				report(value, block.FieldPath("uses"))
			}
		}
		for _, step := range block.Steps {
			if value, exists := step.Fields["uses"]; exists {
				report(value, step.Path+".uses")
			}
		}
	}
	return errors.Join(err, visitAuthoredExtraActionUses(ctx, document, report))
}

func sortedActionAdvisories(advisories []ActionAdvisory) []ActionAdvisory {
	sorted := slices.Clone(advisories)
	slices.SortFunc(sorted, func(a, b ActionAdvisory) int {
		return strings.Compare(a.ID, b.ID)
	})
	return slices.CompactFunc(sorted, func(a, b ActionAdvisory) bool { return a.ID == b.ID })
}

// knownVulnerableActionDiagnostic reports every advisory affecting one uses
// site in a single diagnostic so that repeated pins do not multiply findings.
func knownVulnerableActionDiagnostic(uses string, advisories []ActionAdvisory, generated bool, path string) Diagnostic {
	action, _, _ := strings.Cut(uses, "@")
	version := advisories[0].Version
	var message strings.Builder
	confirmed := slices.ContainsFunc(advisories, func(advisory ActionAdvisory) bool { return !advisory.RangeUnsupported })
	if confirmed {
		message.WriteString(action + " " + version + " is affected by ")
	} else {
		message.WriteString(action + " " + version + " has an advisory range that could not be evaluated: ")
	}
	if len(advisories) > 1 {
		message.WriteString(strconv.Itoa(len(advisories)) + " GitHub Security Advisories: ")
	}
	blocking, unpatched, incomplete := false, false, false
	fixed := ""
	var urls []string
	for index, advisory := range advisories {
		severity := strings.TrimSpace(advisory.Severity)
		if severity == "" {
			severity = "unknown"
		}
		if index > 0 {
			message.WriteString(", ")
		}
		if advisory.RangeUnsupported {
			incomplete = true
			message.WriteString(advisory.ID + " (" + strings.ToLower(severity) + " severity, could not evaluate vulnerable range " + advisory.VulnerableRange + ")")
			if advisory.URL != "" {
				urls = append(urls, advisory.URL)
			}
			continue
		}
		message.WriteString(advisory.ID + " (" + strings.ToLower(severity) + " severity, vulnerable versions " + advisory.VulnerableRange + ")")
		blocking = blocking || strings.EqualFold(severity, "critical") || strings.EqualFold(severity, "high")
		switch {
		case advisory.FixedVersion == "":
			unpatched = true
		case fixed == "" || semverutil.Compare(advisory.FixedVersion, fixed) > 0:
			fixed = advisory.FixedVersion
		}
		if advisory.URL != "" {
			urls = append(urls, advisory.URL)
		}
	}
	switch {
	case generated:
		message.WriteString(". This reference is generated by gh-aw; upgrade gh-aw and recompile to pick up a patched pin")
	case incomplete:
		message.WriteString(". Advisory checking is incomplete for this reference; review the linked advisory range manually")
	case unpatched:
		message.WriteString(". No patched version is available; remove or replace this action")
	case advisories[0].NoSafeVersion:
		message.WriteString(". No patched version clear of all known advisories is known; review the linked advisories")
	default:
		if advisories[0].RecommendedVersion != "" {
			fixed = advisories[0].RecommendedVersion
		}
		fixed = displayFixedActionVersion(fixed, version)
		message.WriteString(". Upgrade to " + fixed + " or later, for example: uses: " + action + "@" + fixed + ", then recompile to refresh the pin")
	}
	if len(urls) > 0 {
		message.WriteString(". See " + strings.Join(urls, ", "))
	}
	diagnostic := Diagnostic{Path: path, Message: message.String()}
	if generated || !blocking {
		diagnostic.Severity = Warning
	}
	return diagnostic
}

// displayFixedActionVersion follows the tag style of the current reference:
// advisories record bare versions, while most actions tag releases with "v".
func displayFixedActionVersion(fixed, current string) string {
	if strings.HasPrefix(current, "v") && !strings.HasPrefix(fixed, "v") {
		return "v" + fixed
	}
	return fixed
}
