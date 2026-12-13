//go:build !integration

package intent_test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/intent"
)

// TestSpec tests derive from pkg/intent/README.md. They enforce the documented
// public surface of the intent package without coupling to implementation internals.

// TestSpec_PublicAPI_ResolveRisk validates explicit and derived risk classification.
func TestSpec_PublicAPI_ResolveRisk(t *testing.T) {
	tests := []struct {
		name string
		rec  intent.IntentRecord
		want string
	}{
		{name: "explicit risk takes precedence", rec: intent.IntentRecord{Risk: "urgent", Domains: []string{"production"}}, want: "urgent"},
		{name: "critical security is high", rec: intent.IntentRecord{Domains: []string{"security"}, Priority: "critical"}, want: "high"},
		{name: "production is high", rec: intent.IntentRecord{Domains: []string{"production"}}, want: "high"},
		{name: "infrastructure is medium", rec: intent.IntentRecord{Domains: []string{"infrastructure"}}, want: "medium"},
		{name: "documentation is low", rec: intent.IntentRecord{Domains: []string{"documentation"}}, want: "low"},
		{name: "other domains are unknown", rec: intent.IntentRecord{Domains: []string{"security"}, Priority: "high"}, want: "unknown"},
		{name: "empty input is unknown", rec: intent.IntentRecord{}, want: "unknown"},
		{name: "non-security critical priority keeps domain risk", rec: intent.IntentRecord{Domains: []string{"infrastructure"}, Priority: "critical"}, want: "medium"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, intent.ResolveRisk(tt.rec), "ResolveRisk should follow the documented classification for %s", tt.name)
		})
	}
}

// TestSpec_PublicAPI_AttributionStatusConstants validates the documented
// AttributionStatus constant values.
// Spec (README "AttributionStatus constants"):
//
//	AttributionMapped="mapped", AttributionUnmapped="unmapped", AttributionUnlinked="unlinked",
//	AttributionAmbiguous="ambiguous", AttributionSuggested="suggested"
func TestSpec_PublicAPI_AttributionStatusConstants(t *testing.T) {
	t.Parallel()
	assert.Equal(t, intent.AttributionMapped, intent.AttributionStatus("mapped"),
		"AttributionMapped should equal \"mapped\" per the spec")
	assert.Equal(t, intent.AttributionUnmapped, intent.AttributionStatus("unmapped"),
		"AttributionUnmapped should equal \"unmapped\" per the spec")
	assert.Equal(t, intent.AttributionUnlinked, intent.AttributionStatus("unlinked"),
		"AttributionUnlinked should equal \"unlinked\" per the spec")
	assert.Equal(t, intent.AttributionAmbiguous, intent.AttributionStatus("ambiguous"),
		"AttributionAmbiguous should equal \"ambiguous\" per the spec")
	assert.Equal(t, intent.AttributionSuggested, intent.AttributionStatus("suggested"),
		"AttributionSuggested should equal \"suggested\" per the spec")
}

// TestSpec_PublicAPI_AttributionSourceConstants validates the documented
// AttributionSource constant values.
// Spec (README "AttributionSource constants"):
//
//	SourceExplicitMetadata="explicit_metadata", SourceClosingIssue="closing_issue", etc.
func TestSpec_PublicAPI_AttributionSourceConstants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		got      intent.AttributionSource
		expected intent.AttributionSource
	}{
		{"SourceExplicitMetadata", intent.SourceExplicitMetadata, "explicit_metadata"},
		{"SourceClosingIssue", intent.SourceClosingIssue, "closing_issue"},
		{"SourceParentIssue", intent.SourceParentIssue, "parent_issue"},
		{"SourceReferencedIssue", intent.SourceReferencedIssue, "referenced_issue"},
		{"SourceProject", intent.SourceProject, "project"},
		{"SourceMilestone", intent.SourceMilestone, "milestone"},
		{"SourceIssueLabels", intent.SourceIssueLabels, "issue_labels"},
		{"SourceArtifactLabels", intent.SourceArtifactLabels, "artifact_labels"},
		{"SourceSuggestion", intent.SourceSuggestion, "suggestion"},
		{"SourceNone", intent.SourceNone, "none"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.expected, c.got, "%s should equal %q per the spec", c.name, c.expected)
		})
	}
}

