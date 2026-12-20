//go:build !js && !wasm

package workqueue

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// adapterRepositoryQuery resolves the node ID of a GraphQL adapter's repository.
const adapterRepositoryQuery = "query ClaimAdapterRepository($owner:String!,$name:String!) { repository(owner:$owner,name:$name) { id nameWithOwner } }"

// validateGraphQLAdapter checks a github_graphql adapter's fixed mutation.
func validateGraphQLAdapter(adapter object) error {
	config, err := protocol.Closed(adapter["graphql"], []string{"mutation", "input-type", "response-field", "resource-type", "repository-field", "repository-input", "permission"}, []string{"fields", "number-field", "resource-kind"}, "trusted GraphQL adapter", "ledger_invalid")
	if err != nil {
		return err
	}
	for _, field := range []string{"mutation", "input-type", "response-field", "resource-type"} {
		name, ok := config[field].(string)
		if !ok || utf16Length(name) > 128 || !GraphQLNamePattern.MatchString(name) || slices.Contains(GraphQLReservedFields, name) {
			return protocol.PlainError("E001: Trusted GraphQL adapter requires fixed native operation names")
		}
	}
	if input, _ := config["repository-input"].(string); !slices.Contains(GraphQLRepositoryInputs, input) {
		return protocol.PlainError("Trusted GraphQL adapter requires explicit repository input binding")
	}
	if permission, _ := config["permission"].(string); !slices.Contains(AdapterWritePermissions, permission) {
		return protocol.PlainError("Trusted GraphQL adapter requires an explicit native write permission")
	}
	declared := adapterDeclarations(adapter)
	if len(declared) == 0 || len(declared) > 64 || slices.ContainsFunc(declared, func(field string) bool {
		return !GraphQLNamePattern.MatchString(field) || slices.Contains(GraphQLReservedFields, field)
	}) {
		return protocol.PlainError("Trusted GraphQL adapter has invalid or reserved effect fields")
	}
	field, ok := config["repository-field"].(string)
	if !ok || utf16Length(field) > 256 || !GraphQLPathPattern.MatchString(field) || slices.ContainsFunc(strings.Split(field, "."), func(component string) bool { return slices.Contains(GraphQLReservedFields, component) }) {
		return protocol.PlainError("Trusted GraphQL adapter requires a bounded native repository field path")
	}
	return nil
}

// graphSelectionNode is a selection set: true marks a scalar field.
type graphSelectionNode map[string]any

// graphSelection renders the sorted selection of id, __typename and paths.
func graphSelection(paths []string) (string, error) {
	root := graphSelectionNode{}
	for _, field := range append([]string{"id", "__typename"}, paths...) {
		node := root
		components := strings.Split(field, ".")
		for index, component := range components {
			if node[component] == true {
				if index != len(components)-1 {
					return "", protocol.PlainError("GraphQL selection contains conflicting scalar and object projections")
				}
				break
			}
			if index == len(components)-1 {
				if node[component] != nil {
					return "", protocol.PlainError("GraphQL selection contains conflicting scalar and object projections")
				}
				node[component] = true
			} else {
				if node[component] == nil {
					node[component] = graphSelectionNode{}
				}
				child, _ := node[component].(graphSelectionNode)
				node = child
			}
		}
	}
	var render func(node graphSelectionNode) string
	render = func(node graphSelectionNode) string {
		keys := make([]string, 0, len(node))
		for key := range node {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for index, key := range keys {
			if node[key] == true {
				parts[index] = key
			} else {
				child, _ := node[key].(graphSelectionNode)
				parts[index] = key + " { " + render(child) + " }"
			}
		}
		return strings.Join(parts, " ")
	}
	return render(root), nil
}

// graphNodeIdentity is an exact native node ID.
func graphNodeIdentity(id any) (string, error) {
	text, ok := id.(string)
	if !ok || text == "" || len(text) > 256 || invalidIdentityText(text) {
		return "", protocol.PlainError("Trusted GraphQL response has no exact native node identity")
	}
	return text, nil
}

// executeGraphQLAdapter performs a github_graphql adapter effect.
func (x *claimExecution) executeGraphQLAdapter(ctx context.Context, effect claimEffectRequest, staged bool) (object, error) {
	adapter, fields, preview, err := x.openAdapter(ctx, effect, "GraphQL", validateGraphQLAdapter, staged)
	if preview != nil || err != nil {
		return preview, err
	}
	config, _ := adapter["graphql"].(object)
	target, _ := adapter["target-repo"].(string)
	previous := x.targetRepository
	x.targetRepository = target
	defer func() { x.targetRepository = previous }()
	input, _ := jsonClone(fields).(object)
	switch config["repository-input"] {
	case "repositoryId":
		owner, name := splitRepository(target)
		response, err := x.graphCall(ctx, adapterRepositoryQuery, object{"owner": owner, "name": name})
		if err != nil {
			return nil, err
		}
		data, _ := response.(object)
		repository, _ := data["repository"].(object)
		if repository["nameWithOwner"] != target {
			return nil, protocol.PlainError("Trusted GraphQL repository identity mismatch")
		}
		if input["repositoryId"], err = graphNodeIdentity(repository["id"]); err != nil {
			return nil, err
		}
	case "repositoryNameWithOwner":
		input["repositoryNameWithOwner"] = target
	}
	repositoryField, _ := config["repository-field"].(string)
	selection, err := graphSelection([]string{repositoryField})
	if err != nil {
		return nil, err
	}
	mutation, _ := config["mutation"].(string)
	responseField, _ := config["response-field"].(string)
	inputType, _ := config["input-type"].(string)
	query := "mutation ClaimAdapterEffect($input:" + inputType + "!) { " + mutation + "(input:$input) { " + responseField + " { " + selection + " } } }"
	response, err := x.graphCall(ctx, query, object{"input": input})
	if err != nil {
		return nil, err
	}
	data, _ := response.(object)
	result, _ := data[mutation].(object)
	node, _ := result[responseField].(object)
	id, err := graphNodeIdentity(node["id"])
	if err != nil {
		return nil, err
	}
	if node["__typename"] != config["resource-type"] {
		return nil, protocol.PlainError("GraphQL mutation returned a foreign native resource")
	}
	observed := any(node)
	for component := range strings.SplitSeq(repositoryField, ".") {
		record, ok := observed.(object)
		if !ok || !protocol.Has(record, component) {
			return nil, protocol.PlainError("GraphQL mutation response is missing a declared field")
		}
		observed = record[component]
	}
	if observed != target {
		return nil, protocol.PlainError("GraphQL mutation returned a foreign native resource")
	}
	return object{"success": true, "repo": target, "id": id}, nil
}
