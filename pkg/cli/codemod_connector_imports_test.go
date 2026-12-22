//go:build !integration

package cli

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/codemod"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLegacyConnectorImportsCodemod(t *testing.T) {
	t.Parallel()
	mod := getLegacyConnectorImportsCodemod()
	assert.Equal(t, "legacy-connector-imports", mod.ID)
	assert.NotEmpty(t, mod.Name)
	assert.NotEmpty(t, mod.Description)
	assert.NotEmpty(t, mod.IntroducedIn)
	assert.True(t, mod.Guided)
	require.NotNil(t, mod.Apply)

	const team, project, issue = "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444", "55555555-5555-4555-8555-555555555555"
	for _, test := range []struct {
		name, header string
		imports      []any
		outputs      map[string]any
	}{
		{"linear", "safe-outputs:\n  linear-create-issue: {team-id: " + team + ", project-id: " + project + ", max: 2} # keep selection\n  linear-token: ${{ secrets.LINEAR_CUSTOM }}\n",
			[]any{map[string]any{"uses": "connector:linear", "with": map[string]any{"writer-secret": "LINEAR_CUSTOM", "teams": []any{team}, "projects": []any{project}}}},
			map[string]any{"linear-create-issue": map[string]any{"max": uint64(2)}}},
		{"linear team-only creation", "safe-outputs:\n  linear-create-issue:\n    team-id: " + team + "\n    max: 3\n    staged: true\n",
			[]any{map[string]any{"uses": "connector:linear", "with": map[string]any{"writer-secret": "LINEAR_API_KEY", "teams": []any{team}}}},
			map[string]any{"linear-create-issue-in-team": map[string]any{"max": uint64(3), "staged": true}}},
		{"jira", "imports:\n  - uses: connector:jira\n    with: {site: '', projects: [APP], issue-types: [Task], issues: [APP-1], rest-writer-secret: JIRA_WRITE}\nsafe-outputs:\n  env:\n    JIRA_BASE_URL: https://acme.atlassian.net\n    JIRA_API_TOKEN: ${{ secrets.JIRA_API_TOKEN }}\n  jira-create-issue:\n  jira-update-issue: {}\n  jira-add-comment: {staged: true}\n  jira-add-label:\n",
			[]any{map[string]any{"uses": "connector:jira", "with": map[string]any{"projects": []any{"APP"}, "issue-types": []any{"Task"}, "issues": []any{"APP-1"}, "rest-writer-secret": "JIRA_WRITE", "site": "https://acme.atlassian.net"}}},
			map[string]any{"env": map[string]any{"JIRA_BASE_URL": "https://acme.atlassian.net", "JIRA_API_TOKEN": "${{ secrets.JIRA_API_TOKEN }}"}, "jira-create-issue": nil, "jira-update-issue": map[string]any{}, "jira-add-comment": map[string]any{"staged": true}, "jira-add-label": nil}},
		{"ado", "safe-outputs:\n  ado-create-work-item:\n  ado-update-work-item:\n  ado-comment-on-work-item: {max: 2} # keep selection\n  ado-assign-work-item:\n  ado-link-work-items:\n",
			[]any{map[string]any{"uses": "connector:azure-devops", "with": map[string]any{"organization": "", "project": "", "project-name": "", "work-item": "", "related-work-item": "", "assignee": ""}}},
			map[string]any{"azure-devops-create-work-item": nil, "azure-devops-update-work-item": nil, "azure-devops-comment-on-work-item": map[string]any{"max": uint64(2)}, "azure-devops-assign-work-item": nil, "azure-devops-link-work-items": nil}},
		{"existing import", "imports:\n  - common.md # keep import\n  - uses: .github/workflows/connectors/linear.md\n    with:\n      issues: [" + issue + "]\nsafe-outputs:\n  linear-add-comment:\n  linear-token: ${{ secrets.LINEAR_CUSTOM }} # rotated quarterly\n",
			[]any{"common.md", map[string]any{"uses": ".github/workflows/connectors/linear.md", "with": map[string]any{"issues": []any{issue}, "writer-secret": "LINEAR_CUSTOM"}}},
			map[string]any{"linear-add-comment": nil}},
		{"remote import", "imports:\n  - uses: github/gh-aw/.github/workflows/connectors/jira.md@abcdef\n    with: {site: '', projects: [APP], issue-types: [Bug], rest-writer-secret: JIRA_WRITE}\nsafe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net/'}\n  jira-create-issue:\n",
			[]any{map[string]any{"uses": "github/gh-aw/.github/workflows/connectors/jira.md@abcdef", "with": map[string]any{"projects": []any{"APP"}, "site": "https://acme.atlassian.net/", "issue-types": []any{"Bug"}, "rest-writer-secret": "JIRA_WRITE"}}},
			map[string]any{"env": map[string]any{"JIRA_BASE_URL": "https://acme.atlassian.net/"}, "jira-create-issue": nil}},
		{"relative import", "imports:\n  - uses: ./connectors/linear.md\n    with: {teams: [" + team + "]}\nsafe-outputs:\n  linear-update-issue: {target: " + issue + ", title: true, max: 2}\n  linear-token: ${{ secrets.CUSTOM }}\n",
			[]any{map[string]any{"uses": "./connectors/linear.md", "with": map[string]any{"teams": []any{team}, "issues": []any{issue}, "writer-secret": "CUSTOM"}}},
			map[string]any{"linear-update-issue-title": map[string]any{"max": uint64(2)}}},
		{"mixed providers", "safe-outputs:\n  linear-add-comment:\n    target: " + issue + "\n  linear-update-issue: {target: " + issue + ", title: true, body: true}\n  ado-link-work-items:\n  create-issue:\n",
			[]any{map[string]any{"uses": "connector:linear", "with": map[string]any{"writer-secret": "LINEAR_API_KEY", "issues": []any{issue}}}, map[string]any{"uses": "connector:azure-devops", "with": map[string]any{"organization": "", "project": "", "project-name": "", "work-item": "", "related-work-item": ""}}},
			map[string]any{"linear-add-comment": map[string]any{}, "linear-update-issue": map[string]any{}, "azure-devops-link-work-items": nil, "create-issue": nil}},
	} {
		t.Run(test.name, func(t *testing.T) {
			content := "---\nname: 'Keep quotes' # keep header\n" + test.header + "---\n\n# Body\nDo not rewrite ado-create-work-item here.\n"
			parsed, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			result, _, err := mod.Apply(content, parsed.Frontmatter)
			require.NoError(t, err)
			updated, err := parser.ExtractFrontmatterFromContent(result)
			require.NoError(t, err)
			assert.Equal(t, test.imports, updated.Frontmatter["imports"])
			assert.Equal(t, test.outputs, updated.Frontmatter["safe-outputs"])
			assert.Contains(t, result, "name: 'Keep quotes' # keep header")
			assert.True(t, strings.HasSuffix(result, "---\n\n# Body\nDo not rewrite ado-create-work-item here.\n"))
			if strings.Contains(content, "# keep selection") {
				assert.Contains(t, result, "# keep selection")
			}
			if strings.Contains(content, "# rotated quarterly") {
				assert.Contains(t, result, "writer-secret: LINEAR_CUSTOM # rotated quarterly")
			}

			if strings.Contains(content, "# keep import") {
				assert.Contains(t, result, "# keep import")
			}
			repeated, applied, err := mod.Apply(result, updated.Frontmatter)
			require.NoError(t, err)
			assert.False(t, applied)
			assert.Equal(t, result, repeated)
		})
	}
}

