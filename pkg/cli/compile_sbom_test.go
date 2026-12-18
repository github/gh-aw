//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestCompileSBOMCompanion(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	t.Chdir(root)
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	source := filepath.Join(dir, "test.md")
	content := "---\non:\n  workflow_dispatch:\n  manual-approval: approvals\nengine: copilot\nstrict: false\n---\nTest.\n"
	require.NoError(t, os.WriteFile(source, []byte(content), 0o644))
	config := CompileConfig{MarkdownFiles: []string{source}}
	_, err := CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	lockFile := filepath.Join(dir, "test.lock.yml")
	lock, err := os.ReadFile(lockFile)
	require.NoError(t, err)
	require.NotContains(t, string(lock), "# gh-aw-rai-assessment: ")
	companion := compileSBOMPath(lockFile)
	_, err = os.Stat(companion)
	require.True(t, os.IsNotExist(err), "default compile must not emit SBOM")

	config.SBOM = true
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	lockWithSBOM, err := os.ReadFile(lockFile)
	require.NoError(t, err)
	var withoutSBOM strings.Builder
	for _, line := range strings.SplitAfter(string(lockWithSBOM), "\n") {
		if !strings.HasPrefix(line, "# gh-aw-sbom-entry: ") && !strings.HasPrefix(line, "# gh-aw-rai-assessment: ") {
			withoutSBOM.WriteString(line)
		}
	}
	require.Equal(t, string(lock), withoutSBOM.String(), "--sbom must preserve the generated lock")
	exported, err := os.ReadFile(companion)
	require.NoError(t, err)
	expected, err := workflow.ExportSBOM(lockWithSBOM, filepath.Base(lockFile))
	require.NoError(t, err)
	require.Equal(t, expected, exported, "historical exact-lock regeneration must match")
	require.NoError(t, bom.Validate(exported))
	raiRecord, err := bom.RAIRecordFromSBOM(exported)
	require.NoError(t, err)
	require.NotNil(t, raiRecord)
	require.Equal(t, "compile_assessment", raiRecord.Phase)
	require.NotNil(t, raiRecord.Assessment)
	require.Equal(t, "Microsoft Responsible AI Standard v2", raiRecord.Assessment.Standard)
	require.Len(t, raiRecord.Assessment.Findings, 9)
	var presentGoals []string
	for _, finding := range raiRecord.Assessment.Findings {
		if finding.Status == "present" {
			presentGoals = append(presentGoals, finding.Goal)
		} else {
			require.Equal(t, "needs_review", finding.Status)
		}
	}
	require.Equal(t, []string{"A5"}, presentGoals)
	require.NoError(t, bom.CheckBinding(exported, lockWithSBOM, workflow.SBOMWorkflowHash(lockWithSBOM)))

	config.SBOM = false
	config.Validate = true
	config.ExplicitBoolFlags = map[string]bool{"validate": true}
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err, "equivalent --validate must retain the bound headers")
	validatedLock, err := os.ReadFile(lockFile)
	require.NoError(t, err)
	require.Equal(t, lockWithSBOM, validatedLock)
	require.NoError(t, validateCompileSBOM(lockFile))

	config.SBOM = true
	config.NoEmit = true
	require.NoError(t, os.Remove(companion))
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	_, err = os.Stat(companion)
	require.True(t, os.IsNotExist(err), "--no-emit --sbom must not create companion")
	noEmitLock, err := os.ReadFile(lockFile)
	require.NoError(t, err)
	require.Equal(t, lockWithSBOM, noEmitLock, "--no-emit --sbom must not rewrite the lock")
	require.NoError(t, os.WriteFile(companion, exported, 0o644))
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	unchanged, err := os.ReadFile(companion)
	require.NoError(t, err)
	require.Equal(t, exported, unchanged)

	require.NoError(t, os.WriteFile(lockFile, append(lockWithSBOM, '\n'), 0o644))
	config.SBOM = false
	config.Validate = true
	_, err = CompileWorkflows(context.Background(), config)
	require.Error(t, err, "validation must reject stale companion without --sbom")
	require.ErrorContains(t, validateCompileSBOM(lockFile), "stale workflow SBOM")

	config.NoEmit = false
	config.SBOM = true
	_, err = CompileWorkflows(context.Background(), config)
	require.NoError(t, err, "--sbom repairs stale companions")
	require.NoError(t, validateCompileSBOM(lockFile))

	config.NoEmit = true
	config.SBOM = false
	require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\n---\nChanged body.\n"), 0o644))
	_, err = CompileWorkflows(context.Background(), config)
	require.Error(t, err, "no-emit validation must compare current source with companion body binding")
}

