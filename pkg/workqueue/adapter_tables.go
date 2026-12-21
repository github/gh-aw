package workqueue

import (
	"regexp"
	"slices"
	"strings"
)

// Claim adapter tables and patterns, shared with workflow compilation. They are
// generated from specs/work-queue/runtime.tsp (runtime_schema_generated.go).
var (
	// AdapterEffects are the effect types a Claim adapter may declare.
	AdapterEffects = runtimeEnums["AdapterEffect"]
	// AdapterWritePermissions are the native write permissions of REST and GraphQL adapters.
	AdapterWritePermissions = runtimeEnums["AdapterWritePermission"]
	// AdapterFieldPattern is a mapped message or effect field name.
	AdapterFieldPattern = regexp.MustCompile(runtimePatternAdapterField)
	// RESTAdapterMethods are the mutation methods of a github_rest adapter.
	RESTAdapterMethods = runtimeEnums["RESTAdapterMethod"]
	// RESTReservedFields are the names a github_rest adapter cannot declare.
	RESTReservedFields = runtimeEnums["RESTReservedField"]
	// RESTRoutePattern is a fixed repository-relative REST route.
	RESTRoutePattern = regexp.MustCompile(runtimePatternRestRoute)
	// RouteTemplateField is one {selector} of a REST route.
	RouteTemplateField = regexp.MustCompile(runtimePatternRouteTemplateField)
	// GraphQLReservedFields are the names a github_graphql adapter cannot declare.
	GraphQLReservedFields = runtimeEnums["GraphQLReservedField"]
	// GraphQLRepositoryInputs are the repository bindings of a github_graphql adapter.
	GraphQLRepositoryInputs = runtimeEnums["GraphQLRepositoryInput"]
	// GraphQLNamePattern is a GraphQL operation, type or field name.
	GraphQLNamePattern = regexp.MustCompile(runtimePatternGraphQLName)
	// GraphQLPathPattern is a dotted path of at most eight GraphQL field names.
	GraphQLPathPattern = regexp.MustCompile(runtimePatternGraphQLPath)
	// GitRevisionPattern is an immutable SHA-1 or SHA-256 git revision.
	GitRevisionPattern = regexp.MustCompile(runtimePatternGitRevision)
	// GitBranchPattern is a git_tree branch namespace.
	GitBranchPattern = regexp.MustCompile(runtimePatternGitBranch)

	resourceNumberFields  = runtimeEnums["ResourceNumberField"]
	builtinAdapterEffects = builtinEffectFields()
)

// builtinEffectFields maps each built-in adapter effect type (create_issue, …)
// to the optional members of its runtime record (CreateIssueEffect, …).
func builtinEffectFields() map[string][]string {
	fields := map[string][]string{}
	for _, kind := range AdapterEffects {
		var name strings.Builder
		for part := range strings.SplitSeq(kind, "_") {
			name.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
		if record, ok := runtimeRecords[name.String()+"Effect"]; ok {
			fields[kind] = record.Optional
		}
	}
	return fields
}

// BuiltinAdapterFields are the effect fields a built-in adapter type may set; nil
// for the native adapters.
func BuiltinAdapterFields(kind string) []string {
	fields, ok := builtinAdapterEffects[kind]
	if !ok {
		return nil
	}
	if kind == "create_issue" {
		return fields
	}
	return append(slices.Clone(fields), resourceNumberFields...)
}
