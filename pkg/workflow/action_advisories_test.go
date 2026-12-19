//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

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
      "first_patched_version": "41"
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

func TestActionAdvisoryIndexUsesExecutionNodesAndAttachedComments(t *testing.T) {
	content := `---
jobs:
  check:
    steps:
      - "uses": >- # v45.0.7
          tj-actions/changed-files@` + tjActionsSHA + `
---

The following is only an example and must not override the action pin:

` + "```yaml\nuses: tj-actions/changed-files@" + tjActionsSHA + ` # v46.0.1
` + "```" + `
`
	checker := NewActionAdvisoryChecker(mockAdvisoryFetcher(t, new(int)))
	index, err := checker.Index(context.Background(), nil, content)
	require.NoError(t, err)
	advisories := index["tj-actions/changed-files@"+tjActionsSHA]
	require.Len(t, advisories, 1)
	assert.Equal(t, "v45.0.7", advisories[0].Version)
}

func TestResolveAdvisoryActionVersionVerifiesAndSelectsCacheEntries(t *testing.T) {
	cache := &ActionCache{Entries: map[string]ActionCacheEntry{
		"tj-actions/changed-files@v45": {
			Repo: "TJ-Actions/changed-files", Version: "v45", SHA: strings.ToUpper(tjActionsSHA),
		},
		"tj-actions/changed-files@v45.0.7": {
			Repo: "tj-actions/changed-files", Version: "v45.0.7", SHA: tjActionsSHA,
		},
	}}
	version, source := resolveAdvisoryActionVersion("tj-actions/changed-files", tjActionsSHA, "v46.0.1", cache)
	assert.Equal(t, "v45.0.7", version)
	assert.Contains(t, source, "conflicting version comment ignored")

	version, source = resolveAdvisoryActionVersion("TJ-ACTIONS/changed-files", tjActionsSHA, "v45.0.7", cache)
	assert.Equal(t, "v45.0.7", version)
	assert.Equal(t, "verified version comment", source)
}