func TestCompileSBOMInternalValidationDoesNotCheckCompanion(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	t.Chdir(root)
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	source := filepath.Join(dir, "test.md")
	require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\n---\nTest.\n"), 0o644))
	config := CompileConfig{MarkdownFiles: []string{source}, SBOM: true}
	_, err := CompileWorkflows(context.Background(), config)
	require.NoError(t, err)
	lockFile := filepath.Join(dir, "test.lock.yml")
	require.NoError(t, os.WriteFile(compileSBOMPath(lockFile), []byte("stale"), 0o644))
	err = maybeRecompileWorkflowOverride(context.Background(), lockFile, RunOptions{EngineOverride: "claude"})
	require.NoError(t, err, "internal validation must not reject an existing stale companion")
	config.SBOM = false
	config.Validate = true
	config.ExplicitBoolFlags = map[string]bool{"validate": true}
	_, err = CompileWorkflows(context.Background(), config)
	require.Error(t, err, "explicit validation must reject the stale companion")
	config.ExplicitBoolFlags = nil
	config.NoEmit = true
	_, err = CompileWorkflows(context.Background(), config)
	require.Error(t, err, "read-only validation must reject the stale companion")
}

func TestCompileSBOMValidationModes(t *testing.T) {
	require.False(t, (CompileConfig{Validate: true}).validateSBOM())
	require.True(t, (CompileConfig{Validate: true, NoEmit: true}).validateSBOM())
	require.True(t, applyDevelopmentCompileMode(CompileConfig{DryRun: true}).validateSBOM())
	require.True(t, (CompileConfig{Validate: true, ExplicitBoolFlags: map[string]bool{"validate": true}}).validateSBOM())
	dir := t.TempDir()
	lock := filepath.Join(dir, "test.lock.yml")
	require.NoError(t, os.WriteFile(lock, []byte("name: dry-run\n"), 0o644))
	require.NoError(t, os.WriteFile(compileSBOMPath(lock), []byte("baseline"), 0o644))
	require.NoError(t, finishCompileSBOM(CompileConfig{Validate: true, DryRun: true}, []ValidationResult{{Valid: true, CompiledFile: lock}}))
}

func TestCompileSBOMSameBasenameUsesOwnWorkflowData(t *testing.T) {
	root := t.TempDir()
	results := make([]ValidationResult, 0, 2)
	for _, name := range []string{"first", "second"} {
		dir := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		lockFile := filepath.Join(dir, "test.lock.yml")
		require.NoError(t, os.WriteFile(lockFile, []byte("name: test\njobs: {}\n"), 0o640))
		data := &workflow.WorkflowData{WorkflowID: "test", Document: workflow.WorkflowDocument{ImportedFiles: []string{name + ".md"}}}
		results = append(results, ValidationResult{Valid: true, CompiledFile: lockFile, workflowData: data})
	}
	require.NoError(t, finishCompileSBOM(CompileConfig{SBOM: true}, results))
	for i, name := range []string{"first", "second"} {
		lock, err := os.ReadFile(results[i].CompiledFile)
		require.NoError(t, err)
		require.Contains(t, string(lock), name+".md")
		other := []string{"second.md", "first.md"}[i]
		require.NotContains(t, string(lock), other)
		companion, err := os.ReadFile(compileSBOMPath(results[i].CompiledFile))
		require.NoError(t, err)
		require.Contains(t, string(companion), name+".md")
		require.NotContains(t, string(companion), other)
		info, err := os.Stat(results[i].CompiledFile)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
		info, err = os.Stat(compileSBOMPath(results[i].CompiledFile))
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o644), info.Mode().Perm())
	}
	require.NoError(t, os.Chmod(compileSBOMPath(results[0].CompiledFile), 0o640))
	require.NoError(t, finishCompileSBOM(CompileConfig{SBOM: true}, results))
	info, err := os.Stat(compileSBOMPath(results[0].CompiledFile))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}

func TestCompileSBOMSameBasenameEndToEnd(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	t.Chdir(root)
	var sources []string
	for _, name := range []string{"first", "second"} {
		dir := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".md"), []byte("---\n---\nShared.\n"), 0o644))
		source := filepath.Join(dir, "test.md")
		content := "---\non: workflow_dispatch\nengine: copilot\nstrict: false\nimports:\n  - " + name + ".md\n---\nTest.\n"
		require.NoError(t, os.WriteFile(source, []byte(content), 0o644))
		sources = append(sources, source)
	}
	_, err := CompileWorkflows(context.Background(), CompileConfig{MarkdownFiles: sources, SBOM: true})
	require.NoError(t, err)
	for i, name := range []string{"first", "second"} {
		lockFile := filepath.Join(root, name, "test.lock.yml")
		companion, err := os.ReadFile(compileSBOMPath(lockFile))
		require.NoError(t, err)
		require.Contains(t, string(companion), name+".md")
		require.NotContains(t, string(companion), []string{"second.md", "first.md"}[i])
		require.NoError(t, validateCompileSBOM(lockFile))
	}
}