func TestLegacyConnectorImportsCodemodNoOpAndErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		header string
		fail   bool
	}{
		{"safe-outputs:\n  create-issue:\n", false},
		{"tools: {github: {}}\n", false},
		{"safe-outputs:\n  ado-upload-workitem-attachment:\n", false},
		{"safe-outputs: {}\n", false},
		{"safe-outputs:\n  create-issue: {}\n", false},
		{"imports: invalid\nsafe-outputs:\n  jira-add-comment:\n", true},
		{"safe-outputs:\n  linear-token: null\n", true},
		{"safe-outputs:\n  linear-token: literal-token\n", true},
		{"safe-outputs:\n  linear-token: ${{ secrets.ONE || secrets.TWO }}\n", true},
		{"imports:\n  - uses: .github/workflows/connectors/linear.md\n    with: {writer-secret: OTHER}\nsafe-outputs:\n  linear-token: ${{ secrets.CUSTOM }}\n", true},
		{"imports:\n  - uses: .github/workflows/connectors/linear.md\n    with: invalid\nsafe-outputs:\n  linear-token: ${{ secrets.CUSTOM }}\n", true},
		{"safe-outputs:\n  jira-add-comment:\n  ado-create-work-item:\n  azure-devops-create-work-item:\n", true},
		{"connectors:\n  jira: {experimental: true}\nsafe-outputs:\n  jira-add-comment:\n", true},
		{"imports:\n  - .github/workflows/connectors/jira.md\n  - path: /.github/workflows/connectors/jira.md\n    inputs: {}\nsafe-outputs:\n  jira-add-comment:\n", true},
	} {
		t.Run(test.header, func(t *testing.T) {
			content := "---\n" + test.header + "---\nBody\n"
			parsed, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
			if test.fail {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.False(t, applied)
			assert.Equal(t, content, result)
		})
	}
}

