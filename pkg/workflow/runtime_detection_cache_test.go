//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDetectRuntimeRequirementsCached_NilWorkflowData(t *testing.T) {
	compiler := newJobBuilderCompiler()
	require.Nil(t, compiler.detectRuntimeRequirementsCached(nil), "nil workflow data should produce no runtime requirements")
}

func TestDetectRuntimeRequirementsCached_EmptyRequirements(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}
	run := compiler.testBuild(t, workflowData, compiler.inputsFor(compiler.split, "workflow.md"))

	require.Nil(t, run.detectRuntimeRequirementsCached(workflowData))
	workflowData.Steps = stepList{{"run": "node --version"}}
	require.Nil(t, run.detectRuntimeRequirementsCached(workflowData), "an empty result is still a hit within this build")
	run = compiler.testBuild(t, workflowData, compiler.inputsFor(compiler.split, "workflow.md"))
	require.NotEmpty(t, run.detectRuntimeRequirementsCached(workflowData), "a new build must observe edited steps")
}

func TestDetectRuntimeRequirementsCached_CacheMissReturnsIndependentCopy(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{
		Steps: testSteps(t, "run: node --version"),
	}
	run := compiler.testBuild(t, workflowData, compiler.inputsFor(compiler.split, "workflow.md"))

	first := run.detectRuntimeRequirementsCached(workflowData)
	require.NotEmpty(t, first, "cache miss should still return detected runtime requirements")

	first[0].Version = "mutated-version"

	second := run.detectRuntimeRequirementsCached(workflowData)
	require.NotEmpty(t, second, "subsequent cache hits should still return runtime requirements")
	require.NotEqual(t, "mutated-version", second[0].Version, "cache-hit result should not observe mutation from the cache-miss return value")
}

func TestDetectRuntimeRequirementsCached_CacheHitReturnsDeepCopy(t *testing.T) {
	compiler := NewCompiler()
	compiler.dryRun = true
	workflowData := &WorkflowData{}
	run := compiler.testBuild(t, workflowData, compiler.inputsFor(compiler.split, "workflow.md"))
	cache := run.compileState.cache
	cache.runtimeRequirements = []RuntimeRequirement{
		{
			Runtime: findRuntimeByID("node"),
			Version: "24",
			ExtraFields: map[string]any{
				"cache": "npm",
			},
		},
	}
	cache.runtimesReady = true

	first := run.detectRuntimeRequirementsCached(workflowData)
	require.Len(t, first, 1, "cache hit should return the cached runtime requirements")
	require.NotSame(t, cache.runtimeRequirements[0].Runtime, first[0].Runtime)

	first[0].Version = "mutated-version"
	first[0].ExtraFields["cache"] = "mutated-cache"
	first[0].Runtime.Commands[0] = "mutated-command"

	require.NoError(t, run.validateRuntimePackages(&WorkflowData{Steps: testSteps(t, "run: python3 --version")}))
	second := run.detectRuntimeRequirementsCached(workflowData)
	require.Len(t, second, 1, "subsequent cache hits should continue to return one cached runtime requirement")
	require.Equal(t, "24", second[0].Version, "subsequent cache hits should return the original cached version")
	require.Equal(t, "npm", second[0].ExtraFields["cache"], "subsequent cache hits should return a deep-cloned extra-fields map")
	require.Equal(t, "node", second[0].Runtime.Commands[0])
}
