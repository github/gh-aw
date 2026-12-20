//go:build !js && !wasm

package workqueue

import (
	"net/http"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// graphqlAdapterJSON is a valid github_graphql adapter adding a Thing.
const graphqlAdapterJSON = `{"mode":"prepared","effect-type":"github_graphql","target-repo":"owner/repo","field-map":{"body":"text"},"graphql":{"mutation":"addThing","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing","repository-field":"repository.nameWithOwner","repository-input":"repositoryId","permission":"issues"}}`

// graphqlAdapterWith is the valid adapter with edit applied to its graphql config.
func graphqlAdapterWith(t *testing.T, edit func(adapter, config object)) object {
	t.Helper()
	adapter := apiAdapterObject(t, graphqlAdapterJSON)
	if edit != nil {
		edit(adapter, adapter["graphql"].(object))
	}
	return adapter
}

// graphqlAdapterAnswer answers GraphQL requests whose query contains operation.
func graphqlAdapterAnswer(operation string, status int, body any) func(request apiRequest) (int, any, bool) {
	return func(request apiRequest) (int, any, bool) {
		if request.Path != "/graphql" {
			return 0, nil, false
		}
		query, _ := request.Body.(object)["query"].(string)
		return status, body, strings.Contains(query, operation)
	}
}

// graphqlAdapterMutation answers the effect mutation with thing as its node.
func graphqlAdapterMutation(thing any) func(request apiRequest) (int, any, bool) {
	return graphqlAdapterAnswer("ClaimAdapterEffect", http.StatusOK, object{"data": object{"addThing": object{"thing": thing}}})
}

func TestAdapterGraphqlSuccess(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input string
		// variables are the mutation's expected input variables.
		variables object
		// lookup reports whether the repository node ID is queried first.
		lookup bool
	}{
		{name: "repository id", input: "repositoryId", variables: object{"body": "thing", "repositoryId": "R_1"}, lookup: true},
		{name: "repository name", input: "repositoryNameWithOwner", variables: object{"body": "thing", "repositoryNameWithOwner": scenarioRepository}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newAPIAdapterHarness(t, nil)
			adapter := graphqlAdapterWith(t, func(_, config object) { config["repository-input"] = tc.input })
			result, err := h.x.executeGraphQLAdapter(t.Context(), claimEffectRequest{Kind: "github_graphql", Adapter: adapter, Message: apiAdapterObject(t, `{"type":"github_graphql","body":"thing"}`)}, false)
			require.NoError(t, err)
			require.Equal(t, object{"success": true, "repo": scenarioRepository, "id": "T_1"}, result)
			writes := h.writes(t)
			lookups := 0
			for _, write := range writes {
				require.Equal(t, http.MethodPost, write.Method)
				require.Equal(t, "/graphql", write.Path)
				if query, _ := write.Body.(object)["query"].(string); strings.Contains(query, "ClaimAdapterRepository") {
					require.Equal(t, object{"owner": "owner", "name": "repo"}, write.Body.(object)["variables"])
					lookups++
				}
			}
			require.Equal(t, tc.lookup, lookups == 1)
			mutation := writes[len(writes)-1].Body.(object)
			require.Equal(t, "mutation ClaimAdapterEffect($input:AddThingInput!) { addThing(input:$input) { thing { __typename id repository { nameWithOwner } } } }", mutation["query"])
			require.Equal(t, object{"input": tc.variables}, mutation["variables"])
			require.Empty(t, h.x.targetRepository, "the adapter's target repository is restored")
		})
	}
}

func TestAdapterGraphqlStagedSendsNothing(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	result, err := h.x.executeGraphQLAdapter(t.Context(), claimEffectRequest{Adapter: graphqlAdapterWith(t, nil), Message: apiAdapterObject(t, `{"type":"github_graphql","body":"thing"}`)}, true)
	require.NoError(t, err)
	require.Equal(t, object{"success": true, "staged": true, "claim_handle": h.x.identity.ClaimHandle}, result)
	require.Empty(t, h.writes(t))
}

