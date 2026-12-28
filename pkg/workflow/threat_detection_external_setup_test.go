package workflow

import (
	"strings"
	"testing"

	yamlparser "github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
)

func TestImportedDetectorGuardPreservesNestedFields(t *testing.T) {
	installer := actions.ActionStep{Uses: "example/setup@v1"}
	installer.If = actions.Context("success() || cancelled()")
	installer.SetWith("if", actions.Literal("unchanged"))
	gated := installStep{typed: installer}.withCondition(detectionStepCondition)
	require.Equal(t, detectionStepCondition+" && (success() || cancelled())", gated.condition)
	require.Contains(t, renderedSharedStep(gated.typed), "if: unchanged")
	require.Equal(t, actions.Context("success() || cancelled()"), installer.If)

	run := installStep{typed: actions.RunStep{Run: "echo 'if: unchanged'"}}.withCondition(detectionStepCondition)
	require.Equal(t, detectionStepCondition, run.condition)
	require.Contains(t, renderedSharedStep(run.typed), "if: unchanged")
}

func TestRegisteredDetectorEnvPreservesCommentedMappingAndScalarNewlines(t *testing.T) {
	steps := []GitHubActionStep{{
		"# Registered execution step",
		"id: agentic_execution",
		"env:",
		"  SINGLE_KEEP: |",
		"    token",
		"  SINGLE_STRIP: |-",
		"    token",
		"  MULTI_KEEP: |",
		"    line one",
		"    line two",
		"  MULTI_STRIP: |-",
		"    line one",
		"    line two",
	}}
	env := registeredDetectorEnv(steps)
	want := map[string]string{
		"SINGLE_KEEP":  "token\n",
		"SINGLE_STRIP": "token",
		"MULTI_KEEP":   "line one\nline two\n",
		"MULTI_STRIP":  "line one\nline two",
	}
	require.Equal(t, want, env)

	step := actions.RunStep{Run: "true"}
	setRegisteredDetectorStepEnv(&step, env)
	var rendered []struct {
		Env map[string]string `yaml:"env"`
	}
	require.NoError(t, yamlparser.Unmarshal([]byte(renderedSharedStep(step)), &rendered))
	require.Len(t, rendered, 1)
	require.Equal(t, want, rendered[0].Env)
}

func TestDetectorInstallationUsesReportedRoles(t *testing.T) {
	node := GenerateNodeJsSetupStep()
	node[0] = "      - name: Prepare JavaScript"
	steps := detectorInstallation(installation{
		{kind: installAWF, lines: GitHubActionStep{"      - name: Firewall"}},
		{kind: installNode, lines: node},
		{lines: GitHubActionStep{"      - name: Other", "        run: echo install_awf_binary.sh"}},
	}, true, &WorkflowData{Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Version: "22"}}}}, actionPinServices{})
	require.Len(t, steps, 2)
	require.Equal(t, node[0], steps[0].lines[0])
	require.Contains(t, steps[0].lines, "          node-version: \"22\"")
	require.Contains(t, steps[1].lines, "      - name: Other")
}

func TestDetectorRuntimeNodeConditionOnARC(t *testing.T) {
	node := *findRuntimeByID("node")
	node.Name = "JavaScript"
	steps := runtimeInstallation([]RuntimeRequirement{{Runtime: &node, IfCondition: "${{ success() || cancelled() }}"}}, actionPinServices{}.pinContext(&WorkflowDocument{}), actionPinServices{}, detectionStepCondition)
	result := new(agentResult)
	emitRuntimeSetupSteps(result, steps, true)
	rendered := renderAgentSteps(t, result)
	require.Contains(t, rendered, "Ensure Node.js is at daemon-visible path")
	require.Equal(t, 2, strings.Count(rendered, "if: "+detectionStepCondition+" && (success() || cancelled())"))
}

func TestDetectorPrerequisiteJobsLeavesBareConditionUntouched(t *testing.T) {
	const condition = "needs.prepare.result == 'success'"
	prereqs := enginePrerequisites{Steps: stepList{{"if": condition, "run": "echo ready"}}}
	_, err := detectorPrerequisiteJobs(prereqs, "", nil, nil)
	require.ErrorContains(t, err, `unknown job "prepare"`)
	require.Equal(t, condition, prereqs.Steps[0]["if"])
}