// TestSpec_PublicAPI_ResolvePullRequest_ExplicitIntent validates that an explicit
// intent record is returned as-is, with ResolverVersion stamped when absent.
// Spec: "Explicit intent metadata (PullRequestData.ExplicitIntent) — used as-is."
func TestSpec_PublicAPI_ResolvePullRequest_ExplicitIntent(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{ResolverVersion: "v1"}

	explicit := &intent.IntentRecord{
		Status: intent.AttributionMapped,
		Source: intent.SourceExplicitMetadata,
		Rule:   "explicit",
	}
	record := resolver.ResolvePullRequest(intent.PullRequestData{ExplicitIntent: explicit})

	assert.Equal(t, intent.AttributionMapped, record.Status,
		"ResolvePullRequest should honour explicit intent status")
	assert.Equal(t, intent.SourceExplicitMetadata, record.Source,
		"ResolvePullRequest should honour explicit intent source")
	assert.Equal(t, "v1", record.ResolverVersion,
		"ResolvePullRequest should stamp ResolverVersion when absent from explicit intent")
}

// TestSpec_PublicAPI_ResolvePullRequest_ExplicitPriority checks that explicit
// metadata wins over other available sources and preserves its version.
func TestSpec_PublicAPI_ResolvePullRequest_ExplicitPriority(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{
		ResolverVersion: "resolver-v2",
		MatchLabels:     func(labels []string) []string { return labels },
	}
	explicit := intent.IntentRecord{
		Status:          intent.AttributionSuggested,
		Source:          intent.SourceExplicitMetadata,
		ResolverVersion: "metadata-v1",
		Risk:            "custom",
	}
	record := resolver.ResolvePullRequest(intent.PullRequestData{
		ExplicitIntent: &explicit,
		ClosingIssues:  []intent.RootReference{{Labels: []string{"issue-label"}}},
		Labels:         []string{"pull-request-label"},
	})
	assert.Equal(t, explicit, record, "explicit metadata should take precedence and preserve its existing resolver version")
}

// TestSpec_Types_IntentRecord_IndependentState checks the documented lack of
// shared mutable state between a returned record and its caller.
func TestSpec_Types_IntentRecord_IndependentState(t *testing.T) {
	t.Parallel()
	key := "original"
	explicit := &intent.IntentRecord{
		Status:    intent.AttributionMapped,
		Source:    intent.SourceExplicitMetadata,
		Labels:    []string{"security"},
		Domains:   []string{"production"},
		IntentKey: &key,
	}
	record := (intent.Resolver{}).ResolvePullRequest(intent.PullRequestData{ExplicitIntent: explicit})

	explicit.Labels[0] = "changed-input"
	explicit.Domains[0] = "changed-input"
	*explicit.IntentKey = "changed-input"
	assert.Equal(t, []string{"security"}, record.Labels, "changing caller-owned labels should not change the returned record")
	assert.Equal(t, []string{"production"}, record.Domains)
	require.NotNil(t, record.IntentKey)
	assert.Equal(t, "original", *record.IntentKey)
	require.Len(t, record.Labels, 1, "the returned record should retain its label")
	require.Len(t, record.Domains, 1)
	record.Labels[0] = "changed-result"
	record.Domains[0] = "changed-result"
	*record.IntentKey = "changed-result"
	assert.Equal(t, []string{"changed-input"}, explicit.Labels, "changing returned labels should not change the caller-owned record")
	assert.Equal(t, []string{"changed-input"}, explicit.Domains)
	assert.Equal(t, "changed-input", *explicit.IntentKey)
}

func TestSpec_Types_IntentRecord_EmptyState(t *testing.T) {
	t.Parallel()
	for _, explicit := range []intent.IntentRecord{
		{},
		{Labels: []string{}, Domains: []string{}},
	} {
		record := (intent.Resolver{}).ResolvePullRequest(intent.PullRequestData{ExplicitIntent: &explicit})
		assert.Equal(t, explicit, record)
	}
}

// TestSpec_PublicAPI_ResolvePullRequest_SingleClosingIssue validates that a single
// closing issue produces a closing-issue attribution.
// Spec: "A single closing issue — resolved from the issue's labels."
func TestSpec_PublicAPI_ResolvePullRequest_SingleClosingIssue(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{
		MatchLabels: func(labels []string) []string { return labels },
	}

	record := resolver.ResolvePullRequest(intent.PullRequestData{
		ClosingIssues: []intent.RootReference{{
			NodeID: "I_kwDOAAABCQ4",
			Type:   "issue",
			URL:    "https://github.com/owner/repo/issues/1",
			Labels: []string{"security"},
		}},
	})

	assert.Equal(t, intent.AttributionMapped, record.Status,
		"single closing issue with matching labels should produce mapped status")
	assert.Equal(t, intent.SourceClosingIssue, record.Source,
		"single closing issue should produce closing_issue source")
}

