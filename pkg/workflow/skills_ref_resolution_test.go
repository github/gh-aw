//go:build !integration

package workflow

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testSkillSlices(specs ...string) FeatureSlices {
	refs := make([]skills.Reference, 0, len(specs))
	for _, s := range specs {
		refs = append(refs, skills.Reference{Skill: s})
	}
	return FeatureSlices{Skills: skills.Config{References: refs}}
}

func withCapturedStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	defer func() {
		os.Stderr = old
		_ = w.Close()
	}()

	fn()

	require.NoError(t, w.Close())
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	return buf.String()
}

func TestResolveFrontmatterSkillRefs_PinsNonSHARefUsingCache(t *testing.T) {
	tmpDir := testutil.TempDir(t, "skill-ref-cache")
	cache := NewActionCache(tmpDir)
	resolver := NewActionResolver(cache)
	const sha = "1f181b37d3fe5862ab590648f25a292e345b5de6"
	cache.Set("githubnext/skills", "main", sha)

	compiler := NewCompiler(WithVersion("dev"))
	compiler.actionCache = cache
	compiler.actionResolver = resolver
	data := &WorkflowData{Slices: testSkillSlices("githubnext/skills@main")}

	output := withCapturedStderr(t, func() {
		compiler.resolveFrontmatterSkillRefs(data, "workflow.md")
	})

	assert.Equal(t, "githubnext/skills@"+sha, data.Slices.Skills.References[0].Skill)
	assert.Empty(t, strings.TrimSpace(output), "no warning expected when resolution succeeds")
}

func TestResolveFrontmatterSkillRefs_PinsNonSHARefWithNilContext(t *testing.T) {
	tmpDir := testutil.TempDir(t, "skill-ref-cache-nil-context")
	cache := NewActionCache(tmpDir)
	resolver := NewActionResolver(cache)
	const sha = "1f181b37d3fe5862ab590648f25a292e345b5de6"
	cache.Set("githubnext/skills", "main", sha)

	compiler := NewCompiler(WithVersion("dev"))
	compiler.actionCache = cache
	compiler.actionResolver = resolver
	data := &WorkflowData{Slices: testSkillSlices("githubnext/skills@main")}
	compiler.ctx = nil

	output := withCapturedStderr(t, func() {
		compiler.resolveFrontmatterSkillRefs(data, "workflow.md")
	})

	assert.Equal(t, "githubnext/skills@"+sha, data.Slices.Skills.References[0].Skill)
	assert.Empty(t, strings.TrimSpace(output), "no warning expected when resolution succeeds")
}

func TestResolveFrontmatterSkillRefs_LeavesFullSHAUnchanged(t *testing.T) {
	compiler := NewCompiler(WithVersion("dev"))
	const sha = "1f181b37d3fe5862ab590648f25a292e345b5de6"
	data := &WorkflowData{Slices: testSkillSlices("githubnext/skills@" + sha)}

	output := withCapturedStderr(t, func() {
		compiler.resolveFrontmatterSkillRefs(data, "workflow.md")
	})

	assert.Equal(t, "githubnext/skills@"+sha, data.Slices.Skills.References[0].Skill)
	assert.Empty(t, strings.TrimSpace(output))
}

func TestResolveFrontmatterSkillRefs_WarnsWhenNoRefSpecified(t *testing.T) {
	compiler := NewCompiler(WithVersion("dev"))
	data := &WorkflowData{Slices: testSkillSlices("githubnext/skills@")}

	output := withCapturedStderr(t, func() {
		compiler.resolveFrontmatterSkillRefs(data, "workflow.md")
	})

	// Unpinned spec is kept as-is.
	assert.Equal(t, "githubnext/skills@", data.Slices.Skills.References[0].Skill)
	assert.Contains(t, output, "has no ref pinned")
	assert.Contains(t, output, "warning")
	assert.Equal(t, 1, compiler.BatchReport().WarningCount)
}

func TestResolveFrontmatterSkillRefs_LeavesLocalPathUnchanged(t *testing.T) {
	compiler := NewCompiler(WithVersion("dev"))
	data := &WorkflowData{Slices: testSkillSlices("skills/rig")}

	output := withCapturedStderr(t, func() {
		compiler.resolveFrontmatterSkillRefs(data, "workflow.md")
	})

	assert.Equal(t, "skills/rig", data.Slices.Skills.References[0].Skill)
	assert.Empty(t, strings.TrimSpace(output))
}

func TestResolveFrontmatterSkillRefs_WarnsAndKeepsUnpinnedRefOnResolutionFailure(t *testing.T) {
	tmpDir := testutil.TempDir(t, "skill-ref-cache-fail")
	cache := NewActionCache(tmpDir)
	resolver := NewActionResolver(cache)
	// Mark this resolution as already failed so ResolveSHA short-circuits without
	// attempting a network call.
	resolver.failedResolutions[formatActionCacheKey("githubnext/does-not-exist", "no-such-ref")] = struct{}{}

	compiler := NewCompiler(WithVersion("dev"))
	compiler.actionCache = cache
	compiler.actionResolver = resolver
	data := &WorkflowData{Slices: testSkillSlices("githubnext/does-not-exist@no-such-ref")}

	output := withCapturedStderr(t, func() {
		compiler.resolveFrontmatterSkillRefs(data, "workflow.md")
	})

	assert.Equal(t, "githubnext/does-not-exist@no-such-ref", data.Slices.Skills.References[0].Skill)
	assert.Contains(t, output, "failed to resolve ref")
	assert.Equal(t, 1, compiler.BatchReport().WarningCount)
}
