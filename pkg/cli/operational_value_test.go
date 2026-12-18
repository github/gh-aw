//go:build !integration

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/lifecycle"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func valueTestTime(t *testing.T, text string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, text)
	require.NoError(t, err)
	return at
}

func valueTestRecord(t *testing.T, output valueOutput) lifecycle.Record {
	t.Helper()
	record, err := lifecycle.Delivered(lifecycle.Identity{
		Host: "github.com", Repository: "github/gh-aw", Workflow: ".github/workflows/schema-feature-coverage.lock.yml",
		RunID: output.RunID, RunAttempt: 1, InvocationID: "safe-outputs", EvidenceID: "item-1",
		Type: "create_pull_request", TargetURL: output.URL,
	}, output.Delivered, output.Delivered, "safe-output-manifest")
	require.NoError(t, err)
	record, err = lifecycle.Observe(record, lifecycle.Observation{
		State: "accepted", Signal: "merged", At: output.Merged, ObservedAt: output.Merged.Add(time.Hour),
		AcceptanceKind: "explicit_human", HumanVerified: true,
	})
	require.NoError(t, err)
	return record
}

func TestOperationalValueAttributionGates(t *testing.T) {
	measurement := schemaCoverageMeasurement{}
	merged := valueTestTime(t, "2026-09-28T16:37:55Z")
	output := valueOutput{PR: 63949, URL: "https://github.com/github/gh-aw/pull/63949", RunID: 36389625388, Delivered: merged.Add(-9 * time.Hour), Merged: merged}
	record := valueTestRecord(t, output)
	tests := []struct {
		name   string
		change func(*valueWindow, *[]valueOutput)
		status string
		reason string
		value  *float64
	}{
		{"attained", func(*valueWindow, *[]valueOutput) {}, "attributed", "all_gates_passed", new(5.0)},
		{"observed zero", func(w *valueWindow, _ *[]valueOutput) { w.Change.Value = new(0.0) }, "attributed", "all_gates_passed", new(0.0)},
		{"no record or merge metadata", func(w *valueWindow, _ *[]valueOutput) { w.Adoption, w.adoptionRecords, w.mergeVerified = nil, 0, false }, "unavailable", "adoption_missing", nil},
		{"merge record without lifecycle record", func(w *valueWindow, _ *[]valueOutput) {
			w.Adoption, w.adoptionRecords, w.producerVerified = nil, 0, true
		}, "attributed", "all_gates_passed", new(5.0)},
		{"merge record without verified producer", func(w *valueWindow, _ *[]valueOutput) {
			w.Adoption, w.adoptionRecords, w.producerVerified = nil, 0, false
		}, "unavailable", "adoption_missing", nil},
		{"version one excludes merge record fallback", func(w *valueWindow, _ *[]valueOutput) {
			w.Policy = defaultValueWindowPolicy()
			w.Policy.Version, w.Policy.Overlap = 1, "workflow"
			w.Adoption, w.adoptionRecords, w.producerVerified = nil, 0, true
		}, "unavailable", "adoption_missing", nil},
		{"ambiguous records do not fall back to merge record", func(w *valueWindow, _ *[]valueOutput) { w.Adoption, w.adoptionRecords = nil, 2 }, "unavailable", "adoption_missing", nil},
		{"automation acceptance", func(w *valueWindow, _ *[]valueOutput) {
			w.Adoption.Adoption.AcceptanceKind, w.Adoption.Adoption.HumanVerified = "automation", false
			w.Adoption.Adoption.Actor = lifecycle.Actor{Login: "github-actions[bot]", Type: "Bot"}
		}, "attributed", "all_gates_passed", new(5.0)},
		{"automation acceptance without actor", func(w *valueWindow, _ *[]valueOutput) {
			w.Adoption.Adoption.AcceptanceKind, w.Adoption.Adoption.HumanVerified = "automation", false
		}, "unavailable", "adoption_missing", nil},
		{"automation acceptance claiming human verification", func(w *valueWindow, _ *[]valueOutput) {
			w.Adoption.Adoption.AcceptanceKind, w.Adoption.Adoption.HumanVerified = "automation", true
			w.Adoption.Adoption.Actor = lifecycle.Actor{Login: "github-actions[bot]", Type: "Bot"}
		}, "unavailable", "adoption_missing", nil},
		{"unsupported lifecycle acceptance kind", func(w *valueWindow, _ *[]valueOutput) {
			w.Adoption.Adoption.AcceptanceKind = "lifecycle"
		}, "unavailable", "adoption_missing", nil},
		{"version one excludes automation acceptance", func(w *valueWindow, _ *[]valueOutput) {
			w.Policy = defaultValueWindowPolicy()
			w.Policy.Version, w.Policy.Overlap = 1, "workflow"
			w.Adoption.Adoption.AcceptanceKind, w.Adoption.Adoption.HumanVerified = "automation", false
			w.Adoption.Adoption.Actor = lifecycle.Actor{Login: "github-actions[bot]", Type: "Bot"}
		}, "unavailable", "adoption_missing", nil},
		{"not merged", func(w *valueWindow, _ *[]valueOutput) { w.Adoption.Adoption.Signal = "completed" }, "unavailable", "adoption_missing", nil},
		{"snapshot only", func(w *valueWindow, _ *[]valueOutput) { w.Survival = nil }, "pending", "post_adoption_window_incomplete", nil},
		{"short survival window", func(w *valueWindow, _ *[]valueOutput) { w.Survival.Through = merged.Add(6 * 24 * time.Hour) }, "pending", "post_adoption_window_incomplete", nil},
		{"cutoff before window end", func(w *valueWindow, _ *[]valueOutput) { w.End = nil }, "pending", "post_adoption_window_incomplete", nil},
		{"fallback", func(w *valueWindow, _ *[]valueOutput) { w.Adoption.Adoption.AcceptanceKind = "fallback_delivery" }, "unavailable", "adoption_missing", nil},
		{"unverified human", func(w *valueWindow, _ *[]valueOutput) { w.Adoption.Adoption.HumanVerified = false }, "unavailable", "adoption_missing", nil},
		{"not native", func(w *valueWindow, _ *[]valueOutput) { w.Adoption.Adoption.Source = "other" }, "unavailable", "adoption_missing", nil},
		{"provider unavailable", func(w *valueWindow, _ *[]valueOutput) { w.Adoption.Adoption.Coverage = "unavailable" }, "unavailable", "adoption_missing", nil},
		{"wrong decision clock", func(w *valueWindow, _ *[]valueOutput) { w.Adoption.Adoption.At = merged.Add(time.Second) }, "unavailable", "adoption_missing", nil},
		{"invalid measurement delta", func(w *valueWindow, _ *[]valueOutput) { w.Change = valueChange{Reason: "schema_population_changed"} }, "unavailable", "schema_population_changed", nil},
		{"touched file with the merged change intact", func(w *valueWindow, _ *[]valueOutput) { w.Survival.Touched = 1 }, "attributed", "all_gates_passed", new(5.0)},
		{"merged change undone", func(w *valueWindow, _ *[]valueOutput) { w.Survival.Touched, w.Survival.Intact = 1, false }, "unavailable", "merged_change_not_intact", nil},
		{"legacy policy rejects any touching commit", func(w *valueWindow, _ *[]valueOutput) {
			w.Policy = defaultValueWindowPolicy()
			w.Policy.Version, w.Policy.Overlap, w.Policy.Survival = 2, "changed_files", "files_untouched"
			w.Survival.Touched = 1
			w.Samples = make([]*valueSnapshot, 14)
			for i := range w.Samples {
				w.Samples[i] = &valueSnapshot{Value: new(1.0)}
			}
		}, "unavailable", "changed_files_touched_in_window", nil},
		{"same-workflow neighbors do not block by default", func(_ *valueWindow, outputs *[]valueOutput) {
			*outputs = append(*outputs, valueOutput{PR: 2, Merged: merged.Add(-valueWindowDuration)}, valueOutput{PR: 3, Merged: merged.Add(valueWindowDuration)})
		}, "attributed", "all_gates_passed", new(5.0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adoption := record
			window := valueWindow{
				PR: output.PR, MergedAt: merged, Change: valueChange{Value: new(5.0)},
				Before: valueSnapshot{Value: new(0.0)}, After: valueSnapshot{Value: new(5.0)},
				Adoption: &adoption, End: &valueSnapshot{At: merged.Add(valueWindowDuration), Value: new(5.0)}, Survival: &valueSurvival{Through: merged.Add(valueWindowDuration), Intact: true},
				mergeVerified: true, adoptionRecords: 1,
			}
			outputs := []valueOutput{output}
			tt.change(&window, &outputs)
			assessValueWindow(&window, outputs)
			assert.Equal(t, tt.status, window.Status)
			assert.Equal(t, tt.reason, window.Reason)
			assert.Equal(t, tt.value, window.Attributed)
			if tt.reason == "adoption_missing" {
				assert.Empty(t, window.AcceptanceKind)
			}
			if window.Status == "attributed" {
				want := "merge_record"
				if window.Adoption != nil {
					want = window.Adoption.Adoption.AcceptanceKind
				}
				assert.Equal(t, want, window.AcceptanceKind)
			}
		})
	}
	for _, change := range []func(*lifecycle.Record){
		func(r *lifecycle.Record) { r.Host = "elsewhere.example" },
		func(r *lifecycle.Record) { r.Repository = "other/repo" },
		func(r *lifecycle.Record) { r.RunID++ },
		func(r *lifecycle.Record) { r.Workflow = ".github/workflows/other.lock.yml" },
		func(r *lifecycle.Record) { r.TargetURL += "0" },
		func(r *lifecycle.Record) { r.Type = "create_issue" },
	} {
		mismatch := record
		change(&mismatch)
		found, matches := findValueAdoption(measurement.definition(), output, map[string]lifecycle.Record{"wrong": mismatch})
		assert.Nil(t, found)
		assert.Zero(t, matches)
	}
	cased := record
	cased.Host, cased.Repository = "GitHub.com", "GitHub/Gh-Aw"
	found, matches := findValueAdoption(measurement.definition(), output, map[string]lifecycle.Record{"cased": cased})
	require.NotNil(t, found)
	assert.Equal(t, 1, matches)
	found, matches = findValueAdoption(measurement.definition(), output, map[string]lifecycle.Record{"one": record, "two": record})
	assert.Nil(t, found, "ambiguous deliveries cannot establish attribution")
	assert.Equal(t, 2, matches)
}