// TestSpec_PublicAPI_ResolvePullRequest_MultipleClosingIssues validates that
// multiple closing issues produce an ambiguous attribution.
// Spec: "Multiple competing sources were found → ambiguous."
func TestSpec_PublicAPI_ResolvePullRequest_MultipleClosingIssues(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{MatchLabels: func(labels []string) []string { return labels }}

	record := resolver.ResolvePullRequest(intent.PullRequestData{
		ClosingIssues: []intent.RootReference{
			{URL: "https://github.com/owner/repo/issues/1"},
			{URL: "https://github.com/owner/repo/issues/2"},
		},
		Labels: []string{"security"},
	})

	assert.Equal(t, intent.AttributionAmbiguous, record.Status,
		"multiple closing issues should remain ambiguous even when PR labels match")
}

// TestSpec_PublicAPI_ResolvePullRequest_ArtifactFallback validates that PR labels
// are used when no closing issues are present.
// Spec: "PR labels — used as an artifact fallback when no closing issues are present."
func TestSpec_PublicAPI_ResolvePullRequest_ArtifactFallback(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{
		MatchLabels: func(labels []string) []string { return labels },
	}

	record := resolver.ResolvePullRequest(intent.PullRequestData{
		NodeID: "PR_kwDOAAABCD4",
		URL:    "https://github.com/owner/repo/pull/77",
		Labels: []string{"automation"},
	})

	assert.Equal(t, intent.AttributionMapped, record.Status,
		"PR labels should produce mapped status when labels match")
	assert.Equal(t, intent.SourceArtifactLabels, record.Source,
		"PR label fallback should produce artifact_labels source")
}

// TestSpec_PublicAPI_ResolvePullRequest_NoSources validates that no supported
// sources produces an unlinked attribution.
// Spec: "No supported sources — returns an AttributionUnlinked record."
func TestSpec_PublicAPI_ResolvePullRequest_NoSources(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{}

	record := resolver.ResolvePullRequest(intent.PullRequestData{})

	assert.Equal(t, intent.AttributionUnlinked, record.Status,
		"no sources should produce unlinked status")
	assert.Equal(t, intent.SourceNone, record.Source,
		"no sources should produce none source")
}

// TestSpec_PublicAPI_ResolveIssue_Mapped validates that an issue with matching
// labels produces a mapped intent record.
// Spec: "Resolver.ResolveIssue — resolves intent for an issue using its labels."
func TestSpec_PublicAPI_ResolveIssue_Mapped(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{
		MatchLabels: func(labels []string) []string { return labels },
	}

	record := resolver.ResolveIssue(
		"I_kwDOAAABCQ4",
		"https://github.com/owner/repo/issues/42",
		[]string{"security"},
	)

	assert.Equal(t, intent.AttributionMapped, record.Status,
		"issue with matching labels should produce mapped status")
	assert.Equal(t, intent.SourceIssueLabels, record.Source,
		"ResolveIssue should produce issue_labels source")
}

// TestSpec_PublicAPI_ResolveIssue_NoLabelsUnlinked validates that an issue with
// no labels produces an unlinked record.
// Spec: "No supported sources — returns an AttributionUnlinked record."
func TestSpec_PublicAPI_ResolveIssue_NoLabelsUnlinked(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{}

	record := resolver.ResolveIssue("I_kwDOAAABCQ4", "https://github.com/owner/repo/issues/1", nil)

	assert.Equal(t, intent.AttributionUnlinked, record.Status,
		"issue with no labels should produce unlinked status")
}