func TestLegacyConnectorImportsCodemodEmptyImports(t *testing.T) {
	t.Parallel()
	for _, imports := range []string{"imports:\n", "imports: null\n"} {
		content := "---\n" + imports + "safe-outputs:\n  linear-token: ${{ secrets.LINEAR_CUSTOM }}\n---\nBody\n"
		parsed, err := parser.ExtractFrontmatterFromContent(content)
		require.NoError(t, err)
		result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
		require.NoError(t, err)
		require.True(t, applied)
		updated, err := parser.ExtractFrontmatterFromContent(result)
		require.NoError(t, err)
		assert.Equal(t, []any{map[string]any{
			"uses": "connector:linear",
			"with": map[string]any{"writer-secret": "LINEAR_CUSTOM"},
		}}, updated.Frontmatter["imports"])
	}
}

func TestLegacyConnectorImportsCodemodPathAndInputs(t *testing.T) {
	t.Parallel()
	content := "---\nimports:\n  aw:\n    - path: /.github/workflows/connectors/linear.md\n      inputs:\n        teams: [approved]\n        issues: [55555555-5555-4555-8555-555555555555]\n  skills: [example/skill]\nsafe-outputs:\n  linear-add-comment:\n  linear-token: ${{ secrets.CUSTOM }} # rotated quarterly\n---\nBody\n"
	parsed, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)
	result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
	require.NoError(t, err)
	require.True(t, applied)
	updated, err := parser.ExtractFrontmatterFromContent(result)
	require.NoError(t, err)
	importGroup := updated.Frontmatter["imports"].(map[string]any)
	imports := importGroup["aw"].([]any)
	require.Len(t, imports, 1)
	importEntry := imports[0].(map[string]any)
	assert.Equal(t, "/.github/workflows/connectors/linear.md", importEntry["path"])
	inputs := importEntry["inputs"].(map[string]any)
	assert.Equal(t, []any{"approved"}, inputs["teams"])
	assert.Equal(t, "CUSTOM", inputs["writer-secret"])
	assert.NotContains(t, importEntry, "with")
	assert.Equal(t, []any{"example/skill"}, importGroup["skills"])
	assert.Contains(t, result, "writer-secret: CUSTOM # rotated quarterly")
	assert.NotContains(t, result, "linear-token:")
}

func TestLegacyConnectorImportsCodemodPreservesADOResourceInputs(t *testing.T) {
	t.Parallel()
	content := "---\nimports:\n  - path: /.github/workflows/connectors/azure-devops.md\n    inputs:\n      organization: fabrikam\n      project: 22222222-2222-4222-8222-222222222222\n      project-name: Fabrikam\n      work-item: \"123\"\n      related-work-item: \"124\"\nsafe-outputs:\n  ado-link-work-items:\n---\nBody\n"
	parsed, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)
	result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
	require.NoError(t, err)
	require.True(t, applied)
	updated, err := parser.ExtractFrontmatterFromContent(result)
	require.NoError(t, err)
	entry := updated.Frontmatter["imports"].([]any)[0].(map[string]any)
	inputs := entry["inputs"].(map[string]any)
	assert.Equal(t, "fabrikam", inputs["organization"])
	assert.Equal(t, "22222222-2222-4222-8222-222222222222", inputs["project"])
	assert.Equal(t, "Fabrikam", inputs["project-name"])
	assert.Equal(t, "123", inputs["work-item"])
	assert.Equal(t, "124", inputs["related-work-item"])
	assert.NotContains(t, entry, "with")
}