func valueTestGit(t *testing.T) (valueGit, func(string, map[string]string) string) {
	t.Helper()
	git := valueGit{ctx: t.Context(), dir: t.TempDir()}
	_, err := git.run("init", "--initial-branch=main")
	require.NoError(t, err)
	_, err = git.run("remote", "add", "origin", "https://github.com/github/gh-aw")
	require.NoError(t, err)
	// Presentation settings must not leak into the diffs the report parses.
	for _, setting := range [][2]string{{"color.diff", "always"}, {"diff.noprefix", "true"}, {"diff.relative", "true"}} {
		_, err = git.run("config", setting[0], setting[1])
		require.NoError(t, err)
	}
	commit := func(clock string, files map[string]string) string {
		t.Helper()
		for name, content := range files {
			path := filepath.Join(git.dir, name)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		}
		_, err := git.run("add", ".")
		require.NoError(t, err)
		cmd := exec.CommandContext(t.Context(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
			"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "fixture")
		cmd.Dir = git.dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+clock, "GIT_COMMITTER_DATE="+clock)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		sha, err := git.run("rev-parse", "HEAD")
		require.NoError(t, err)
		return sha
	}
	return git, commit
}

func TestOperationalValueGitReplay(t *testing.T) {
	measurement := schemaCoverageMeasurement{}
	git, commit := valueTestGit(t)
	parent := commit("2026-09-20T12:00:00Z", map[string]string{
		"pkg/parser/schemas/main_workflow_schema.json": `{"properties":{"a":{},"b":{},"c":{}}}`,
		".github/workflows/base.md":                    "a:\n  b:\n",       // Only column-zero fields count.
		"schema-demos/nested/b.md":                     "```aw\nb:\n```\n", // Code fences count, as in the slides.
	})
	before, err := measurement.measure(git, parent)
	require.NoError(t, err)
	assert.Equal(t, 2, before.Coverage.Covered)
	assert.Equal(t, []string{"c"}, before.Coverage.Missing)
	merge := commit("2026-09-28T16:37:55Z", map[string]string{"schema-demos/c[1].md": "c:\n"})
	tip := commit("2026-10-10T12:00:00Z", map[string]string{"unrelated.txt": "not a demo"})
	cutoff := valueTestTime(t, "2026-10-06T12:00:00Z")
	resolved, err := git.prepare(measurement.definition(), "main", cutoff)
	require.NoError(t, err)
	assert.Equal(t, tip, resolved)
	output := valueOutput{PR: 1, URL: "https://github.com/github/gh-aw/pull/1", RunID: 42, Delivered: valueTestTime(t, "2026-09-28T07:00:00Z"), Merged: valueTestTime(t, "2026-09-28T16:37:55Z"), SHA: merge, base: parent}
	record := valueTestRecord(t, output)
	window, err := buildValueWindow(git, measurement, tip, output, cutoff, []valueOutput{output}, map[string]lifecycle.Record{record.ID: record})
	require.NoError(t, err)
	assert.Equal(t, "attributed", window.Status)
	require.NotNil(t, window.Attributed)
	assert.InDelta(t, 1.0, *window.Attributed, 1e-12)
	assert.Equal(t, []string{"c"}, window.Change.Coverage.Closed)
	require.Len(t, window.Samples, 14)
	for i, sample := range window.Samples {
		require.NotNil(t, sample)
		expected := 2
		if i >= 7 {
			expected = 3
		}

		assert.Equal(t, expected, sample.Coverage.Covered)
	}
	require.NotNil(t, window.Survival)
	assert.Zero(t, window.Survival.Touched)
	assert.True(t, window.Survival.Intact)
	assert.Equal(t, 1, window.Survival.Files)
	pending, err := buildValueWindow(git, measurement, tip, output, output.Merged.Add(2*24*time.Hour), []valueOutput{output}, nil)
	require.NoError(t, err)
	assert.Equal(t, "pending", pending.Status)
	assert.Nil(t, pending.End)
	assert.Nil(t, pending.Samples[10])
	assert.Nil(t, pending.Attributed)
	// A similarly named file must not match the brackets as a glob.
	tip = commit("2026-10-11T12:00:00Z", map[string]string{"schema-demos/c1.md": "a:\n"})
	survival, err := git.survival(tip, parent, merge, valueTestTime(t, "2026-10-12T12:00:00Z"))
	require.NoError(t, err)
	assert.Zero(t, survival.Touched)
	tip = commit("2026-10-12T12:00:00Z", map[string]string{"schema-demos/c[1].md": "c:\nchanged\n"})
	survival, err = git.survival(tip, parent, merge, valueTestTime(t, "2026-10-13T12:00:00Z"))
	require.NoError(t, err)
	assert.Equal(t, 1, survival.Touched)
	assert.True(t, survival.Intact, "appending to the file the merge created keeps its line")
	// A later commit may edit the same file elsewhere; the merge's own lines still stand.
	_, err = git.run("config", "color.diff", "always")
	require.NoError(t, err)
	_, err = git.run("config", "diff.noprefix", "true")
	require.NoError(t, err)
	_, err = git.run("config", "diff.relative", "true")
	require.NoError(t, err)
	lines := func(edit map[int]string) string {
		var b strings.Builder
		for i := 1; i <= 12; i++ {
			if s, ok := edit[i]; ok {
				b.WriteString(s + "\n")
			} else {
				fmt.Fprintf(&b, "line %d\n", i)
			}
		}
		return b.String()
	}
	base := commit("2026-10-14T12:00:00Z", map[string]string{"notes.md": lines(nil)})
	merged := commit("2026-10-15T12:00:00Z", map[string]string{"notes.md": lines(map[int]string{2: "merged"})})
	commit("2026-10-16T12:00:00Z", map[string]string{"notes.md": lines(map[int]string{2: "merged", 11: "neighbor"})})
	survival, err = git.survival("main", base, merged, valueTestTime(t, "2026-10-17T12:00:00Z"))
	require.NoError(t, err)
	assert.Equal(t, 1, survival.Touched)
	assert.True(t, survival.Intact, "an edit elsewhere in the file leaves the merged change intact")
	commit("2026-10-17T12:00:00Z", map[string]string{"notes.md": lines(map[int]string{2: "reworked", 11: "neighbor"})})
	survival, err = git.survival("main", base, merged, valueTestTime(t, "2026-10-18T12:00:00Z"))
	require.NoError(t, err)
	assert.Equal(t, 2, survival.Touched)
	assert.False(t, survival.Intact, "rewriting the merged line undoes it")
	legacy, err := resolveValueWindowPolicy(&valueRecipe{Version: 2})
	require.NoError(t, err)
	legacySurvival, err := git.survival("main", base, merged, valueTestTime(t, "2026-10-18T12:00:00Z"), legacy)
	require.NoError(t, err)
	assert.False(t, legacySurvival.Intact, "version-2 policy preserves the files-untouched survival rule")
	// Identical content elsewhere in the file cannot stand in for a reverted change.
	block := func(first string) string {
		return "ctx1\nctx2\nctx3\n" + first + "\nctx4\nctx5\nctx6\n" + "ctx1\nctx2\nctx3\nnew\nctx4\nctx5\nctx6\n"
	}
	base = commit("2026-10-19T12:00:00Z", map[string]string{"blocks.md": block("old")})
	merged = commit("2026-10-20T12:00:00Z", map[string]string{"blocks.md": block("new")})
	commit("2026-10-21T12:00:00Z", map[string]string{"blocks.md": block("old")})
	survival, err = git.survival("main", base, merged, valueTestTime(t, "2026-10-22T12:00:00Z"))
	require.NoError(t, err)
	assert.False(t, survival.Intact, "a reverted block must not match an identical block elsewhere")
	// A later commit restoring lines the merge deleted undoes the deletion.
	base = commit("2026-10-23T12:00:00Z", map[string]string{"gone.md": "keep\ndrop\nkeep too\n"})
	merged = commit("2026-10-24T12:00:00Z", map[string]string{"gone.md": "keep\nkeep too\n"})
	commit("2026-10-25T12:00:00Z", map[string]string{"gone.md": "keep\ndrop\nkeep too\n"})
	survival, err = git.survival("main", base, merged, valueTestTime(t, "2026-10-26T12:00:00Z"))
	require.NoError(t, err)
	assert.False(t, survival.Intact, "restoring deleted lines undoes the merge")
	_, err = git.prepare(measurement.definition(), "main", valueTestTime(t, "2026-12-01T12:00:00Z"))
	require.ErrorContains(t, err, "does not cover")
	_, err = git.prepare(measurement.definition(), "--help", cutoff)
	require.ErrorContains(t, err, "must not start")
}

func TestOperationalValueDefaultOverlap(t *testing.T) {
	for _, shared := range []bool{false, true} {
		name := "disjoint files"
		if shared {
			name = "shared file"
		}
		t.Run(name, func(t *testing.T) {
			git, commit := valueTestGit(t)
			commit("2026-09-20T12:00:00Z", map[string]string{
				"pkg/parser/schemas/main_workflow_schema.json": `{"properties":{"a":{},"b":{},"c":{}}}`,
				".github/workflows/base.md":                    "a:\n",
			})
			first := commit("2026-09-28T12:00:00Z", map[string]string{"schema-demos/b.md": "b:\n"})
			secondFiles := map[string]string{"schema-demos/c.md": "c:\n"}
			if shared {
				secondFiles = map[string]string{"schema-demos/b.md": "b:\nc:\n"}
			}
			second := commit("2026-09-29T12:00:00Z", secondFiles)
			tip := commit("2026-10-10T12:00:00Z", nil)
			dir := t.TempDir()
			t.Setenv("GH_AW_TEST_VALUE_RESPONSES", dir)
			installOutcomeAPIFixture(t, `case "$6" in
repos/github/gh-aw/pulls/1) cat "$GH_AW_TEST_VALUE_RESPONSES/1.json" ;;
repos/github/gh-aw/pulls/2) cat "$GH_AW_TEST_VALUE_RESPONSES/2.json" ;;
*) exit 1 ;;
esac`)
			var outputs []valueOutput
			records := make(map[string]lifecycle.Record)
			for i, sha := range []string{first, second} {
				pr := i + 1
				merged := valueTestTime(t, "2026-09-28T12:00:00Z").Add(valueDays(i))
				output := valueOutput{PR: pr, URL: fmt.Sprintf("https://github.com/github/gh-aw/pull/%d", pr), RunID: int64(pr),
					Delivered: merged.Add(-time.Hour), Merged: merged, producerVerified: true}
				payload, err := json.Marshal(map[string]any{"html_url": output.URL, "merged_at": merged, "merge_commit_sha": sha, "commits": 1})
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", pr)), payload, 0o600))
				outputs = append(outputs, output)
				if pr == 1 { // PR 2 has no lifecycle record; its merge metadata and pinned author establish adoption.
					record := valueTestRecord(t, output)
					records[record.ID] = record
				}
			}
			options := valueReportOptions{Start: valueTestTime(t, "2026-09-21T12:00:00Z"), End: valueTestTime(t, "2026-10-07T12:00:00Z")}
			options.ObservedAt = options.End
			report, err := buildOperationalValueReport(git, schemaCoverageMeasurement{}, tip, options, outputs, records)
			require.NoError(t, err)
			require.Len(t, report.Windows, 2)
			if shared { // The second merge appends to the file the first created; the first merge's line still stands.
				assert.Equal(t, 1, report.Windows[0].Survival.Touched)
				assert.True(t, report.Windows[0].Survival.Intact)
			}
			for _, window := range report.Windows {
				assert.Equal(t, "all_gates_passed", window.Reason)
				assert.Equal(t, new(1.0), window.Attributed)
			}
			assert.Equal(t, "explicit_human", report.Windows[0].AcceptanceKind)
			assert.Equal(t, "merge_record", report.Windows[1].AcceptanceKind)
			assert.Equal(t, new(2.0), report.AttributedValue)
		})
	}
}

func TestOperationalValueReportAndSearch(t *testing.T) {
	measurement := schemaCoverageMeasurement{}
	git, commit := valueTestGit(t)
	commit("2026-09-20T12:00:00Z", map[string]string{
		"pkg/parser/schemas/main_workflow_schema.json": `{"properties":{"a":{},"b":{}}}`,
		".github/workflows/base.md":                    "a:\n",
	})
	merge := commit("2026-09-28T16:37:55Z", map[string]string{"schema-demos/b.md": "b:\n"})
	tip := commit("2026-10-10T12:00:00Z", nil)
	response := filepath.Join(t.TempDir(), "response.json")
	t.Setenv("GH_AW_TEST_VALUE_RESPONSE", response)
	installOutcomeAPIFixture(t, "cat \"$GH_AW_TEST_VALUE_RESPONSE\"\n")
	footer := "<!-- gh-aw-agentic-workflow: Coverage, workflow_id: schema-feature-coverage, run: https://github.com/github/gh-aw/actions/runs/42 -->"
	item := map[string]any{
		"number": 1, "html_url": "https://github.com/github/gh-aw/pull/1", "body": footer,
		"created_at": "2026-09-28T07:00:00Z", "user": map[string]string{"login": "github-actions[bot]", "type": "Bot"},
		"pull_request": map[string]string{"merged_at": "2026-09-28T16:37:55Z"},
	}
	writeResponse := func(data any) {
		t.Helper()
		content, err := json.Marshal(data)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(response, content, 0o600))
	}
	search := map[string]any{"total_count": 1, "incomplete_results": false, "items": []any{item}}
	writeResponse(search)
	outputs, err := collectValueOutputs(t.Context(), measurement.definition())
	require.NoError(t, err)
	require.Len(t, outputs, 1)
	assert.Equal(t, int64(42), outputs[0].RunID)
	assert.False(t, outputs[0].producerVerified, "an unpinned PR author is not producer identity evidence")
	record := valueTestRecord(t, outputs[0])
	writeResponse(map[string]any{"html_url": outputs[0].URL, "merged_at": outputs[0].Merged, "merge_commit_sha": merge, "commits": 1})
	start, end, err := operationalValueDates(operationalValueConfig{Start: "2026-09-21", End: "2026-10-06"}, valueTestTime(t, "2026-11-17T12:00:00Z"))
	require.NoError(t, err)
	options := valueReportOptions{Start: start, End: end, ObservedAt: end}
	report, err := buildOperationalValueReport(git, measurement, tip, options, outputs, map[string]lifecycle.Record{record.ID: record})
	require.NoError(t, err)
	require.Len(t, report.Weekly, 4)
	assert.Equal(t, start, report.Weekly[0].At)
	assert.Equal(t, end, report.Weekly[3].At)
	assert.Equal(t, &valueCohort{Fields: []string{"a", "b"}, Before: 1, After: 2}, report.Cohort)
	require.NotNil(t, report.AttributedValue)
	assert.InDelta(t, 1.0, *report.AttributedValue, 1e-12)
	assert.Equal(t, "complete", report.AttributionCoverage)
	var text bytes.Buffer
	require.NoError(t, renderOperationalValueReport(&text, measurement, report))
	assert.Contains(t, text.String(), "verified subtotal")
	report, err = buildOperationalValueReport(git, measurement, tip, options, outputs, nil)
	require.NoError(t, err)
	require.Len(t, report.Windows, 1)
	assert.Equal(t, "adoption_missing", report.Windows[0].Reason, "unverified PR authors cannot establish producer identity")
	assert.Nil(t, report.AttributedValue)
	verifiedOutputs := append([]valueOutput(nil), outputs...)
	verifiedOutputs[0].producerVerified = true
	report, err = buildOperationalValueReport(git, measurement, tip, options, verifiedOutputs, nil)
	require.NoError(t, err)
	assert.Equal(t, "merge_record", report.Windows[0].AcceptanceKind, "pinned producer identity plus verified merge metadata establishes record-less adoption")
	assert.Equal(t, new(1.0), report.AttributedValue)
	fallback := record
	fallback.Adoption.AcceptanceKind = "fallback_delivery"
	report, err = buildOperationalValueReport(git, measurement, tip, options, outputs, map[string]lifecycle.Record{fallback.ID: fallback})
	require.NoError(t, err)
	assert.Equal(t, "adoption_missing", report.Windows[0].Reason, "a delivery fallback record is not overridden by merge metadata")
	assert.Nil(t, report.AttributedValue)
	assert.Equal(t, "unavailable", report.AttributionCoverage)
	recipe := &valueRecipe{Author: "app/github-actions", AuthorLogin: "github-actions[bot]"}
	user := item["user"]
	item["user"] = map[string]string{"login": "someone-else"}
	writeResponse(search)
	_, err = collectValueOutputs(t.Context(), measurement.definition(), recipe)
	require.ErrorContains(t, err, "does not match recipe author_login")
	item["user"] = user
	item["body"] = "unrelated search hit with no producer footer"
	writeResponse(search)
	unrelated, err := collectValueOutputs(t.Context(), measurement.definition())
	require.NoError(t, err)
	assert.Empty(t, unrelated)
	for _, mutation := range []func(){
		func() { item["body"] = footer; search["incomplete_results"] = true },
		func() { search["incomplete_results"] = false; search["total_count"] = 1001 },
		func() { search["total_count"] = 2; search["items"] = []any{item, item} },
	} {
		mutation()
		writeResponse(search)
		_, err := collectValueOutputs(t.Context(), measurement.definition())
		require.Error(t, err)
	}
	require.NoError(t, os.WriteFile(response, []byte("not JSON"), 0o600))
	_, err = collectValueOutputs(t.Context(), measurement.definition())
	require.ErrorContains(t, err, "decode search/issues")
}