// TestSpec_PublicAPI_AuthorizeTool validates deny precedence and the documented
// nil-versus-empty allowlist contract.
func TestSpec_PublicAPI_AuthorizeTool(t *testing.T) {
	t.Parallel()
	authorizer := intent.Authorizer{}
	tests := []struct {
		name   string
		policy intent.ExecutionPolicy
		tool   string
		want   error
	}{
		{name: "nil allowlist is unrestricted", policy: intent.ExecutionPolicy{}, tool: "read"},
		{name: "listed tool is allowed", policy: intent.ExecutionPolicy{AllowedTools: []string{"read"}}, tool: "read"},
		{name: "unlisted tool is not allowed", policy: intent.ExecutionPolicy{AllowedTools: []string{"read"}}, tool: "write", want: intent.ErrToolNotAllowed},
		{name: "non-nil empty allowlist denies all", policy: intent.ExecutionPolicy{AllowedTools: []string{}}, tool: "read", want: intent.ErrToolNotAllowed},
		{name: "explicit denial wins over allowlist", policy: intent.ExecutionPolicy{AllowedTools: []string{"write"}, DeniedTools: []string{"write"}}, tool: "write", want: intent.ErrToolDenied},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := authorizer.AuthorizeTool(tt.policy, tt.tool)
			if tt.want == nil {
				assert.NoError(t, err, "AuthorizeTool should allow the tool for %s", tt.name)
				return
			}
			assert.ErrorIs(t, err, tt.want, "AuthorizeTool should return the documented sentinel for %s", tt.name)
		})
	}
}

// TestSpec_PublicAPI_PolicyCompilerConditions validates the documented matching
// rules: empty fields are wildcards, label conditions use Labels, and Org may
// match either the repository organization or owner.
func TestSpec_PublicAPI_PolicyCompilerConditions(t *testing.T) {
	t.Parallel()
	compiler := intent.PolicyCompiler{Rules: []intent.PolicyRule{
		{
			ID:    "label-and-org",
			Scope: "repository",
			When:  intent.PolicyCondition{Domain: "security", Org: "octo-org"},
			Set:   intent.ExecutionPolicy{Autonomy: "supervised", WriteScope: "feature_branch"},
		},
	}}

	tests := []struct {
		name string
		repo intent.RepositoryContext
	}{
		{name: "organization matches", repo: intent.RepositoryContext{Org: "octo-org"}},
		{name: "owner matches", repo: intent.RepositoryContext{Owner: "octo-org"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := compiler.Compile(intent.IntentRecord{Status: intent.AttributionMapped, Labels: []string{"security"}}, tt.repo)
			assert.Contains(t, policy.RuleIDs, "label-and-org", "Compile should record the ID of a matching rule")
			assert.Equal(t, "supervised", policy.Autonomy, "Compile should apply the matching policy fragment")
		})
	}

	policy := compiler.Compile(intent.IntentRecord{
		Status:  intent.AttributionMapped,
		Domains: []string{"security"},
	}, intent.RepositoryContext{Org: "octo-org"})
	assert.NotContains(t, policy.RuleIDs, "label-and-org", "Domain conditions must match Labels, not IntentRecord.Domains")
}

// TestSpec_PublicAPI_PolicyCompilerLabelConditions checks the documented
// label-based matching for each of the three classification conditions.
func TestSpec_PublicAPI_PolicyCompilerLabelConditions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		condition intent.PolicyCondition
		label     string
		fields    intent.IntentRecord
	}{
		{name: "domain", condition: intent.PolicyCondition{Domain: "security"}, label: "security", fields: intent.IntentRecord{Domains: []string{"security"}}},
		{name: "priority", condition: intent.PolicyCondition{Priority: "critical"}, label: "critical", fields: intent.IntentRecord{Priority: "critical"}},
		{name: "risk", condition: intent.PolicyCondition{Risk: "high"}, label: "high", fields: intent.IntentRecord{Risk: "high"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := intent.PolicyCompiler{Rules: []intent.PolicyRule{{
				ID: "match-label", Scope: "intent", When: tt.condition,
				Set: intent.ExecutionPolicy{Autonomy: "supervised"},
			}}}
			matched := compiler.Compile(intent.IntentRecord{
				Status: intent.AttributionMapped, Labels: []string{tt.label},
			}, intent.RepositoryContext{})
			assert.Contains(t, matched.RuleIDs, "match-label", "%s condition should match the corresponding label", tt.name)
			assert.Equal(t, "supervised", matched.Autonomy, "a matching condition should apply its policy fragment")

			tt.fields.Status = intent.AttributionMapped
			unmatched := compiler.Compile(tt.fields, intent.RepositoryContext{})
			assert.NotContains(t, unmatched.RuleIDs, "match-label", "%s condition should not match only the dedicated field", tt.name)
		})
	}
}