func TestImportedDetectorSetupJob(t *testing.T) {
	const id = "setup-test"
	c := newJobBuilderCompiler()
	def := &EngineDefinition{ID: id, DetectionEngine: id, Version: "3.2.1", Behaviors: &EngineBehaviorDefinition{
		SecretStrategy: behaviorSecretStrategyUniversalLLMConsumer,
		Execution:      &EngineExecutionDefinition{CommandName: "python3", StepName: "Execute test", ModelEnvVarName: "MODEL"},
		HarnessScript:  "/*\nid: agentic_execution\nenv:\n  GH_AW_ENGINE_VERSION: setup-decoy\n*/",
	}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	engines := c.engines
	engines.engineCatalog.Register(def)
	require.NoError(t, engines.engineRegistry.Register(engine))
	td := &ThreatDetectionConfig{EngineConfig: &EngineConfig{ID: id}, Model: "copilot/gpt-5.2"}
	data := &WorkflowData{
		Engine:         &EngineConfig{ID: "copilot", Version: "unrelated"},
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": true}},
		SafeOutputs:    &SafeOutputsConfig{ThreatDetection: td},
		Jobs:           map[string]any{"prepare": nil, "Runtime": nil, "unused": nil},
		EnginePrerequisites: map[string]enginePrerequisites{id: {
			Runtimes: map[string]runtimes.Entry{"node": {Version: "${{ needs.RUNTIME.outputs.node }}"}},
			Steps: stepList{
				{"name": "Prepare detector", "if": false, "env": map[string]any{"VERSION": "${{ needs['prepare'].outputs.version }}"}, "run": "echo needs.unused.outputs.is_literal"},
				{"name": "Prepare detector", "if": false, "run": "echo done"},
			},
		}},
	}
	for _, override := range []string{"", "4.5.6"} {
		td.EngineConfig.Version = override
		want := override
		if want == "" {
			want = def.Version
		}
		job, err := c.assembleDetectionJob(engines, data, activationResult{hasActivation: true}, nil)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"agent", "activation", "prepare", "Runtime"}, job.Needs)
		duplicate, _, _ := job.steps.DuplicateName()
		require.Empty(t, duplicate)
		var steps []struct {
			Name string
			ID   string
			If   string
			Env  map[string]string
		}
		// Read just the two renderer outputs; the job also includes comments
		// and unrelated setup steps which aren't part of this contract.
		setup := c.testDetectorInstall(engines, data, id)
		require.NoError(t, yamlparser.Unmarshal([]byte(strings.Join(setup, "")), &steps))
		found := false
		for _, step := range steps {
			require.Contains(t, step.If, detectionStepCondition, step.Name)
			if step.Name == "Prepare detector" {
				found = true
				require.Equal(t, detectionStepCondition+" && (false)", step.If)
				require.Equal(t, want, step.Env["GH_AW_ENGINE_VERSION"])
			}
		}
		require.True(t, found)
		steps = nil
		engine, err := engines.getAgenticEngine(id)
		require.NoError(t, err)
		run := engines.newDetectionEngineRun(data, engine, c.pinServicesFor(engines)).execution
		require.NoError(t, yamlparser.Unmarshal([]byte(strings.Join(detectionTestSteps(c.executeDetectorEngine(engines, data, id, run)...), "")), &steps))
		found = false
		for _, step := range steps {
			if step.ID == "detection_agentic_execution" {
				found = true
				require.Equal(t, want, step.Env["GH_AW_ENGINE_VERSION"])
			}
		}
		require.True(t, found)
	}
	delete(data.Jobs, "prepare")
	_, err = c.assembleDetectionJob(engines, data, activationResult{hasActivation: true}, nil)
	require.ErrorContains(t, err, `unknown job "prepare"`)

	def.Behaviors.Execution = nil
	_, err = c.assembleDetectionJob(engines, data, activationResult{hasActivation: true}, nil)
	require.ErrorContains(t, err, "requires behaviors.execution.command-name")
}