func TestOperationalValueInputFailures(t *testing.T) {
	measurement := schemaCoverageMeasurement{}
	now := valueTestTime(t, "2026-11-18T04:00:00Z")
	for _, config := range []operationalValueConfig{
		{Start: "2026-11-18", End: "2026-11-18"},
		{Start: "2026-11-17", End: "2026-11-16"},
		{Start: "invalid", End: "2026-11-17"},
		{Start: "2020-01-01", End: "2026-11-17"},
	} {
		_, _, err := operationalValueDates(config, now)
		require.Error(t, err)
	}
	_, end, err := operationalValueDates(operationalValueConfig{Start: "2026-03-22"}, now)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-17T12:00:00Z", end.Format(time.RFC3339))
	command := NewValueCommand()
	command.SetArgs([]string{"other workflow", "--repo", "acme/repo"})
	err = command.Execute()
	require.ErrorContains(t, err, "workflow must be a workflow ID")
	git, commit := valueTestGit(t)
	empty := commit("2026-09-20T12:00:00Z", map[string]string{
		"pkg/parser/schemas/main_workflow_schema.json": `{"properties":{}}`,
	})
	_, err = measurement.measure(git, empty)
	require.ErrorContains(t, err, "empty schema population")
	missing := commit("2026-09-21T12:00:00Z", map[string]string{
		"pkg/parser/schemas/main_workflow_schema.json": `{"properties":{"a":{}}}`,
	})
	_, err = measurement.measure(git, missing)
	require.ErrorContains(t, err, "Markdown inventory")
	zero := commit("2026-09-22T12:00:00Z", map[string]string{
		".github/workflows/empty.md": "# No schema fields covered\n",
	})
	snapshot, err := measurement.measure(git, zero)
	require.NoError(t, err)
	assert.Equal(t, new(0.0), snapshot.Value, "an observed inventory with no matches is zero, not unavailable")
	require.NoError(t, os.WriteFile(filepath.Join(git.dir, ".git", "shallow"), fmt.Appendf(nil, "%s\n", missing), 0o600))
	_, err = git.prepare(measurement.definition(), "main", now)
	require.ErrorContains(t, err, "requires full Git history")
	assert.NotContains(t, err.Error(), "fetch --unshallow", "the command must not fetch implicitly")
}
func TestOperationalValueDailyEvidence(t *testing.T) {
	git, commit := valueTestGit(t)
	m := schemaCoverageMeasurement{}
	commit("2026-09-20T07:00:00Z", map[string]string{
		"pkg/parser/schemas/main_workflow_schema.json": `{"properties":{"a":{}}}`,
		"schema-demos/example.md":                      "no example yet",
	})
	tip := commit("2026-09-22T07:00:00Z", map[string]string{"schema-demos/example.md": "a:\n"})
	start := valueTestTime(t, "2026-09-21T12:00:00Z")
	end := start.Add(48 * time.Hour)
	record := valueTestRecord(t, valueOutput{RunID: 1, URL: "https://github.com/github/gh-aw/pull/1",
		Delivered: start.Add(-time.Hour), Merged: start.Add(time.Minute)})
	atNoon := valueTestRecord(t, valueOutput{RunID: 2, URL: "https://github.com/github/gh-aw/pull/2",
		Delivered: start, Merged: start.Add(24 * time.Hour)})
	foreign, fallback := record, record
	foreign.Workflow = "other"
	fallback.Adoption.AcceptanceKind = "fallback_delivery"
	records := map[string]lifecycle.Record{"1": record, "2": atNoon, "3": foreign, "4": fallback}
	opts := valueReportOptions{Start: start, End: end, ObservedAt: end, Daily: true}
	report, err := buildOperationalValueReport(git, m, tip, opts, nil, records)
	require.NoError(t, err)
	require.Len(t, report.Daily, 3)
	assert.Equal(t, new(0.0), report.Daily[0].Snapshot.Value)
	assert.Nil(t, report.Daily[0].RetainedAcceptances)
	assert.Equal(t, new(1.0), report.Daily[1].Snapshot.Value)
	assert.Equal(t, new(2), report.Daily[1].RetainedAcceptances)
	assert.Equal(t, "retained_subset", report.Daily[1].AcceptanceCoverage)
	assert.Equal(t, "unknown", report.Daily[2].AcceptanceCoverage)
	var text bytes.Buffer
	require.NoError(t, renderOperationalValueReport(&text, m, report))
	assert.Contains(t, text.String(), "Retained human acceptances")
	opts.Daily = false
	original, err := buildOperationalValueReport(git, m, tip, opts, nil, records)
	require.NoError(t, err)
	report.Daily = nil
	assert.Equal(t, original, report)
}
