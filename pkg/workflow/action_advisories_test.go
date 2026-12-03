//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tjActionsAdvisoriesJSON mirrors GET /advisories?ecosystem=actions&affects=tj-actions/changed-files.
const tjActionsAdvisoriesJSON = `[
  {
    "ghsa_id": "GHSA-mrrh-fwg8-r2c3",
    "severity": "high",
    "html_url": "https://github.com/advisories/GHSA-mrrh-fwg8-r2c3",
    "withdrawn_at": null,
    "vulnerabilities": [{
      "package": {"ecosystem": "actions", "name": "tj-actions/changed-files"},
      "vulnerable_version_range": "<= 45.0.7",
      "first_patched_version": "46.0.1"
    }]
  },
  {
    "ghsa_id": "GHSA-mcph-m25j-8j63",
    "severity": "high",
    "html_url": "https://github.com/advisories/GHSA-mcph-m25j-8j63",
    "withdrawn_at": null,
    "vulnerabilities": [{
      "package": {"ecosystem": "actions", "name": "tj-actions/changed-files"},
      "vulnerable_version_range": "< 41",
      "first_patched_version": {"identifier": "41"}
    }]
  },
  {
    "ghsa_id": "GHSA-xxxx-withdrawn",
    "severity": "critical",
    "withdrawn_at": "2025-01-01T00:00:00Z",
    "vulnerabilities": [{
      "package": {"ecosystem": "actions", "name": "tj-actions/changed-files"},
      "vulnerable_version_range": ">= 0.0.1",
      "first_patched_version": null
    }]
  }
]`

const tjActionsSHA = "0e58ed8671d6b60d0890c21b07f8835ace038e67"

func mockAdvisoryFetcher(t *testing.T, calls *int) ActionAdvisoryFetcher {
	t.Helper()
	return func(_ context.Context, repo string) ([]GitHubActionAdvisory, error) {
		*calls++
		if repo != "tj-actions/changed-files" {
			return nil, nil
		}
		var advisories []GitHubActionAdvisory
		require.NoError(t, json.Unmarshal([]byte(tjActionsAdvisoriesJSON), &advisories))
		return advisories, nil
	}
}

func TestActionAdvisoryIndexMapsVersionsToAdvisories(t *testing.T) {
	calls := 0
	checker := NewActionAdvisoryChecker(mockAdvisoryFetcher(t, &calls))
	cache := &ActionCache{Entries: map[string]ActionCacheEntry{
		"tj-actions/changed-files@v40.1.0": {Repo: "tj-actions/changed-files", Version: "v40.1.0", SHA: "1111111111111111111111111111111111111111"},
	}}
	content := `steps:
  - uses: tj-actions/changed-files@` + tjActionsSHA + ` # v45.0.7
  - uses: tj-actions/changed-files@1111111111111111111111111111111111111111
  - uses: "tj-actions/changed-files@v46.0.1"
  - uses: tj-actions/changed-files@v45
  - uses: tj-actions/changed-files@2222222222222222222222222222222222222222
  - uses: actions/checkout@v6.0.0
  - uses: ./local-action
`
	index, err := checker.Index(context.Background(), cache, content)
	require.NoError(t, err)

	pinned := index["tj-actions/changed-files@"+tjActionsSHA]
	require.Len(t, pinned, 1, "version comment maps SHA to v45.0.7; withdrawn advisories are ignored")
	assert.Equal(t, "GHSA-mrrh-fwg8-r2c3", pinned[0].ID)
	assert.Equal(t, "v45.0.7", pinned[0].Version)
	assert.Equal(t, "46.0.1", pinned[0].FixedVersion)

	cached := index["tj-actions/changed-files@1111111111111111111111111111111111111111"]
	require.Len(t, cached, 2, "action cache maps an uncommented SHA to v40.1.0")
	assert.ElementsMatch(t, []string{"GHSA-mrrh-fwg8-r2c3", "GHSA-mcph-m25j-8j63"}, []string{cached[0].ID, cached[1].ID})
	for _, advisory := range cached {
		if advisory.ID == "GHSA-mcph-m25j-8j63" {
			assert.Equal(t, "41", advisory.FixedVersion, "object-form first_patched_version is decoded")
		}
	}

	for _, uses := range []string{
		"tj-actions/changed-files@v46.0.1",
		"tj-actions/changed-files@v45",
		"tj-actions/changed-files@2222222222222222222222222222222222222222",
		"actions/checkout@v6.0.0",
	} {
		assert.NotContains(t, index, uses)
	}
	assert.Equal(t, 2, calls, "advisories are fetched once per repository")

	_, err = checker.Index(context.Background(), cache, content)
	require.NoError(t, err)
	assert.Equal(t, 2, calls, "repeat lookups use the in-memory cache")
}

