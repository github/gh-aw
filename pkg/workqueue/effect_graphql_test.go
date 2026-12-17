package workqueue

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEffectGraphqlIsGraphMutation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		query    string
		mutation bool
		invalid  bool
	}{
		{name: "anonymous query", query: `{ viewer { login } }`},
		{name: "named query with inline fragment and directive", query: `query Q($skip: Boolean = false) { node(id: "x") { ... on Issue @skip(if: $skip) { title } } }`},
		{name: "mutation", query: `mutation { addComment(input: {subjectId: $id, body: "x"}) { clientMutationId } }`, mutation: true},
		{name: "mutation word in a comment", query: "# mutation\n{ viewer { login } }"},
		{name: "bare CR ends a comment", query: "query { viewer { login } }\r# x\rmutation M { closeIssue(input: {issueId: \"x\"}) { clientMutationId } }", mutation: true},
		{name: "CRLF ends a comment", query: "# x\r\nmutation M { closeIssue(input: {issueId: \"x\"}) { clientMutationId } }", mutation: true},
		{name: "mutation word in a string", query: `query { search(query: "mutation") { issueCount } }`},
		{name: "mutation word in a block string", query: `query { search(query: """mutation""") { issueCount } }`},
		{name: "hash in a string does not hide a mutation", query: `fragment F on Issue { title(x: "#") } mutation { closeIssue(input: {issueId: $id}) { clientMutationId } }`, mutation: true},
		{name: "query then mutation", query: `query A { viewer { login } } mutation B { closeIssue(input: {issueId: $id}) { clientMutationId } }`, mutation: true},
		{name: "object default in variables", query: `mutation M($input: CloseIssueInput = {issueId: "x"}) { closeIssue(input: $input) { clientMutationId } }`, mutation: true},
		{name: "unterminated string", query: `mutation { closeIssue(input: {issueId: "x}) { clientMutationId } }`, invalid: true},
		{name: "unterminated block string", query: `query { search(query: """mutation) { issueCount } }`, invalid: true},
		{name: "unbalanced selection", query: `mutation { closeIssue(input: {issueId: $id}) { clientMutationId }`, invalid: true},
		{name: "definition without selection set", query: `mutation M`, invalid: true},
		{name: "fragments only", query: `fragment F on Issue { title }`, invalid: true},
		{name: "unknown definition", query: `extend type Issue { x: Int }`, invalid: true},
		{name: "empty document", query: "  # nothing\n", invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mutation, err := isGraphMutation(tt.query)
			if tt.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.mutation, mutation)
		})
	}
}

// A createCommitOnBranch receipt carries the branch and expected head that a
// verified lost acknowledgment is reconciled against; other operations carry none.
func TestEffectGraphqlCommitOnBranchReceipt(t *testing.T) {
	t.Parallel()
	commit := `mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }`
	input := object{"branch": object{"repositoryNameWithOwner": "o/r", "branchName": "feature"}, "expectedHeadOid": "abc", "message": object{"headline": "x"}}
	tests := []struct {
		name      string
		query     string
		variables object
		want      object
	}{
		{name: "variable input", query: commit, variables: object{"input": input}, want: object{"operation": "createCommitOnBranch", "branch_name": "feature", "expected_head_oid": "abc"}},
		{name: "inline input", query: `mutation($r: String!) { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: $r, branchName: "main"}, expectedHeadOid: "def"}) { commit { oid } } }`, variables: object{"r": "o/r"}, want: object{"operation": "createCommitOnBranch", "branch_name": "main", "expected_head_oid": "def"}},
		{name: "branch by ID omits absent members", query: commit, variables: object{"input": object{"branch": object{"id": "B_1"}}}, want: object{"operation": "createCommitOnBranch"}},
		{name: "other mutation", query: `mutation { addComment(input: {subjectId: "I_1", body: "x"}) { clientMutationId } }`, variables: object{}},
		{name: "two roots", query: `mutation($input: CreateCommitOnBranchInput!) { a: createCommitOnBranch(input: $input) { commit { oid } } b: createCommitOnBranch(input: $input) { commit { oid } } }`, variables: object{"input": input}},
		{name: "unsupported syntax", query: `mutation { createCommitOnBranch(input: """x""") { commit { oid } } }`, variables: object{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			receipt := commitOnBranchMutation(tt.query, tt.variables)
			if tt.want == nil {
				assert.Nil(t, receipt)
				return
			}
			require.NotNil(t, receipt)
			fields := object{}
			receipt.apply(fields)
			assert.Equal(t, tt.want, fields)
		})
	}
}