func TestLegacyConnectorImportsCodemodPreservesReviewedInputs(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, header string
		provider     string
		applied      bool
		check        func(*testing.T, map[string]any)
	}{
		{
			name:     "jira",
			header:   "imports:\n  - path: /.github/workflows/connectors/jira.md\n    inputs:\n      site: https://jira.example.test\n      issue-types: [Bug]\n      projects: [APP]\nsafe-outputs:\n  jira-create-issue:\n",
			provider: "jira",
			applied:  false,
			check: func(t *testing.T, inputs map[string]any) {
				assert.Equal(t, "https://jira.example.test", inputs["site"])
				assert.Equal(t, []any{"Bug"}, inputs["issue-types"])
				assert.Equal(t, []any{"APP"}, inputs["projects"])
			},
		},
		{
			name:     "azure devops",
			header:   "imports:\n  - path: /.github/workflows/connectors/azure-devops.md\n    inputs:\n      organization: reviewed-org\n      project: 11111111-1111-4111-8111-111111111111\nsafe-outputs:\n  ado-link-work-items:\n",
			provider: "azure-devops",
			applied:  true,
			check: func(t *testing.T, inputs map[string]any) {
				assert.Equal(t, "reviewed-org", inputs["organization"])
				assert.Equal(t, "11111111-1111-4111-8111-111111111111", inputs["project"])
				assert.Empty(t, inputs["project-name"])
				assert.Empty(t, inputs["work-item"])
				assert.Empty(t, inputs["related-work-item"])
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			content := "---\n" + test.header + "---\nBody\n"
			parsed, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
			require.NoError(t, err)
			assert.Equal(t, test.applied, applied)
			if !test.applied {
				assert.Equal(t, content, result)
			}
			updated, err := parser.ExtractFrontmatterFromContent(result)
			require.NoError(t, err)
			imports := updated.Frontmatter["imports"].([]any)
			require.Len(t, imports, 1)
			importEntry := imports[0].(map[string]any)
			inputs := importEntry["inputs"].(map[string]any)
			test.check(t, inputs)
			assert.NotContains(t, importEntry, "with")
			if test.provider == "azure-devops" {
				assert.Nil(t, updated.Frontmatter["safe-outputs"].(map[string]any)["azure-devops-link-work-items"])
				assert.NotContains(t, updated.Frontmatter["safe-outputs"].(map[string]any), "ado-link-work-items")
			}
		})
	}
}

func TestLegacyConnectorImportsCodemodCompiler(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	path := filepath.Join(root, ".github", "workflows", "legacy-connector-test.md")
	content := "---\non: workflow_dispatch\nengine: copilot\npermissions:\n  contents: read\nsafe-outputs:\n  ado-create-work-item:\n---\nUse approved resources only.\n"
	_, err = workflow.NewCompiler(workflow.WithNoEmit(true)).ParseWorkflowString(content, path)
	require.Error(t, err)
	parsed, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)
	result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
	require.NoError(t, err)
	require.True(t, applied)
	_, err = workflow.NewCompiler(workflow.WithNoEmit(true)).ParseWorkflowString(result, path)
	require.Error(t, err, "importing a connector must not authorize unscoped writes")

	result, _, err = codemod.Apply(result, func(f *codemod.Frontmatter) error {
		entries, _ := f.Lookup("imports")
		mapping := entries.([]any)[0].(map[string]any)
		inputs := maps.Clone(mapping["with"].(map[string]any))
		maps.Copy(inputs, map[string]any{"organization": "contoso", "project": "33333333-3333-4333-8333-333333333333", "project-name": "Approved Project", "work-item": "123", "related-work-item": "124", "work-item-types": []any{"Task"}})
		return f.Set([]string{"imports"}, []any{map[string]any{"uses": mapping["uses"], "with": inputs}})
	})
	require.NoError(t, err)
	data, err := workflow.NewCompiler(workflow.WithNoEmit(true)).ParseWorkflowString(result, path)
	require.NoError(t, err)
	require.NotNil(t, data.Connectors.Resolved["azure-devops"].SafeOutputs)
}