func TestActionAdvisoryIndexUsesPreciseCommentFromAnyOccurrence(t *testing.T) {
	calls := 0
	checker := NewActionAdvisoryChecker(mockAdvisoryFetcher(t, &calls))
	content := `steps:
  - uses: tj-actions/changed-files@` + tjActionsSHA + `
  - uses: tj-actions/changed-files@` + tjActionsSHA + ` # v45
  - uses: tj-actions/changed-files@` + tjActionsSHA + ` # v45.0.7
`
	index, err := checker.Index(context.Background(), nil, content)
	require.NoError(t, err)
	advisories := index["tj-actions/changed-files@"+tjActionsSHA]
	require.Len(t, advisories, 1, "a later precise comment resolves an earlier uncommented pin")
	assert.Equal(t, "v45.0.7", advisories[0].Version)
}

func TestActionAdvisoryIndexDegradesWhenLookupFails(t *testing.T) {
	calls := 0
	checker := NewActionAdvisoryChecker(func(context.Context, string) ([]GitHubActionAdvisory, error) {
		calls++
		return nil, errors.New("gh: authentication required")
	})
	content := "uses: tj-actions/changed-files@" + tjActionsSHA + " # v45.0.7\n" +
		"uses: actions/download-artifact@v4.1.0\n"

	index, err := checker.Index(context.Background(), nil, content)
	require.ErrorContains(t, err, "tj-actions/changed-files: gh: authentication required")
	assert.NotContains(t, err.Error(), "actions/download-artifact", "the first failure disables later lookups")
	assert.Empty(t, index)

	index, err = checker.Index(context.Background(), nil, content)
	require.NoError(t, err, "a failed advisory API is reported once")
	assert.Empty(t, index)
	assert.Equal(t, 1, calls, "an unavailable advisory API is not retried per repository")
}

func TestAdvisoryRangeContains(t *testing.T) {
	tests := []struct {
		versionRange, version string
		want                  bool
	}{
		{"<= 45.0.7", "v45.0.7", true},
		{"<= 45.0.7", "45.0.8", false},
		{">= 1.0.0, < 1.2.3", "v1.2.2", true},
		{">= 1.0.0, < 1.2.3", "v1.2.3", false},
		{">= 1.0.0, < 1.2.3", "v0.9.9", false},
		{"< 41", "v40.9.9", true},
		{"> 2.0.0", "v2.0.1", true},
		{"= 2.3.4", "v2.3.4", true},
		{"= 2.3.4", "v2.3.5", false},
		{"~> 1.0", "v1.0.0", false},
		{"<= not-a-version", "v1.0.0", false},
		{"", "v1.0.0", false},
	}
	for _, test := range tests {
		t.Run(test.versionRange+" "+test.version, func(t *testing.T) {
			assert.Equal(t, test.want, advisoryRangeContains(test.versionRange, test.version))
		})
	}
}

func TestCompilerLintKnownVulnerableActions(t *testing.T) {
	content := `name: Vulnerable
on: workflow_dispatch
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - uses: tj-actions/changed-files@` + tjActionsSHA + ` # v45.0.7
`
	t.Run("advisory match fails compilation", func(t *testing.T) {
		calls := 0
		compiler := NewCompiler(WithLint(true))
		compiler.SetActionAdvisoryChecker(NewActionAdvisoryChecker(mockAdvisoryFetcher(t, &calls)))
		err := compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md")
		require.ErrorContains(t, err, "[known-vulnerable-actions]")
		require.ErrorContains(t, err, "GHSA-mrrh-fwg8-r2c3 (high severity")
		require.ErrorContains(t, err, "uses: tj-actions/changed-files@v46.0.1")
	})
	t.Run("lookup failure only warns", func(t *testing.T) {
		compiler := NewCompiler(WithLint(true))
		compiler.SetActionAdvisoryChecker(NewActionAdvisoryChecker(func(context.Context, string) ([]GitHubActionAdvisory, error) {
			return nil, errors.New("offline")
		}))
		output := testutil.CaptureStderr(t, func() {
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md"))
		})
		assert.Contains(t, output, "Skipped GitHub Security Advisory checks")
	})
	t.Run("disabled without checker", func(t *testing.T) {
		require.NoError(t, NewCompiler(WithLint(true)).lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md"))
	})
}