func TestCompileSBOMFinalLockBinding(t *testing.T) {
	root := t.TempDir()
	lockFile := filepath.Join(root, "workflow.lock.yml")
	original := []byte("name: workflow\njobs: {}\n")
	require.NoError(t, os.WriteFile(lockFile, original, 0o644))
	results := []ValidationResult{{Valid: true, CompiledFile: lockFile}}
	config := CompileConfig{SBOM: true}
	require.NoError(t, finishCompileSBOM(config, results))
	first, err := os.ReadFile(compileSBOMPath(lockFile))
	require.NoError(t, err)
	final := append(original, []byte("# actions-lock postprocessing\n")...)
	require.NoError(t, os.WriteFile(lockFile, final, 0o644))
	require.NoError(t, finishCompileSBOM(config, results))
	second, err := os.ReadFile(compileSBOMPath(lockFile))
	require.NoError(t, err)
	require.NotEqual(t, first, second)
	require.NoError(t, bom.CheckBinding(second, final, workflow.SBOMWorkflowHash(final)))

	require.Equal(t, filepath.Join(root, "workflow.lock.cdx.json"), compileSBOMPath(lockFile))
	require.NoError(t, os.Remove(compileSBOMPath(lockFile)))
	require.NoError(t, finishCompileSBOM(CompileConfig{SBOM: true, ReadOnly: true}, results))
	_, err = os.Stat(compileSBOMPath(lockFile))
	require.True(t, os.IsNotExist(err))

	if runtime.GOOS != "windows" {
		target := filepath.Join(root, "unrelated.json")
		require.NoError(t, os.WriteFile(target, []byte("preserve"), 0o644))
		require.NoError(t, os.Symlink(target, compileSBOMPath(lockFile)))
		require.NoError(t, finishCompileSBOM(CompileConfig{SBOM: true}, results))
		preserved, err := os.ReadFile(target)
		require.NoError(t, err)
		require.Equal(t, "preserve", string(preserved))
		info, err := os.Lstat(compileSBOMPath(lockFile))
		require.NoError(t, err)
		require.Zero(t, info.Mode()&os.ModeSymlink)
	}
}

func TestCompileSBOMIncludesCompilerAndRuntimeEntries(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, initTestGitRepo(root))
	t.Chdir(root)
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))

	source := filepath.Join(dir, "runtime.md")
	content := `---
on: workflow_dispatch
engine: copilot
strict: false
steps:
  - name: Check python
    run: python3 --version
---

# Runtime SBOM Test

Run python.
`
	require.NoError(t, os.WriteFile(source, []byte(content), 0o644))

	_, err := CompileWorkflows(context.Background(), CompileConfig{
		MarkdownFiles: []string{source},
		SBOM:          true,
	})
	require.NoError(t, err)

	lockFile := filepath.Join(dir, "runtime.lock.yml")
	companion := compileSBOMPath(lockFile)
	exported, err := os.ReadFile(companion)
	require.NoError(t, err)
	require.NoError(t, bom.Validate(exported))
	require.NoError(t, validateCompileSBOM(lockFile))

	lockContent, err := os.ReadFile(lockFile)
	require.NoError(t, err)
	require.Contains(t, string(lockContent), `"Kind":"compiler"`)
	require.Contains(t, string(lockContent), `"Name":"gh-aw"`)
	require.Contains(t, string(lockContent), `"Kind":"runtime"`)
	require.Contains(t, string(lockContent), `"Name":"python"`)

	var doc struct {
		Components []struct {
			Type    string `json:"type"`
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"components"`
	}
	require.NoError(t, json.Unmarshal(exported, &doc))
	var hasCompiler, hasPython bool
	for _, component := range doc.Components {
		if component.Type == "application" && component.Name == "gh-aw" && component.Version != "" {
			hasCompiler = true
		}
		if component.Type == "platform" && component.Name == "python" && component.Version != "" {
			hasPython = true
		}
	}
	require.True(t, hasCompiler, "exported SBOM must include compiler entry")
	require.True(t, hasPython, "exported SBOM must include detected python runtime entry")
}