// Fixtures mirror real legacy workflows: runtime vars and split credentials, as originally
// authored, after an earlier gh aw fix wrote placeholders, and after operator review.
func TestLegacyConnectorImportsCodemodGuidedMigrations(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	path := filepath.Join(root, ".github", "workflows", "legacy-connector-test.md")
	const header = "on:\n  workflow_dispatch:\npermissions:\n  contents: read\n  actions: read\nengine: copilot\n"
	const jiraOutputs = "safe-outputs:\n  env:\n    JIRA_BASE_URL: ${{ vars.JIRA_BASE_URL }}\n    JIRA_PROJECT_KEY: ${{ vars.JIRA_PROJECT_KEY }}\n    JIRA_USER_EMAIL: ${{ secrets.JIRA_USER_EMAIL }}\n    JIRA_API_TOKEN: ${{ secrets.JIRA_API_TOKEN }}\n  jira-create-issue:\n    max: 1\n"
	const jiraBody = "---\n\nCreate one Jira Task in project `${{ env.JIRA_PROJECT_KEY }}`.\n"
	const linearBody = "---\n\nCreate one Linear issue titled \"gh-aw E2E Linear safe-output test\".\n"
	for _, test := range []struct {
		name, provider, original, partial, reviewed string
		partialCompile                              string
		blockers                                    []string
		reviewedOutput                              string
	}{
		{
			name:     "jira",
			provider: "jira",
			original: "---\n" + header + jiraOutputs + jiraBody,
			partial:  "---\nimports:\n  - uses: connector:jira\n    with:\n      issue-types: []\n      site: \"\"\n" + header + jiraOutputs + jiraBody,
			reviewed: "---\nimports:\n  - uses: connector:jira\n    with:\n      issue-types: [Task]\n      site: https://acme.atlassian.net\n      projects: [APP]\n      rest-writer-secret: JIRA_REST_BASIC_AUTH\n" + header + jiraOutputs + jiraBody,
			blockers: []string{
				"site: legacy safe-outputs.env.JIRA_BASE_URL is resolved only at runtime",
				"An Atlassian API gateway URL such as https://api.atlassian.com/ex/jira/<cloud-id> is not a site origin",
				"projects: legacy jira-create-issue let the agent choose any project key",
				"JIRA_PROJECT_KEY (\"${{ vars.JIRA_PROJECT_KEY }}\") was only prompt context",
				"issue-types: legacy jira-create-issue let the agent choose any issue type",
				"rest-writer-secret: legacy credentials are separate values",
				"base64(account-email:api-token)",
				"site: https://<your-site>.atlassian.net",
			},
			partialCompile: `'with' input "site" does not match its import-schema pattern`,
			reviewedOutput: "jira-create-issue",
		},
		{
			name:     "linear",
			provider: "linear",
			original: "---\n" + header + "safe-outputs:\n  linear-token: ${{ secrets.LINEAR_API_KEY }}\n  linear-create-issue:\n    team-id: ${{ vars.LINEAR_TEAM_ID }}\n    max: 1\n" + linearBody,
			partial:  "---\nimports:\n  - uses: connector:linear\n    with:\n      writer-secret: LINEAR_API_KEY\n" + header + "safe-outputs:\n  linear-create-issue:\n    team-id: ${{ vars.LINEAR_TEAM_ID }}\n    max: 1\n" + linearBody,
			reviewed: "---\nimports:\n  - uses: connector:linear\n    with:\n      writer-secret: LINEAR_API_KEY\n      teams: [33333333-3333-4333-8333-333333333333]\n" + header + "safe-outputs:\n  linear-create-issue:\n    team-id: ${{ vars.LINEAR_TEAM_ID }}\n    max: 1\n" + linearBody,
			blockers: []string{
				"teams: legacy safe-outputs.linear-create-issue.team-id \"${{ vars.LINEAR_TEAM_ID }}\" is resolved only at runtime",
				"Do not copy LINEAR_TEAM_ID into create-team-secret",
				"renames safe-outputs.linear-create-issue to linear-create-issue-in-team",
				"teams: [<lowercase team UUID>]",
			},
			partialCompile: `"team-id" is a legacy native option`,
			reviewedOutput: "linear-create-issue-in-team",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, content := range []string{test.original, test.partial} {
				parsed, err := parser.ExtractFrontmatterFromContent(content)
				require.NoError(t, err)
				result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
				require.Error(t, err)
				assert.False(t, applied)
				assert.Equal(t, content, result, "blocked migrations must not write placeholders")
				assert.Contains(t, err.Error(), "no changes were written")
				for _, blocker := range test.blockers {
					assert.Contains(t, err.Error(), blocker)
				}
				assert.NotContains(t, err.Error(), "example.atlassian.net")
			}
			_, err := workflow.NewCompiler(workflow.WithNoEmit(true)).ParseWorkflowString(test.partial, path)
			require.ErrorContains(t, err, test.partialCompile)

			parsed, err := parser.ExtractFrontmatterFromContent(test.reviewed)
			require.NoError(t, err)
			result, _, err := getLegacyConnectorImportsCodemod().Apply(test.reviewed, parsed.Frontmatter)
			require.NoError(t, err)
			updated, err := parser.ExtractFrontmatterFromContent(result)
			require.NoError(t, err)
			outputs := updated.Frontmatter["safe-outputs"].(map[string]any)
			assert.Equal(t, map[string]any{"max": uint64(1)}, outputs[test.reviewedOutput], "max must be preserved without legacy destination options")
			repeated, applied, err := getLegacyConnectorImportsCodemod().Apply(result, updated.Frontmatter)
			require.NoError(t, err)
			assert.False(t, applied)
			assert.Equal(t, result, repeated)
			data, err := workflow.NewCompiler(workflow.WithNoEmit(true)).ParseWorkflowString(result, path)
			require.NoError(t, err)
			require.NotNil(t, data.Connectors.Resolved[test.provider].SafeOutputs)
		})
	}
}

