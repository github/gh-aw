package lint

import (
	"context"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const knownVulnerablePin = "tj-actions/changed-files@0e58ed8671d6b60d0890c21b07f8835ace038e67"

func knownVulnerableAdvisory(severity, fixed string) ActionAdvisory {
	return ActionAdvisory{
		ID: "GHSA-mrrh-fwg8-r2c3", Severity: severity, Package: "tj-actions/changed-files",
		Version: "v45.0.7", VulnerableRange: "<= 45.0.7", FixedVersion: fixed,
		URL: "https://github.com/advisories/GHSA-mrrh-fwg8-r2c3",
	}
}

func runKnownVulnerableActions(t *testing.T, input Input) []Diagnostic {
	t.Helper()
	runner, err := New(KnownVulnerableActionsRule())
	require.NoError(t, err)
	diagnostics, err := runner.Run(context.Background(), input)
	require.NoError(t, err)
	return diagnostics
}

func knownVulnerableWorkflow(t *testing.T) *actions.Workflow {
	t.Helper()
	workflow, err := actions.Parse([]byte("on: push\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: " +
		knownVulnerablePin + " # v45.0.7\n"))
	require.NoError(t, err)
	return workflow
}

func TestKnownVulnerableActionsReportsPinnedSHA(t *testing.T) {
	diagnostics := runKnownVulnerableActions(t, Input{
		Workflow:         knownVulnerableWorkflow(t),
		ActionAdvisories: map[string][]ActionAdvisory{knownVulnerablePin: {knownVulnerableAdvisory("critical", "46.0.1")}},
	})
	require.Len(t, diagnostics, 1)
	assert.Equal(t, Error, diagnostics[0].Severity)
	assert.Equal(t, "jobs.check.steps[0].uses", diagnostics[0].Path)
	assert.Equal(t, "tj-actions/changed-files v45.0.7 is affected by GHSA-mrrh-fwg8-r2c3 (critical severity, vulnerable versions <= 45.0.7). "+
		"Upgrade to v46.0.1 or later, for example: uses: tj-actions/changed-files@v46.0.1, then recompile to refresh the pin. "+
		"See https://github.com/advisories/GHSA-mrrh-fwg8-r2c3", diagnostics[0].Message)
}

func TestKnownVulnerableActionsWarnsOnUnsupportedAdvisoryRange(t *testing.T) {
	advisory := knownVulnerableAdvisory("critical", "")
	advisory.RangeUnsupported = true
	advisory.VulnerableRange = "~> 45.0.0"
	diagnostics := runKnownVulnerableActions(t, Input{
		Workflow:         knownVulnerableWorkflow(t),
		ActionAdvisories: map[string][]ActionAdvisory{knownVulnerablePin: {advisory}},
	})
	require.Len(t, diagnostics, 1)
	assert.Equal(t, Warning, diagnostics[0].Severity)
	assert.Contains(t, diagnostics[0].Message, "could not be evaluated")
	assert.Contains(t, diagnostics[0].Message, "Advisory checking is incomplete")
}

func TestKnownVulnerableActionsSeverityAndOwnership(t *testing.T) {
	tests := []struct {
		name      string
		advisory  ActionAdvisory
		generated bool
		severity  Severity
		message   string
	}{
		{name: "medium advisory warns", advisory: knownVulnerableAdvisory("medium", "46.0.1"), severity: Warning, message: "Upgrade to v46.0.1"},
		{name: "unpatched advisory", advisory: knownVulnerableAdvisory("high", ""), severity: Error, message: "No patched version is available"},
		{name: "compiler generated pin", advisory: knownVulnerableAdvisory("critical", "46.0.1"), generated: true, severity: Warning, message: "upgrade gh-aw and recompile"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := Input{
				Workflow:         knownVulnerableWorkflow(t),
				ActionAdvisories: map[string][]ActionAdvisory{knownVulnerablePin: {test.advisory}},
			}
			if test.generated {
				input.GeneratedActionRefs = map[string]struct{}{knownVulnerablePin: {}}
			}
			diagnostics := runKnownVulnerableActions(t, input)
			require.Len(t, diagnostics, 1)
			assert.Equal(t, test.severity, diagnostics[0].Severity)
			assert.Contains(t, diagnostics[0].Message, test.message)
		})
	}
}

