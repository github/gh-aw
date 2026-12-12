//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDetectRuntimeRequirementsCached_NilWorkflowData(t *testing.T) {
	compiler := NewCompiler()
	require.Nil(t, compiler.detectRuntimeRequirementsCached(nil), "nil workflow data should produce no runtime requirements")
}

func TestDetectRuntimeRequirementsCached_EmptyRequirements(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}

	result := compiler.detectRuntimeRequirementsCached(workflowData)

	require.Empty(t, result, "workflow without runtime inputs should produce no runtime requirements")
	require.Same(t, workflowData, compiler.compileState.runtimeRequirementsData, "empty detection result should still mark the cache as populated")
	require.Nil(t, compiler.compileState.runtimeRequirements, "empty detection result should be cached as nil requirements")
}

func TestDetectRuntimeRequirementsCached_CacheMissReturnsIndependentCopy(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{
		CustomSteps: "run: node --version",
	}

	first := compiler.detectRuntimeRequirementsCached(workflowData)
	require.NotEmpty(t, first, "cache miss should still return detected runtime requirements")
	require.Same(t, workflowData, compiler.compileState.runtimeRequirementsData, "cache miss should populate the runtime requirement cache")

	first[0].Version = "mutated-version"
	require.NotEqual(t, "mutated-version", compiler.compileState.runtimeRequirements[0].Version, "mutating the first cache-miss result must not corrupt the cached requirements")

	second := compiler.detectRuntimeRequirementsCached(workflowData)
	require.NotEmpty(t, second, "subsequent cache hits should still return runtime requirements")
	require.NotEqual(t, "mutated-version", second[0].Version, "cache-hit result should not observe mutation from the cache-miss return value")
}

func TestDetectRuntimeRequirementsCached_CacheHitReturnsDeepCopy(t *testing.T) {
	compiler := NewCompiler()
	workflowData := &WorkflowData{}
	compiler.compileState.runtimeRequirements = []RuntimeRequirement{
		{
			Runtime: findRuntimeByID("node"),
			Version: "24",
			ExtraFields: map[string]any{
				"cache": "npm",
			},
		},
	}
	compiler.compileState.runtimeRequirementsData = workflowData

	first := compiler.detectRuntimeRequirementsCached(workflowData)
	require.Len(t, first, 1, "cache hit should return the cached runtime requirements")
	require.NotSame(t, compiler.compileState.runtimeRequirements[0].Runtime, first[0].Runtime)

	first[0].Version = "mutated-version"
	first[0].ExtraFields["cache"] = "mutated-cache"
	first[0].Runtime.Commands[0] = "mutated-command"

	require.Equal(t, "24", compiler.compileState.runtimeRequirements[0].Version, "mutating a cache-hit result must not change the cached version")
	require.Equal(t, "npm", compiler.compileState.runtimeRequirements[0].ExtraFields["cache"], "mutating a cache-hit result must not change cached extra fields")

	second := compiler.detectRuntimeRequirementsCached(workflowData)
	require.Len(t, second, 1, "subsequent cache hits should continue to return one cached runtime requirement")
	require.Equal(t, "24", second[0].Version, "subsequent cache hits should return the original cached version")
	require.Equal(t, "npm", second[0].ExtraFields["cache"], "subsequent cache hits should return a deep-cloned extra-fields map")
	require.Equal(t, "node", second[0].Runtime.Commands[0])

	// A distinct WorkflowData (for example original vs dry-run copy) must neither
	// inherit nor overwrite the rendered workflow's cached requirements.
	other := &WorkflowData{CustomSteps: "run: python3 --version"}
	otherReqs := compiler.detectRuntimeRequirementsCached(other)
	require.Len(t, otherReqs, 1)
	require.Equal(t, "python", otherReqs[0].Runtime.ID)
	require.Same(t, workflowData, compiler.compileState.runtimeRequirementsData, "distinct WorkflowData miss must not overwrite rendered cache")
	require.Equal(t, "node", compiler.compileState.runtimeRequirements[0].Runtime.ID)
}