func TestLegacyConnectorImportsCodemodDestinationBlockers(t *testing.T) {
	t.Parallel()
	const team, other = "33333333-3333-4333-8333-333333333333", "66666666-6666-4666-8666-666666666666"
	for _, test := range []struct {
		name, header, message string
	}{
		{"linear team key", "safe-outputs:\n  linear-create-issue: {team-id: ENG}\n", "is a team key, name or non-lowercase ID"},
		{"linear uppercase team", "safe-outputs:\n  linear-create-issue: {team-id: 33333333-3333-4333-8333-33333333333A}\n", "is a team key, name or non-lowercase ID"},
		{"linear default team", "safe-outputs:\n  linear-create-issue:\n", "it used secrets.LINEAR_TEAM_ID at runtime"},
		{"linear env team", "safe-outputs:\n  env: {LINEAR_TEAM_ID: '${{ secrets.TEAM }}'}\n  linear-create-issue:\n", "legacy safe-outputs.env.LINEAR_TEAM_ID"},
		{"linear project slug", "safe-outputs:\n  linear-create-issue: {team-id: " + team + ", project-id: abcdef123456}\n", "a project URL slug ID must be resolved to its UUID"},
		{"linear conflicting grant", "imports:\n  - uses: connector:linear\n    with: {teams: [" + other + "]}\nsafe-outputs:\n  linear-create-issue: {team-id: " + team + "}\n", "the existing teams grant [" + other + "] differs from legacy"},
		{"linear divergent targets", "safe-outputs:\n  linear-add-comment: {target: " + team + "}\n  linear-update-issue: {target: " + other + ", body: true}\n", "require different issues grants"},
		{"linear issue identifier", "safe-outputs:\n  linear-add-comment: {target: ENG-123}\n", "an identifier such as ENG-123 must be resolved to its UUID"},
		{"linear untargeted comment", "safe-outputs:\n  linear-add-comment:\n", "had no fixed target"},
		{"linear rename collision", "safe-outputs:\n  linear-update-issue: {target: " + team + ", title: true}\n  linear-update-issue-title:\n", "linear-update-issue-title already exists"},
		{"linear env token", "safe-outputs:\n  env: {GH_AW_LINEAR_TOKEN: literal}\n  linear-add-comment: {target: " + team + "}\n", "is not a single secrets.NAME reference"},
		{"linear invalid grant", "imports:\n  - uses: connector:linear\n    with: {issues: [ENG-123]}\nsafe-outputs:\n  linear-add-comment: {target: '${{ vars.ISSUE }}'}\n", "grant must contain only lowercase UUIDs"},
		{"linear multiple targets", "imports:\n  - uses: connector:linear\n    with: {issues: [" + team + ", " + other + "]}\nsafe-outputs:\n  linear-add-comment: {target: ENG-123}\n", "must be resolved to its UUID"},
		{"linear disabled fields", "safe-outputs:\n  linear-update-issue: {target: " + team + ", title: false, body: false}\n", "at least one enabled"},
		{"linear nonboolean field", "safe-outputs:\n  linear-update-issue: {target: " + team + ", title: hello}\n", "must be boolean flags"},
		{"linear conflicting env token", "imports:\n  - uses: connector:linear\n    with: {writer-secret: NEW}\nsafe-outputs:\n  env: {GH_AW_LINEAR_TOKEN: '${{ secrets.OLD }}'}\n  linear-add-comment: {target: " + team + "}\n", "conflicts with legacy safe-outputs.env.GH_AW_LINEAR_TOKEN"},
		{"linear comment samples", "safe-outputs:\n  linear-add-comment:\n    target: " + team + "\n    samples: [{body: hello}]\n", "samples require review"},
		{"linear create samples", "safe-outputs:\n  linear-create-issue:\n    team-id: " + team + "\n    samples: [{title: hello}]\n", "samples require review"},
		{"jira gateway", "imports:\n  - uses: connector:jira\n    with: {site: '', issues: [APP-1]}\nsafe-outputs:\n  env: {JIRA_BASE_URL: 'https://api.atlassian.com/ex/jira/abc'}\n  jira-add-comment:\n", "is not an exact HTTPS origin; the connector calls Jira REST paths on the site origin"},
		{"jira no site", "safe-outputs:\n  jira-add-label:\n", "no legacy JIRA_BASE_URL literal was authored"},
		{"jira untargeted", "safe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net'}\n  jira-update-issue:\n", "issues: legacy jira-update-issue could target any issue"},
		{"jira project grant", "imports:\n  - uses: connector:jira\n    with: {site: '', projects: [app], issue-types: [Task]}\nsafe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net'}\n  jira-create-issue:\n", "[app] are not exact Jira project keys"},
		{"jira site path", "imports:\n  - uses: connector:jira\n    with: {site: 'https://acme.atlassian.net/jira', issues: []}\nsafe-outputs:\n  env: {JIRA_API_TOKEN: x}\n  jira-add-comment:\n", "the existing site is not an exact HTTPS origin"},
		{"jira conflict", "imports:\n  - uses: connector:jira\n    with: {site: 'https://other.atlassian.net', issues: []}\nsafe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net'}\n  jira-add-comment:\n", "differs from legacy JIRA_BASE_URL"},
		{"jira implicit credential", "safe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net'}\n  jira-add-comment:\n", "rest-writer-secret: legacy credentials are separate"},
		{"jira mixed writes", "imports:\n  - uses: connector:jira\n    with: {site: '', projects: [APP], issue-types: [Task], rest-writer-secret: JIRA_WRITE}\nsafe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net'}\n  jira-create-issue:\n  jira-add-comment:\n", "issues: legacy"},
		{"jira runtime issue type", "imports:\n  - uses: connector:jira\n    with: {site: '', projects: [APP], issue-types: ['${{ vars.TYPE }}'], rest-writer-secret: JIRA_WRITE}\nsafe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net'}\n  jira-create-issue:\n", "issue-types must contain exact literal names"},
	} {
		t.Run(test.name, func(t *testing.T) {
			content := "---\n" + test.header + "---\nBody\n"
			parsed, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
			require.ErrorContains(t, err, test.message)
			assert.False(t, applied)
			assert.Equal(t, content, result)
		})
	}
}