func TestKnownVulnerableActionsCombinesAdvisoriesPerSite(t *testing.T) {
	older := knownVulnerableAdvisory("medium", "41")
	older.ID, older.VulnerableRange, older.URL = "GHSA-mcph-m25j-8j63", "< 41", "https://github.com/advisories/GHSA-mcph-m25j-8j63"
	diagnostics := runKnownVulnerableActions(t, Input{
		Workflow:         knownVulnerableWorkflow(t),
		ActionAdvisories: map[string][]ActionAdvisory{knownVulnerablePin: {knownVulnerableAdvisory("high", "46.0.1"), older}},
	})
	require.Len(t, diagnostics, 1, "one diagnostic per uses site, not per advisory")
	assert.Equal(t, Error, diagnostics[0].Severity, "the most severe advisory decides the severity")
	assert.Contains(t, diagnostics[0].Message, "is affected by 2 GitHub Security Advisories: GHSA-mcph-m25j-8j63 (medium severity, vulnerable versions < 41), GHSA-mrrh-fwg8-r2c3 (high severity")
	assert.Contains(t, diagnostics[0].Message, "Upgrade to v46.0.1 or later", "the highest fixed version clears every advisory")
}

func TestKnownVulnerableActionsWithoutAdvisoryIndexIsNoop(t *testing.T) {
	assert.Empty(t, runKnownVulnerableActions(t, Input{Workflow: knownVulnerableWorkflow(t)}))
}

func TestKnownVulnerableActionsVisitsAuthoredExtraUses(t *testing.T) {
	document, err := aw.Parse("---\non:\n  issues:\n  steps:\n    - uses: " + knownVulnerablePin + "\n" +
		"secret-masking:\n  steps:\n    - uses: " + knownVulnerablePin + "\n" +
		"safe-outputs:\n  threat-detection:\n    steps:\n      - uses: " + knownVulnerablePin + "\n" +
		"  actions:\n    label-it:\n      uses: " + knownVulnerablePin + "\n---\nBody\n")
	require.NoError(t, err)
	diagnostics := runKnownVulnerableActions(t, Input{
		Document:         document,
		ActionAdvisories: map[string][]ActionAdvisory{knownVulnerablePin: {knownVulnerableAdvisory("critical", "46.0.1")}},
	})
	var paths []string
	for _, diagnostic := range diagnostics {
		assert.Equal(t, Error, diagnostic.Severity, "authored sites keep their severity")
		paths = append(paths, diagnostic.Path)
	}
	assert.ElementsMatch(t, []string{
		"on.steps[0].uses", "secret-masking.steps[0].uses",
		"safe-outputs.threat-detection.steps[0].uses", "safe-outputs.actions.label-it.uses",
	}, paths)
}

func TestKnownVulnerableActionsOwnershipPerUseSite(t *testing.T) {
	pin, ok := actionpins.GetLatestActionPinByRepo("actions/checkout")
	require.True(t, ok)
	generatedPin := "actions/checkout@" + pin.SHA
	authoredPin := "actions/checkout@" + strings.Repeat("a", 40)
	advisory := ActionAdvisory{ID: "GHSA-xxxx-xxxx-xxxx", Severity: "high", Package: "actions/checkout", Version: pin.Version, VulnerableRange: "<= 99", FixedVersion: "100.0.0"}
	authoredAdvisory := advisory
	authoredAdvisory.Version = "v4.2.2"
	lock, err := actions.Parse([]byte("on: push\njobs:\n  agent:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: " + generatedPin +
		"\n      - uses: " + authoredPin + "\n"))
	require.NoError(t, err)
	advisories := map[string][]ActionAdvisory{generatedPin: {advisory}, authoredPin: {authoredAdvisory}}
	major := strings.SplitN(pin.Version, ".", 2)[0]

	tests := []struct {
		name     string
		source   string
		compiled bool
		severity []Severity
	}{
		{name: "lock without source attributes the built-in pin to gh-aw", compiled: true, severity: []Severity{Warning, Error}},
		{name: "plain workflow keeps built-in pin authored", severity: []Severity{Error, Error}},
		{name: "authored v4 step keeps error beside generated pin", compiled: true, source: "actions/checkout@v4", severity: []Severity{Warning, Error}},
		{name: "authored step sharing the generated pin keeps error", compiled: true, source: "actions/checkout@" + major, severity: []Severity{Error, Error}},
		{name: "authored SHA sharing the generated pin keeps error", compiled: true, source: "Actions/Checkout@" + pin.SHA, severity: []Severity{Error, Error}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := Input{Workflow: lock, ActionAdvisories: advisories, CompiledWorkflow: test.compiled}
			if test.source != "" {
				document, err := aw.Parse("---\non: push\nsteps:\n  - uses: " + test.source + "\n---\nBody\n")
				require.NoError(t, err)
				input.Document = document
			}
			diagnostics := runKnownVulnerableActions(t, input)
			require.Len(t, diagnostics, 2)
			for index, diagnostic := range diagnostics {
				assert.Equal(t, test.severity[index], diagnostic.Severity, diagnostic.Path)
				assert.Equal(t, test.severity[index] == Warning, strings.Contains(diagnostic.Message, "upgrade gh-aw and recompile"), diagnostic.Path)
			}
		})
	}
}
