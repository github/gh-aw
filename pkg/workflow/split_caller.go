package workflow

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var splitInputName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
var splitEventName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func mergeSplitGrant(grants map[string]string, scope, level string) {
	if level == "write" || level == "read" && grants[scope] == "" {
		grants[scope] = level
	}
}

type publishedSplit struct {
	Permissions map[string]string    `yaml:"permissions"`
	On          map[string]splitCall `yaml:"on"`
	Jobs        map[string]struct {
		Needs       any               `yaml:"needs"`
		If          string            `yaml:"if"`
		Permissions map[string]string `yaml:"permissions"`
		Uses        string            `yaml:"uses"`
		Steps       []struct {
			Run  string            `yaml:"run"`
			Uses string            `yaml:"uses"`
			Env  map[string]string `yaml:"env"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func hasSplitGuard(condition string) bool {
	const guard = "${{ " + splitSuccessCondition
	if condition == guard+" }}" {
		return true
	}
	rest, prefix := strings.CutPrefix(condition, guard+" && (")
	inner, suffix := strings.CutSuffix(rest, ") }}")
	return prefix && suffix && isGatewayProvenanceCondition(inner)
}

// Reconstruct the contract from the published workflow, not a local source
// checkout or the compiler version advertised by its header.
func verifyPublishedSplit(content []byte, m *SplitMetadata) (splitContract, error) {
	var doc publishedSplit
	var c splitContract
	if err := decodeSplitYAML(content, &doc); err != nil {
		return c, err
	}
	gate := doc.Jobs["split_contract"]
	call, ok := doc.On["workflow_call"]
	if len(doc.On) != 1 || !ok || doc.Permissions == nil || len(doc.Permissions) != 0 ||
		gate.Needs != nil || gate.If != "" || len(gate.Permissions) != 0 ||
		len(gate.Steps) != 1 || !strings.Contains(gate.Steps[0].Run, "SPLIT_CONTRACT_INCOMPATIBLE") || gate.Steps[0].Env["EXPECTED_SIGNATURE"] != m.SplitSignature ||
		gate.Steps[0].Env["EXPECTED_FORMAT"] != strconv.Itoa(splitFormatVersion) ||
		gate.Steps[0].Env["RECEIVED_SIGNATURE"] != "${{ inputs.split_signature }}" ||
		gate.Steps[0].Env["RECEIVED_FORMAT"] != "${{ inputs.split_format_version }}" {
		return c, errors.New("missing or inconsistent published split entry point")
	}
	if call.Secrets == nil {
		call.Secrets = map[string]splitSecret{}
	}
	events, _ := m.SplitTriggers["on"].(map[string]any)
	c = newSplitContract(call, events, map[string]string{})
	if strings.Join(c.Events, "|") != gate.Steps[0].Env["ALLOWED_EVENTS"] {
		return c, errors.New("published split event set differs from the activation gate")
	}
	for name, job := range doc.Jobs {
		if name != "split_contract" {
			needs, err := slicedecode.StringOrList(job.Needs, "jobs."+name+".needs")
			if err != nil {
				return c, err
			}
			if !slices.Contains(needs, "split_contract") || !hasSplitGuard(job.If) {
				return c, fmt.Errorf("jobs.%s is not guarded by the split contract", name)
			}
		}
		if job.Uses != "" {
			return c, errors.New("nested split workflow calls are unsupported")
		}
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, "./") {
				return c, errors.New("split compilation requires remote actions; use release mode")
			}
		}
		for scope, level := range job.Permissions {
			mergeSplitGrant(c.Permissions, scope, level)
		}
	}
	hash, err := c.signature()
	if err != nil || hash != m.SplitSignature {
		return c, errors.New("published split signature does not match the workflow interface")
	}
	return c, nil
}

// SplitCallerPlan shares the verified contract, never a target's scattered cron.
type SplitCallerPlan struct {
	header    string
	events    map[string]any
	caller    splitCallerFields
	schedules []string
}

type splitCallerFields struct {
	RunName     any               `yaml:"run-name,omitempty"`
	Permissions map[string]string `yaml:"permissions"`
	Concurrency any               `yaml:"concurrency,omitempty"`
	Jobs        map[string]any    `yaml:"jobs"`
}

func NewSplitCallerPlan(callee []byte, repository, path, ref, compilerVersion string, events []string) (*SplitCallerPlan, error) {
	loc := &SplitLocation{repository, path, ref}
	if !loc.valid() {
		return nil, errors.New("invalid split workflow reference")
	}
	m, err := ReadSplitMetadata(callee)
	if err != nil {
		return nil, err
	}
	if m == nil || m.SplitRole != "callee" || m.SplitFormatVersion != splitFormatVersion {
		return nil, errors.New("expected a compatible central lock published with compile --split")
	}
	c, err := verifyPublishedSplit(callee, m)
	if err != nil {
		return nil, err
	}
	on, ok := m.SplitTriggers["on"].(map[string]any)
	if !ok || len(on) == 0 {
		return nil, errors.New("missing published split events")
	}
	if len(events) > 0 {
		selected := map[string]any{}
		for _, event := range events {
			v, ok := on[event]
			if !ok {
				return nil, fmt.Errorf("event %q not enabled by central workflow", event)
			}
			selected[event] = v
		}
		on = selected
	}
	with := map[string]string{"split_signature": m.SplitSignature, "split_format_version": strconv.Itoa(splitFormatVersion)}
	if dispatch, ok := on["workflow_dispatch"].(map[string]any); ok {
		inputs, _ := dispatch["inputs"].(map[string]any)
		for name := range inputs {
			if _, exists := c.Call.Inputs[name]; !exists || !splitInputName.MatchString(name) || with[name] != "" {
				return nil, fmt.Errorf("invalid published split input %q", name)
			}
			with[name] = "${{ inputs['" + name + "'] }}"
		}
	}
	job := map[string]any{"uses": loc.uses(), "with": with, "permissions": c.Permissions}
	if len(c.Call.Secrets) > 0 {
		secrets := map[string]string{}
		for name := range c.Call.Secrets {
			if !secretIdentifier(name) || strings.HasPrefix(strings.ToUpper(name), "GITHUB_") {
				return nil, fmt.Errorf("invalid split secret %q", name)
			}
			secrets[name] = "${{ secrets." + name + " }}"
		}
		job["secrets"] = secrets
	}
	caller := splitCallerFields{
		RunName:     m.SplitTriggers["run-name"],
		Permissions: map[string]string{},
		Concurrency: m.SplitTriggers["concurrency"],
		Jobs:        map[string]any{"agentic": job},
	}
	meta := LockMetadata{SchemaVersion: LockSchemaV4, CompilerVersion: compilerVersion, SplitMetadata: &SplitMetadata{
		CompilationMode: "split", SplitRole: "caller", SplitFormatVersion: splitFormatVersion, SplitSignature: m.SplitSignature,
		SplitCallee: loc, Source: loc.uses(), SplitEvents: slices.Sorted(maps.Keys(on)),
	}}
	header, err := meta.ToJSON()
	if err != nil {
		return nil, err
	}
	return &SplitCallerPlan{header: header, events: on, caller: caller, schedules: m.SplitSchedules}, nil
}

func (p *SplitCallerPlan) Render(target, workflowPath string) ([]byte, error) {
	if p.events == nil {
		return nil, errors.New("missing split event plan")
	}
	on := maps.Clone(p.events)
	if raw, selected := on["schedule"]; selected && len(p.schedules) > 0 {
		schedules, ok := raw.([]any)
		if !ok || len(schedules) != len(p.schedules) {
			return nil, errors.New("inconsistent published split schedules")
		}
		schedules = slices.Clone(schedules)
		seed := buildScatterSeed(workflowPath, target, ActionModeRelease)
		for i, fuzzy := range p.schedules {
			if fuzzy == "" {
				continue
			}
			entry, ok := schedules[i].(map[string]any)
			if !ok {
				return nil, errors.New("invalid split schedule")
			}
			cron, err := parser.ScatterSchedule(fuzzy, seed)
			if err != nil {
				return nil, err
			}
			entry = maps.Clone(entry)
			entry["cron"] = cron
			schedules[i] = entry
		}
		on["schedule"] = schedules
	}
	body, err := marshalSplitYAML(on, p.caller)
	if err != nil {
		return nil, err
	}
	if err := (&compilerInputs{}).validateGitHubActionsSchema(string(body)); err != nil {
		return nil, fmt.Errorf("invalid split caller: %w", err)
	}
	return append([]byte("# gh-aw-metadata: "+p.header+"\n"), body...), nil
}