func TestLegacyConnectorImportsCodemodSkipsReviewedConnectorWorkflows(t *testing.T) {
	t.Parallel()
	for _, header := range []string{
		"imports:\n  - uses: connector:jira\n    with: {projects: [APP]}\nsafe-outputs:\n  jira-create-issue:\n",
		"imports:\n  - connector:linear\nsafe-outputs:\n  linear-add-comment:\n",
		"imports:\n  - uses: connector:linear\n    with: {issues: [33333333-3333-4333-8333-333333333333], teams: []}\nsafe-outputs:\n  env: {LINEAR_TEAM_ID: OTHER}\n  linear-add-comment:\n",
		"imports:\n  - uses: connector:jira\n    with: {site: 'https://other.atlassian.net'}\nsafe-outputs:\n  env: {JIRA_BASE_URL: 'https://acme.atlassian.net'}\n  jira-add-comment:\n",
	} {
		content := "---\n" + header + "---\nBody\n"
		parsed, err := parser.ExtractFrontmatterFromContent(content)
		require.NoError(t, err)
		result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
		require.NoError(t, err)
		assert.False(t, applied)
		assert.Equal(t, content, result)
	}
}

func TestLegacyConnectorReviewFixes(t *testing.T) {
	t.Parallel()
	const id = "33333333-3333-4333-8333-333333333333"
	for _, test := range []struct {
		name, header, want string
	}{
		{"sparse update", "safe-outputs:\n  linear-update-issue: {target: " + id + ", title: false, body: true}\n", "linear-update-issue-body:"},
		{"team only with project grant", "imports:\n  - uses: connector:linear\n    with: {projects: [" + id + "]}\nsafe-outputs:\n  linear-create-issue: {team-id: " + id + "}\n", "linear-create-issue-in-team:"},
		{"retained env", "safe-outputs:\n  env: {LINEAR_TEAM_ID: 66666666-6666-4666-8666-666666666666}\n  linear-create-issue: {team-id: " + id + ", project-id: " + id + "}\n", "linear-create-issue:"},
	} {
		t.Run(test.name, func(t *testing.T) {
			content := "---\n" + test.header + "---\nBody\n"
			parsed, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
			require.NoError(t, err)
			require.True(t, applied)
			assert.Contains(t, result, test.want)
			updated, err := parser.ExtractFrontmatterFromContent(result)
			require.NoError(t, err)
			repeated, applied, err := getLegacyConnectorImportsCodemod().Apply(result, updated.Frontmatter)
			require.NoError(t, err)
			assert.False(t, applied)
			assert.Equal(t, result, repeated)
		})
	}
}

