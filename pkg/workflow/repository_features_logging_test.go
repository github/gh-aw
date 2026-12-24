//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetRepositoryFeaturesLogOnce(t *testing.T) {
	const repo = "owner/worker-notices"
	key := repositoryFeaturesCacheKey(repo, "github.com")
	features := RepositoryFeatures{HasIssues: true, HasDiscussions: true}
	repositoryFeaturesCache.Store(key, &features)
	t.Cleanup(func() {
		repositoryFeaturesCache.Delete(key)
		repositoryFeaturesLoggedCache.Delete(key)
	})
	var output strings.Builder
	parent := NewCompiler(WithDiagnosticSink(&output))
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	diagnosticSink(parent.CloneForWorker().report.Sink).reportRepositoryFeatures(key, repo, features, true)
	for range 2 {
		worker := parent.CloneForWorker()
		_, err := getRepositoryFeaturesOnHost(diagnosticSink(worker.report.Sink), repo, "github.com", true)
		require.NoError(t, err)
		_, err = parent.MergeBatchState(worker.WorkerOutcome())
		require.NoError(t, err)
	}
	require.Equal(t, 1, strings.Count(output.String(), "has issues enabled"))
	require.Equal(t, 1, strings.Count(output.String(), "has discussions enabled"))
}