// TestSpec_PublicAPI_Resolver_UnmappedLabels enforces the README status
// contract for labels that do not match any known intent category.
func TestSpec_PublicAPI_Resolver_UnmappedLabels(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{
		MatchLabels: func([]string) []string { return nil },
	}
	tests := []struct {
		name   string
		call   func() intent.IntentRecord
		source intent.AttributionSource
	}{
		{
			name: "issue labels",
			call: func() intent.IntentRecord {
				return resolver.ResolveIssue("issue", "https://example.com/issues/1", []string{"unknown"})
			},
			source: intent.SourceIssueLabels,
		},
		{
			name: "pull request labels",
			call: func() intent.IntentRecord {
				return resolver.ResolvePullRequest(intent.PullRequestData{Labels: []string{"unknown"}})
			},
			source: intent.SourceArtifactLabels,
		},
		{
			name: "closing issue labels",
			call: func() intent.IntentRecord {
				return resolver.ResolvePullRequest(intent.PullRequestData{
					ClosingIssues: []intent.RootReference{{Labels: []string{"unknown"}}},
				})
			},
			source: intent.SourceClosingIssue,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			record := tt.call()
			assert.Equal(t, intent.AttributionUnmapped, record.Status,
				"%s should be unmapped when labels match no category", tt.name)
			assert.Equal(t, tt.source, record.Source, "%s should retain the documented attribution source", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ResolvePullRequest_ClosingIssueBlocksFallback enforces the
// Overview rule that even an unmapped closing issue prevents PR-label fallback.
func TestSpec_PublicAPI_ResolvePullRequest_ClosingIssueBlocksFallback(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{
		MatchLabels: func(labels []string) []string {
			for _, label := range labels {
				if label == "security" {
					return []string{label}
				}
			}
			return nil
		},
	}
	record := resolver.ResolvePullRequest(intent.PullRequestData{
		ClosingIssues: []intent.RootReference{{Labels: []string{"uncategorized"}}},
		Labels:        []string{"security"},
	})
	assert.Equal(t, intent.AttributionUnmapped, record.Status,
		"a single unmapped closing issue should prevent matching PR labels from supplying intent")
	assert.Equal(t, intent.SourceClosingIssue, record.Source,
		"the closing issue should remain the source when PR labels match a category")
}

// TestSpec_PublicAPI_PolicyCompiler_Wildcards enforces the Policy rule types
// contract that empty conditions match and apply the documented policy fragment.
func TestSpec_PublicAPI_PolicyCompiler_Wildcards(t *testing.T) {
	t.Parallel()
	for _, scope := range []string{"organization", "repository", "intent", "workflow"} {
		t.Run(scope, func(t *testing.T) {
			compiler := intent.PolicyCompiler{Rules: []intent.PolicyRule{{
				ID: "wildcard-" + scope, Scope: scope,
				When: intent.PolicyCondition{},
				Set:  intent.ExecutionPolicy{Autonomy: "supervised", WriteScope: "feature_branch"},
			}}}
			policy := compiler.Compile(intent.IntentRecord{Status: intent.AttributionMapped}, intent.RepositoryContext{})
			assert.Contains(t, policy.RuleIDs, "wildcard-"+scope, "an empty condition should match at %s scope", scope)
			assert.Equal(t, "supervised", policy.Autonomy, "a matching wildcard should merge its autonomy field")
			assert.Equal(t, "feature_branch", policy.WriteScope, "a matching wildcard should merge its write scope")
		})
	}
}

// TestSpec_ThreadSafety_Resolver enforces the README concurrent-use guarantee
// using the stateless label matcher from the Usage Examples.
func TestSpec_ThreadSafety_Resolver(t *testing.T) {
	t.Parallel()
	resolver := intent.Resolver{
		ResolverVersion: "v1",
		MatchLabels: func(labels []string) []string {
			for _, label := range labels {
				if label == "security" {
					return []string{label}
				}
			}
			return nil
		},
	}
	var workers sync.WaitGroup
	for range 16 {
		workers.Go(func() {
			issue := resolver.ResolveIssue("issue", "https://example.com/issues/1", []string{"security"})
			assert.Equal(t, intent.AttributionMapped, issue.Status, "concurrent issue resolution should remain mapped")
			assert.Equal(t, intent.SourceIssueLabels, issue.Source, "concurrent issue resolution should keep its source")
			pr := resolver.ResolvePullRequest(intent.PullRequestData{Labels: []string{"security"}})
			assert.Equal(t, intent.AttributionMapped, pr.Status, "concurrent PR resolution should remain mapped")
			assert.Equal(t, intent.SourceArtifactLabels, pr.Source, "concurrent PR resolution should keep its source")
		})
	}
	workers.Wait()
}