func TestLegacyJiraSiteOriginSafety(t *testing.T) {
	t.Parallel()
	for _, origin := range []string{
		"HTTPS://acme.atlassian.net",
		"https://*.atlassian.net",
		`https://acme.atlassian.net\@other.example`,
		"https://" + strings.Repeat("x", 5) + ":" + strings.Repeat("y", 8) + "@acme.atlassian.net",
	} {
		t.Run(origin, func(t *testing.T) {
			content := "---\nsafe-outputs:\n  env:\n    JIRA_BASE_URL: '" + origin + "'\n  jira-add-comment:\n---\nBody\n"
			parsed, err := parser.ExtractFrontmatterFromContent(content)
			require.NoError(t, err)
			result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
			require.ErrorContains(t, err, "is not an exact HTTPS origin")
			assert.NotContains(t, err.Error(), origin)
			assert.False(t, applied)
			assert.Equal(t, content, result)
		})
	}
}

func TestLegacyConnectorImportsCodemodObjectImports(t *testing.T) {
	t.Parallel()
	content := "---\nimports:\n  aw:\n    - common.md # keep import\n  skills: [example/skill]\nsafe-outputs:\n  linear-token: ${{ secrets.LINEAR_CUSTOM }}\n---\nBody\n"
	parsed, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)
	result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
	require.NoError(t, err)
	require.True(t, applied)
	updated, err := parser.ExtractFrontmatterFromContent(result)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"aw": []any{"common.md", map[string]any{"uses": "connector:linear", "with": map[string]any{"writer-secret": "LINEAR_CUSTOM"}}}, "skills": []any{"example/skill"}}, updated.Frontmatter["imports"])
	assert.Contains(t, result, "# keep import")
	repeated, applied, err := getLegacyConnectorImportsCodemod().Apply(result, updated.Frontmatter)
	require.NoError(t, err)
	assert.False(t, applied)
	assert.Equal(t, result, repeated)
}

func TestLegacyConnectorImportsCodemodReusesShortName(t *testing.T) {
	content := "---\nimports:\n  - uses: connector:jira\n    with:\n      site: ''\n      issues: [APP-1]\n      rest-writer-secret: JIRA_WRITE\nsafe-outputs:\n  env:\n    JIRA_BASE_URL: https://acme.atlassian.net\n  jira-add-comment:\n---\nBody\n"
	parsed, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err)
	result, applied, err := getLegacyConnectorImportsCodemod().Apply(content, parsed.Frontmatter)
	require.NoError(t, err)
	require.True(t, applied)
	updated, err := parser.ExtractFrontmatterFromContent(result)
	require.NoError(t, err)
	imports := updated.Frontmatter["imports"].([]any)
	require.Len(t, imports, 1)
	entry := imports[0].(map[string]any)
	assert.Equal(t, "connector:jira", entry["uses"])
	assert.Equal(t, map[string]any{"issues": []any{"APP-1"}, "site": "https://acme.atlassian.net", "rest-writer-secret": "JIRA_WRITE"}, entry["with"])
	assert.NotContains(t, result, ".github/workflows/connectors/jira.md")
}