func TestActionAdvisoryIndexDegradesWhenLookupFails(t *testing.T) {
	calls := 0
	checker := NewActionAdvisoryChecker(func(context.Context, string) ([]GitHubActionAdvisory, error) {
		calls++
		return nil, errors.New("gh: authentication required")
	})
	content := "steps:\n  - uses: tj-actions/changed-files@" + tjActionsSHA + " # v45.0.7\n" +
		"  - uses: actions/download-artifact@v4.1.0\n"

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
		{"= 1", "v1.0.0", false},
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

func TestMatchActionAdvisoriesPreservesUnsupportedRanges(t *testing.T) {
	advisories := []GitHubActionAdvisory{{
		GHSAID:   "GHSA-unknown-range",
		Severity: "high",
		Vulnerabilities: []GitHubActionAdvisoryVulnerability{{
			Package: struct {
				Ecosystem string `json:"ecosystem"`
				Name      string `json:"name"`
			}{Ecosystem: "actions", Name: "tj-actions/changed-files"},
			VulnerableVersionRange: "~> 45.0.0",
		}},
	}}
	matched := matchActionAdvisories("tj-actions/changed-files", "v45.0.7", advisories)
	require.Len(t, matched, 1)
	assert.True(t, matched[0].RangeUnsupported)
}

func TestFetchGitHubActionAdvisoriesPaginates(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	gh := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(gh, []byte("#!/bin/sh\nprintf '%s' \"$*\" > \"$GH_ADVISORY_ARGS_FILE\"\nprintf '%s' \"$GH_ADVISORY_PAGES\"\n"), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_ADVISORY_ARGS_FILE", argsFile)
	t.Setenv("GH_ADVISORY_PAGES", `[[{"ghsa_id":"GHSA-page-one"}],[{"ghsa_id":"GHSA-page-two"}]]`)
	for _, key := range []string{"GH_HOST", "GH_TOKEN", "GITHUB_TOKEN", "GITHUB_SERVER_URL", "GITHUB_ENTERPRISE_HOST", "GITHUB_HOST", GitHubComTokenEnvVar} {
		t.Setenv(key, "")
	}

	advisories, err := fetchGitHubActionAdvisories(context.Background(), "owner/repo")
	require.NoError(t, err)
	require.Len(t, advisories, 2)
	assert.Equal(t, []string{"GHSA-page-one", "GHSA-page-two"}, []string{advisories[0].GHSAID, advisories[1].GHSAID})
	args, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	assert.Contains(t, string(args), "--paginate --slurp")
	assert.Contains(t, string(args), "affects=owner/repo")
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
		compiler := newJobBuilderCompiler(WithLint(true))
		compiler.actionAdvisories = NewActionAdvisoryChecker(mockAdvisoryFetcher(t, &calls))
		err := compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md")
		require.ErrorContains(t, err, "[known-vulnerable-actions]")
		require.ErrorContains(t, err, "GHSA-mrrh-fwg8-r2c3 (high severity")
		require.ErrorContains(t, err, "uses: tj-actions/changed-files@v46.0.1")
	})
	t.Run("lookup failure only warns", func(t *testing.T) {
		compiler := newJobBuilderCompiler(WithLint(true))
		compiler.actionAdvisories = NewActionAdvisoryChecker(func(context.Context, string) ([]GitHubActionAdvisory, error) {
			return nil, errors.New("offline")
		})
		_, err := compiler.actionAdvisories.LookupIndex(t.Context(), nil, "steps:\n  - uses: example/lint@v1.2.3\n")
		require.ErrorContains(t, err, "example/lint: offline")
		output := testutil.CaptureStderr(t, func() {
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md"))
		})
		assert.Contains(t, output, "Skipped GitHub Security Advisory checks")
		assert.Contains(t, output, "tj-actions/changed-files: offline")
	})
	t.Run("disabled without checker", func(t *testing.T) {
		require.NoError(t, newJobBuilderCompiler(WithLint(true)).lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md"))
	})
}

// graphQLAdvisoryNode mirrors one securityVulnerabilities node from GitHub GraphQL.
func graphQLAdvisoryNode(pkg, ghsa, severity, vulnerableRange, patched string, withdrawn bool) map[string]any {
	node := map[string]any{
		"package":                map[string]any{"ecosystem": "ACTIONS", "name": pkg},
		"vulnerableVersionRange": vulnerableRange,
		"firstPatchedVersion":    nil,
		"advisory": map[string]any{
			"ghsaId": ghsa, "permalink": "https://github.com/advisories/" + ghsa, "severity": severity, "withdrawnAt": nil,
		},
	}
	if patched != "" {
		node["firstPatchedVersion"] = map[string]any{"identifier": patched}
	}
	if withdrawn {
		node["advisory"].(map[string]any)["withdrawnAt"] = "2026-09-24T20:05:24Z"
	}
	return node
}

func TestFetchActionAdvisoriesGraphQLBatchesPaginatesAndConverts(t *testing.T) {
	packages := make([]string, 0, actionAdvisoryGraphQLBatchSize+2)
	packages = append(packages, "GitHub/CodeQL-Action", "step-security/harden-runner")
	for i := range actionAdvisoryGraphQLBatchSize {
		packages = append(packages, fmt.Sprintf("owner/action-%d", i))
	}
	var requests []map[string]any
	run := func(_ context.Context, body []byte) ([]byte, error) {
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		require.NoError(t, json.Unmarshal(body, &request))
		assert.NotContains(t, request.Query, "codeql-action", "package names are passed as variables")
		assert.NotContains(t, request.Query, "classifications:", "malware advisories must not be filtered out")
		requests = append(requests, request.Variables)
		data := map[string]any{}
		for i := 0; request.Variables[fmt.Sprintf("p%d", i)] != nil; i++ {
			pkg, after := request.Variables[fmt.Sprintf("p%d", i)], request.Variables[fmt.Sprintf("a%d", i)]
			connection := map[string]any{"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}, "nodes": []any{}}
			switch {
			case pkg == "GitHub/CodeQL-Action" && after == nil:
				connection["pageInfo"] = map[string]any{"hasNextPage": true, "endCursor": "page2"}
				connection["nodes"] = []any{graphQLAdvisoryNode("github/codeql-action", "GHSA-vqf5-2xx6-9wfm", "HIGH", ">= 2.26.11, < 3.0.0", "", false)}
			case pkg == "GitHub/CodeQL-Action":
				connection["nodes"] = []any{graphQLAdvisoryNode("github/codeql-action", "GHSA-vqf5-2xx6-9wfm", "HIGH", ">= 3.26.11, <= 3.28.2", "3.28.3", false)}
			case pkg == "step-security/harden-runner":
				malware := graphQLAdvisoryNode("step-security/harden-runner", "GHSA-malware", "HIGH", "< 1.0.0", "1.0.0", false)
				malware["advisory"].(map[string]any)["classification"] = "MALWARE"
				connection["nodes"] = []any{
					graphQLAdvisoryNode("step-security/harden-runner", "GHSA-46g3-37rh-v698", "MODERATE", "<= 2.15.1", "2.16.0", false),
					malware,
					graphQLAdvisoryNode("step-security/harden-runner", "GHSA-jj69-4grx-fqj5", "CRITICAL", ">= 0", "", true),
				}
			}
			data[fmt.Sprintf("p%d", i)] = connection
		}
		return json.Marshal(map[string]any{"data": data})
	}

	results, err := fetchActionAdvisoriesGraphQL(context.Background(), packages, run)
	require.NoError(t, err)
	require.Len(t, requests, 3, "two chunks plus one follow-up page for a single alias")
	assert.Len(t, requests[0], 2*actionAdvisoryGraphQLBatchSize)
	assert.Equal(t, map[string]any{"p0": "GitHub/CodeQL-Action", "a0": "page2"}, requests[1])
	assert.Len(t, requests[2], 4)
	assert.Len(t, results, len(packages))
	assert.Empty(t, results["owner/action-0"])

	codeql := results["github/codeql-action"]
	require.Len(t, codeql, 1, "ranges of one GHSA are merged like the REST response")
	assert.Equal(t, "high", codeql[0].Severity)
	assert.Equal(t, "https://github.com/advisories/GHSA-vqf5-2xx6-9wfm", codeql[0].HTMLURL)
	require.Len(t, codeql[0].Vulnerabilities, 2)
	assert.Equal(t, "actions", codeql[0].Vulnerabilities[0].Package.Ecosystem)
	assert.Empty(t, codeql[0].Vulnerabilities[0].FirstPatchedVersion)
	assert.Equal(t, "3.28.3", codeql[0].Vulnerabilities[1].FirstPatchedVersion)

	harden := results["step-security/harden-runner"]
	require.Len(t, harden, 3)
	assert.Equal(t, "medium", harden[0].Severity, "GraphQL MODERATE maps to REST medium")
	assert.Nil(t, harden[0].WithdrawnAt)
	assert.Equal(t, "GHSA-malware", harden[1].GHSAID, "MALWARE-classified advisories are returned")
	require.NotNil(t, harden[2].WithdrawnAt)
	assert.Empty(t, matchActionAdvisories("step-security/harden-runner", "v1.0.0", harden[2:]), "withdrawn advisories are ignored")
}

func TestFetchActionAdvisoriesGraphQLReportsErrors(t *testing.T) {
	run := func(context.Context, []byte) ([]byte, error) {
		return []byte(`{"data":null,"errors":[{"message":"Something went wrong"}]}`), nil
	}
	_, err := fetchActionAdvisoriesGraphQL(context.Background(), []string{"tj-actions/changed-files"}, run)
	require.ErrorContains(t, err, "Something went wrong")
}

func TestActionAdvisoryCheckerBatchesAcrossWorkflows(t *testing.T) {
	var batches [][]string
	restCalls := 0
	checker := NewActionAdvisoryChecker(func(context.Context, string) ([]GitHubActionAdvisory, error) {
		restCalls++
		return nil, nil
	})
	checker.batch = func(_ context.Context, packages []string) (map[string][]GitHubActionAdvisory, error) {
		batches = append(batches, packages)
		results := make(map[string][]GitHubActionAdvisory)
		for _, pkg := range packages {
			results[strings.ToLower(pkg)] = nil
		}
		var tj []GitHubActionAdvisory
		require.NoError(t, json.Unmarshal([]byte(tjActionsAdvisoriesJSON), &tj))
		results["tj-actions/changed-files"] = tj
		raw, err := json.Marshal([]any{graphQLAdvisoryNode("super-linter/super-linter/slim", "GHSA-r79c-pqj3-577x", "HIGH", "< 6.0.0", "6.0.0", false)})
		require.NoError(t, err)
		var nodes []actionAdvisoryGraphQLNode
		require.NoError(t, json.Unmarshal(raw, &nodes))
		results["super-linter/super-linter/slim"] = groupActionAdvisoryGraphQLNodes(nodes)
		return results, nil
	}
	first := "steps:\n  - uses: tj-actions/changed-files@" + tjActionsSHA + " # v45.0.7\n  - uses: actions/checkout@v4\n"
	second := "steps:\n  - uses: super-linter/super-linter/slim@v5.0.0\n  - uses: actions/setup-node@v4.0.0\n"

	checker.Prefetch(context.Background(), first, second)
	require.Len(t, batches, 1)
	assert.Equal(t, []string{"tj-actions/changed-files", "super-linter/super-linter", "super-linter/super-linter/slim", "actions/setup-node"}, batches[0],
		"floating refs are skipped and subpath actions query both package names")

	index, err := checker.Index(context.Background(), nil, first)
	require.NoError(t, err)
	assert.Len(t, index["tj-actions/changed-files@"+tjActionsSHA], 1)
	index, err = checker.Index(context.Background(), nil, second)
	require.NoError(t, err)
	slim := index["super-linter/super-linter/slim@v5.0.0"]
	require.Len(t, slim, 1, "subpath package results are merged into the base repository lookup")
	assert.Equal(t, "high", slim[0].Severity)
	assert.Len(t, batches, 1, "Index reuses prefetched packages")
	assert.Zero(t, restCalls)
}

func TestActionAdvisoryCheckerConcurrentLookups(t *testing.T) {
	const warm = "steps:\n  - uses: tj-actions/changed-files@v45.0.7\n"
	const shared = "  - uses: example/shared@v1.0.0\n"
	var cached []GitHubActionAdvisory
	require.NoError(t, json.Unmarshal([]byte(tjActionsAdvisoriesJSON), &cached))

	for _, mode := range []string{"GraphQL", "REST fallback"} {
		test := func(t *testing.T) {
			release := make(chan struct{})
			var sharedCalls atomic.Int32
			fetch := func(repo string) []GitHubActionAdvisory {
				if repo == "tj-actions/changed-files" {
					return cached
				}
				if repo == "example/shared" {
					sharedCalls.Add(1)
					<-release
				}
				return nil
			}
			checker := NewActionAdvisoryChecker(func(_ context.Context, repo string) ([]GitHubActionAdvisory, error) {
				return fetch(repo), nil
			})
			checker.batch = func(_ context.Context, packages []string) (map[string][]GitHubActionAdvisory, error) {
				if mode == "REST fallback" {
					return nil, errors.New("GraphQL unavailable")
				}
				results := make(map[string][]GitHubActionAdvisory)
				for _, pkg := range packages {
					results[pkg] = fetch(pkg)
				}
				return results, nil
			}
			run := func(content string) {
				index, err := checker.Index(t.Context(), nil, content)
				if err != nil {
					t.Errorf("indexing %q: %v", content, err)
					return
				}
				if content == warm {
					assert.Len(t, index["tj-actions/changed-files@v45.0.7"], 1)
				}
			}
			run(warm)
			go run("steps:\n  - uses: example/first@v1.0.0\n" + shared)
			synctest.Wait()
			assert.Equal(t, int32(1), sharedCalls.Load(), "first workflow is fetching the shared package")

			go run("steps:\n" + shared + "  - uses: example/last@v1.0.0\n")
			hit := false
			go func() {
				run(warm)
				hit = true
			}()
			// The second miss must reach the gate before the first fetch publishes.
			synctest.Wait()
			assert.True(t, hit, "cached lookup waited for an unrelated fetch")
			close(release)
			synctest.Wait()
			assert.Equal(t, int32(1), sharedCalls.Load(), "overlapping workflows must share the cold fetch")
		}
		t.Run(mode, func(t *testing.T) { synctest.Test(t, test) })
	}
}

func TestActionAdvisoryCheckerFallsBackToRESTWhenBatchFails(t *testing.T) {
	batchCalls, restCalls := 0, 0
	checker := NewActionAdvisoryChecker(mockAdvisoryFetcher(t, &restCalls))
	checker.batch = func(context.Context, []string) (map[string][]GitHubActionAdvisory, error) {
		batchCalls++
		return nil, errors.New("gh: HTTP 401: Bad credentials")
	}
	content := "steps:\n  - uses: tj-actions/changed-files@" + tjActionsSHA + " # v45.0.7\n"
	index, err := checker.Index(context.Background(), nil, content)
	require.NoError(t, err)
	assert.Len(t, index["tj-actions/changed-files@"+tjActionsSHA], 1)
	_, err = checker.Index(context.Background(), nil, "steps:\n  - uses: actions/setup-node@v4.0.0\n")
	require.NoError(t, err)
	assert.Equal(t, 1, batchCalls, "a failed batch fetcher is not retried")
	assert.Equal(t, 2, restCalls)
}

func TestActionAdvisoryCheckerStopsAfterBatchConnectivityFailure(t *testing.T) {
	for name, batchErr := range map[string]error{
		"deadline":   fmt.Errorf("query GitHub Security Advisories via GraphQL: %w (signal: killed)", context.DeadlineExceeded),
		"no network": errors.New("query GitHub Security Advisories via GraphQL: exit status 1: error connecting to api.github.com"),
	} {
		t.Run(name, func(t *testing.T) {
			restCalls := 0
			checker := NewActionAdvisoryChecker(mockAdvisoryFetcher(t, &restCalls))
			checker.batch = func(context.Context, []string) (map[string][]GitHubActionAdvisory, error) {
				return nil, batchErr
			}
			content := "steps:\n  - uses: tj-actions/changed-files@" + tjActionsSHA + " # v45.0.7\n" +
				"  - uses: actions/setup-node@v4.0.0\n"
			index, err := checker.Index(context.Background(), nil, content)
			require.ErrorIs(t, err, batchErr, "the prefetch failure is reported by Index")
			assert.Empty(t, index)
			_, err = checker.Index(context.Background(), nil, content)
			require.NoError(t, err, "the failure is reported once")
			assert.Zero(t, restCalls, "a connectivity failure does not wait on REST timeouts")
		})
	}
}

func TestActionAdvisoryIndexRecommendsVersionOutsideEveryRange(t *testing.T) {
	advisory := func(ghsa, versionRange, patched string) GitHubActionAdvisory {
		vulnerability := GitHubActionAdvisoryVulnerability{VulnerableVersionRange: versionRange, FirstPatchedVersion: patched}
		vulnerability.Package.Ecosystem = "actions"
		vulnerability.Package.Name = "owner/action"
		return GitHubActionAdvisory{GHSAID: ghsa, Severity: "high", Vulnerabilities: []GitHubActionAdvisoryVulnerability{vulnerability}}
	}
	content := `name: Vulnerable
on: workflow_dispatch
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - uses: owner/action@v1.0.0
`
	lint := func(advisories ...GitHubActionAdvisory) error {
		compiler := newJobBuilderCompiler(WithLint(true))
		compiler.actionAdvisories = NewActionAdvisoryChecker(func(context.Context, string) ([]GitHubActionAdvisory, error) {
			return advisories, nil
		})
		return compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md")
	}

	err := lint(advisory("GHSA-aaaa", "< 2.0.0", "2.0.0"), advisory("GHSA-bbbb", ">= 2.0.0, < 3.0.0", "3.0.0"))
	require.ErrorContains(t, err, "uses: owner/action@v3.0.0", "v2.0.0 is affected by another advisory")
	assert.NotContains(t, err.Error(), "@v2.0.0")

	err = lint(advisory("GHSA-aaaa", "< 2.0.0", "2.0.0"), advisory("GHSA-bbbb", ">= 2.0.0", ""))
	require.ErrorContains(t, err, "No patched version clear of all known advisories is known")
	assert.NotContains(t, err.Error(), "uses: owner/action@")
}
