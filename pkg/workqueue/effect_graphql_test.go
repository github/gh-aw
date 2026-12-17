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