func TestAdapterGraphqlErrors(t *testing.T) {
	t.Parallel()
	message := `{"type":"github_graphql","body":"thing"}`
	repository := func(id any, name string) func(request apiRequest) (int, any, bool) {
		return graphqlAdapterAnswer("ClaimAdapterRepository", http.StatusOK, object{"data": object{"repository": object{"id": id, "nameWithOwner": name}}})
	}
	cases := []struct {
		name      string
		adapter   any
		message   string
		env       map[string]string
		intercept func(request apiRequest) (int, any, bool)
		code      string
		error     string
		status    int
	}{
		{name: "adapter not an object", adapter: "adapter", message: message, code: "request_invalid", error: "request_invalid: Claim adapter must be an object"},
		{name: "graphql config missing", adapter: graphqlAdapterWith(t, func(a, _ object) { delete(a, "graphql") }), message: message, code: "ledger_invalid"},
		{name: "reserved mutation name", adapter: graphqlAdapterWith(t, func(_, c object) { c["mutation"] = "query" }), message: message, error: "E001: Trusted GraphQL adapter requires fixed native operation names"},
		{name: "invalid input type", adapter: graphqlAdapterWith(t, func(_, c object) { c["input-type"] = "Add-Thing" }), message: message, error: "E001: Trusted GraphQL adapter requires fixed native operation names"},
		{name: "unknown repository input", adapter: graphqlAdapterWith(t, func(_, c object) { c["repository-input"] = "owner" }), message: message, error: "Trusted GraphQL adapter requires explicit repository input binding"},
		{name: "unknown permission", adapter: graphqlAdapterWith(t, func(_, c object) { c["permission"] = "admin" }), message: message, error: "Trusted GraphQL adapter requires an explicit native write permission"},
		{name: "reserved field", adapter: graphqlAdapterWith(t, func(a, _ object) { a["field-map"].(object)["repositoryId"] = "id" }), message: message, error: "Trusted GraphQL adapter has invalid or reserved effect fields"},
		{name: "reserved repository field component", adapter: graphqlAdapterWith(t, func(_, c object) { c["repository-field"] = "repository.owner" }), message: message, error: "Trusted GraphQL adapter requires a bounded native repository field path"},
		{name: "repository field path too deep", adapter: graphqlAdapterWith(t, func(_, c object) { c["repository-field"] = "a.b.c.d.e.f.g.h.i" }), message: message, error: "Trusted GraphQL adapter requires a bounded native repository field path"},
		{name: "conflicting repository", adapter: graphqlAdapterWith(t, nil), message: `{"type":"github_graphql","repo":"other/repo","body":"thing"}`, error: "Explicit Claim repository conflicts with its trusted GraphQL adapter"},
		{name: "unbound run attempt", adapter: graphqlAdapterWith(t, nil), message: message, env: map[string]string{"GITHUB_RUN_ATTEMPT": "2"}, code: "claim_not_authorized"},
		{name: "missing declared field", adapter: graphqlAdapterWith(t, nil), message: `{"type":"github_graphql"}`, error: "Trusted GraphQL adapter is missing a declared input field"},
		{name: "input over byte ceiling", adapter: graphqlAdapterWith(t, nil), message: `{"type":"github_graphql","body":"` + strings.Repeat("x", maxAdapterInputBytes) + `"}`, error: "Trusted GraphQL effect input exceeds its byte ceiling"},
		{name: "repository lookup fails", adapter: graphqlAdapterWith(t, nil), message: message, intercept: graphqlAdapterAnswer("ClaimAdapterRepository", http.StatusBadGateway, object{"message": "down"}), status: http.StatusBadGateway},
		{name: "repository identity mismatch", adapter: graphqlAdapterWith(t, nil), message: message, intercept: repository("R_1", "other/repo"), error: "Trusted GraphQL repository identity mismatch"},
		{name: "repository without node id", adapter: graphqlAdapterWith(t, nil), message: message, intercept: repository("", scenarioRepository), error: "Trusted GraphQL response has no exact native node identity"},
		{name: "conflicting selection", adapter: graphqlAdapterWith(t, func(_, c object) { c["repository-field"] = "id.nameWithOwner" }), message: message, error: "GraphQL selection contains conflicting scalar and object projections"},
		{name: "mutation without a resolvable repository", adapter: graphqlAdapterWith(t, func(_, c object) { c["repository-input"] = "none" }), message: message, error: "Claim GraphQL effect has no resolved node targets"},
		{name: "mutation fails", adapter: graphqlAdapterWith(t, nil), message: message, intercept: graphqlAdapterAnswer("ClaimAdapterEffect", http.StatusBadGateway, object{"message": "down"}), status: http.StatusBadGateway},
		{name: "mutation without node id", adapter: graphqlAdapterWith(t, nil), message: message, intercept: graphqlAdapterMutation(object{"__typename": "Thing", "repository": object{"nameWithOwner": scenarioRepository}}), error: "Trusted GraphQL response has no exact native node identity"},
		{name: "mutation of another type", adapter: graphqlAdapterWith(t, nil), message: message, intercept: graphqlAdapterMutation(object{"id": "T_1", "__typename": "Issue", "repository": object{"nameWithOwner": scenarioRepository}}), error: "GraphQL mutation returned a foreign native resource"},
		{name: "mutation without repository field", adapter: graphqlAdapterWith(t, nil), message: message, intercept: graphqlAdapterMutation(object{"id": "T_1", "__typename": "Thing", "repository": object{}}), error: "GraphQL mutation response is missing a declared field"},
		{name: "mutation in another repository", adapter: graphqlAdapterWith(t, nil), message: message, intercept: graphqlAdapterMutation(object{"id": "T_1", "__typename": "Thing", "repository": object{"nameWithOwner": "other/repo"}}), error: "GraphQL mutation returned a foreign native resource"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newAPIAdapterHarness(t, tc.env)
			h.intercept = tc.intercept
			_, err := h.x.executeGraphQLAdapter(t.Context(), claimEffectRequest{Adapter: tc.adapter, Message: apiAdapterObject(t, tc.message)}, false)
			require.Error(t, err)
			if tc.status != 0 {
				require.Equal(t, tc.status, httpStatus(err), err.Error())
				return
			}
			if tc.error == "" {
				require.Equal(t, tc.code, protocol.ErrorCode(err), err.Error())
				return
			}
			apiAdapterRequireError(t, err, tc.code, tc.error)
		})
	}
}
