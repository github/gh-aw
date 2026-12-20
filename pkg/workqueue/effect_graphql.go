//go:build !js && !wasm

package workqueue

import (
	"context"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/sliceutil"
)

// effectNodeQuery resolves the native targets of GraphQL mutation node IDs.
const effectNodeQuery = `query WorkQueueEffectTargets($ids: [ID!]!) {
  nodes(ids: $ids) {
    __typename
    id
    ... on Repository { nameWithOwner databaseId }
    ... on Ref { name prefix repository { nameWithOwner databaseId } }
    ... on Issue { databaseId number repository { nameWithOwner databaseId } }
    ... on PullRequest { databaseId number repository { nameWithOwner databaseId } }
    ... on Discussion { number repository { nameWithOwner databaseId } }
    ... on DiscussionCategory { repository { nameWithOwner databaseId } }
    ... on Label { repository { nameWithOwner databaseId } }
    ... on IssueComment { databaseId issue { __typename databaseId number repository { nameWithOwner databaseId } } }
    ... on PullRequestReview { pullRequest { __typename databaseId number repository { nameWithOwner databaseId } } }
    ... on PullRequestReviewComment { databaseId pullRequest { __typename databaseId number repository { nameWithOwner databaseId } } }
    ... on DiscussionComment { discussion { number repository { nameWithOwner databaseId } } }
  }
}`

var (
	graphStringToken  = regexp.MustCompile(`^"(?:[^"\\\r\n]|\\.)*"`)
	graphNameToken    = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*`)
	graphNumberToken  = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?`)
	graphNodeIDKey    = regexp.MustCompile(`(?:^id$|Id$|Ids$|_id$|_ids$)`)
	clientMutationKey = regexp.MustCompile(`(?i)^(?:clientMutationId|client_mutation_id)$`)
)

// graphMutationRoot is one root field of a mutation with its resolved arguments.
type graphMutationRoot struct {
	Field string `json:"field"`
	Args  object `json:"args"`
}

// graphTokens tokenizes a GraphQL document: comments and insignificant
// commas are dropped; strings (block strings included) are single tokens.
func graphTokens(query string) ([]string, error) {
	tokens := []string{}
	for offset := 0; offset < len(query); {
		rest := query[offset:]
		r, size := utf8.DecodeRuneInString(rest)
		if protocol.IsSpace(r) || r == ',' {
			offset += size
			continue
		}
		if r == '#' {
			// A comment ends at any GraphQL line terminator: LF, CR or CRLF.
			end := strings.IndexAny(rest, "\r\n")
			if end < 0 {
				offset = len(query)
			} else {
				offset += end + 1
			}
			continue
		}
		var token string
		switch {
		case strings.HasPrefix(rest, `"""`):
			token = graphBlockString(rest)
		case r == '"':
			token = graphStringToken.FindString(rest)
		case strings.HasPrefix(rest, "..."):
			token = "..."
		case strings.ContainsRune("!$&():=@[]{|}", r):
			token = string(r)
		case r == '-' || r >= '0' && r <= '9':
			token = graphNumberToken.FindString(rest)
		default:
			token = graphNameToken.FindString(rest)
		}
		if token == "" {
			return nil, protocol.PlainError("Unsupported Claim GraphQL operation syntax")
		}
		tokens = append(tokens, token)
		offset += len(token)
		if len(tokens) > 32768 {
			return nil, protocol.PlainError("Claim GraphQL operation size exceeded")
		}
	}
	return tokens, nil
}

// graphBlockString is the block string token at the start of rest, or "" when
// it is unterminated; \""" escapes a delimiter inside it.
func graphBlockString(rest string) string {
	for offset := 3; offset < len(rest); offset++ {
		switch {
		case strings.HasPrefix(rest[offset:], `\"""`):
			offset += 3
		case strings.HasPrefix(rest[offset:], `"""`):
			return rest[:offset+3]
		}
	}
	return ""
}

// mutationArguments resolves the arguments each root field of a mutation actually
// consumes; node and repository arguments must be variable-bound.
func mutationArguments(query string, variables object) ([]graphMutationRoot, error) {
	tokens, err := graphTokens(query)
	if err != nil {
		return nil, err
	}
	// A gated mutation is plain fields and arguments: no fragments, directives or block strings.
	for _, token := range tokens {
		if strings.HasPrefix(token, `"""`) || slices.Contains([]string{"...", "@", "&", "|"}, token) {
			return nil, protocol.PlainError("Unsupported Claim GraphQL operation syntax")
		}
	}
	cursor := 0
	at := func() string {
		if cursor < len(tokens) {
			return tokens[cursor]
		}
		return ""
	}
	next := func() (string, bool) {
		cursor++
		if cursor-1 < len(tokens) {
			return tokens[cursor-1], true
		}
		return "", false
	}
	expect := func(token string) error {
		if actual, ok := next(); !ok || actual != token {
			return protocol.PlainError("Malformed Claim GraphQL operation")
		}
		return nil
	}
	name := func() (string, error) {
		token, _ := next()
		if !graphNameToken.MatchString(token) || graphNameToken.FindString(token) != token {
			return "", protocol.PlainError("Malformed Claim GraphQL field")
		}
		return token, nil
	}
	boundCheck := func(key string, variableBound bool) error {
		if graphNodeIDKey.MatchString(key) && !variableBound {
			return protocol.PlainError("Claim GraphQL effects require variable-bound node targets")
		}
		if key == "repositoryNameWithOwner" && !variableBound {
			return protocol.PlainError("Claim GraphQL effects require variable-bound repositories")
		}
		return nil
	}
	var value func(depth int) (any, error)
	value = func(depth int) (any, error) {
		if depth > 16 {
			return nil, protocol.PlainError("Claim GraphQL argument depth exceeded")
		}
		switch at() {
		case "$":
			cursor++
			variable, err := name()
			if err != nil {
				return nil, err
			}
			resolved, ok := variables[variable]
			if !ok {
				return nil, protocol.PlainError("Missing Claim GraphQL variable")
			}
			return resolved, nil
		case "{":
			cursor++
			result := object{}
			for at() != "}" {
				key, err := name()
				if err != nil {
					return nil, err
				}
				if err := expect(":"); err != nil {
					return nil, err
				}
				variableBound := at() == "$"
				if protocol.Has(result, key) {
					return nil, protocol.PlainError("Duplicate Claim GraphQL argument")
				}
				if result[key], err = value(depth + 1); err != nil {
					return nil, err
				}
				if err := boundCheck(key, variableBound); err != nil {
					return nil, err
				}
			}
			return result, expect("}")
		case "[":
			cursor++
			result := []any{}
			for at() != "]" {
				if cursor >= len(tokens) {
					return nil, protocol.PlainError("Malformed Claim GraphQL value")
				}
				item, err := value(depth + 1)
				if err != nil {
					return nil, err
				}
				result = append(result, item)
			}
			return result, expect("]")
		}
		token, ok := next()
		if !ok || strings.ContainsRune("{}():!$=[]", rune(token[0])) {
			return nil, protocol.PlainError("Malformed Claim GraphQL value")
		}
		if strings.HasPrefix(token, `"`) {
			return protocol.DecodeStrict([]byte(token))
		}
		switch token {
		case "null":
			return nil, nil
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return token, nil
	}
	argumentsFor := func() (object, error) {
		result := object{}
		if at() != "(" {
			return result, nil
		}
		cursor++
		for at() != ")" {
			key, err := name()
			if err != nil {
				return nil, err
			}
			if err := expect(":"); err != nil {
				return nil, err
			}
			variableBound := at() == "$"
			if protocol.Has(result, key) {
				return nil, protocol.PlainError("Duplicate Claim GraphQL argument")
			}
			if result[key], err = value(0); err != nil {
				return nil, err
			}
			if err := boundCheck(key, variableBound); err != nil {
				return nil, err
			}
		}
		return result, expect(")")
	}
	if err := expect("mutation"); err != nil {
		return nil, err
	}
	if at() != "{" && at() != "(" {
		if _, err := name(); err != nil {
			return nil, err
		}
	}
	if at() == "(" {
		depth := 0
		for {
			token, ok := next()
			if !ok {
				return nil, protocol.PlainError("Malformed Claim GraphQL variable definitions")
			}
			if token == "(" {
				depth++
			}
			if token == ")" {
				depth--
			}
			if depth == 0 {
				break
			}
		}
	}
	roots := []graphMutationRoot{}
	var selection func(depth int) error
	selection = func(depth int) error {
		if depth > 32 {
			return protocol.PlainError("Claim GraphQL selection depth exceeded")
		}
		if err := expect("{"); err != nil {
			return err
		}
		for at() != "}" {
			if cursor >= len(tokens) {
				return protocol.PlainError("Malformed Claim GraphQL field")
			}
			field, err := name()
			if err != nil {
				return err
			}
			if at() == ":" {
				cursor++
				if field, err = name(); err != nil {
					return err
				}
			}
			args, err := argumentsFor()
			if err != nil {
				return err
			}
			if depth == 0 {
				roots = append(roots, graphMutationRoot{Field: field, Args: args})
			}
			if at() == "{" {
				if err := selection(depth + 1); err != nil {
					return err
				}
			}
		}
		return expect("}")
	}
	if err := selection(0); err != nil {
		return nil, err
	}
	if cursor != len(tokens) || len(roots) == 0 {
		return nil, protocol.PlainError("Claim GraphQL effects require one explicit mutation operation")
	}
	return roots, nil
}

// collectNodeIDs gathers the node IDs a mutation's arguments name.
func collectNodeIDs(value any, ids *[]string, depth int) error {
	if depth > 16 {
		return protocol.PlainError("Claim effect target depth exceeded")
	}
	var entries []struct {
		key    string
		nested any
	}
	switch value := value.(type) {
	case object:
		for _, key := range sliceutil.SortedKeys(value) {
			entries = append(entries, struct {
				key    string
				nested any
			}{key, value[key]})
		}
	case []any:
		for index, nested := range value {
			entries = append(entries, struct {
				key    string
				nested any
			}{strconv.Itoa(index), nested})
		}
	default:
		return nil
	}
	for _, entry := range entries {
		if clientMutationKey.MatchString(entry.key) {
			continue
		}
		if graphNodeIDKey.MatchString(entry.key) {
			values := []any{entry.nested}
			if list, ok := entry.nested.([]any); ok {
				values = list
			}
			for _, id := range values {
				text, ok := id.(string)
				if !ok || text == "" || len(text) > 256 {
					return protocol.PlainError("Claim effect node target is invalid")
				}
				if !slices.Contains(*ids, text) {
					*ids = append(*ids, text)
				}
			}
		} else if isJSONContainer(entry.nested) {
			if err := collectNodeIDs(entry.nested, ids, depth+1); err != nil {
				return err
			}
		}
		if len(*ids) > 128 {
			return protocol.PlainError("Claim effect target count exceeded")
		}
	}
	return nil
}

func isJSONContainer(value any) bool {
	switch value.(type) {
	case object, []any:
		return true
	}
	return false
}

// requestObject is the effect client's requestObject: undefined is {}, a
// non-object fails.
func requestObject(value any, present bool) (object, error) {
	if !present {
		return object{}, nil
	}
	record, ok := value.(object)
	if !ok {
		return nil, protocol.PlainError("Claim transport requires resolved object parameters")
	}
	return record, nil
}

// graphCommitTargets returns the refs and paths a root mutation writes.
func graphCommitTargets(field string, input object) ([]string, []string, error) {
	refs, paths := []string{}, []string{}
	if field == "createCommitOnBranch" {
		branch, ok := input["branch"].(object)
		if !ok {
			return nil, nil, protocol.PlainError("Claim GraphQL commit has no resolved branch")
		}
		if _, ok := branch["repositoryNameWithOwner"]; ok {
			name, _ := branch["branchName"].(string)
			if name == "" {
				return nil, nil, protocol.PlainError("Claim GraphQL commit has no resolved branch name")
			}
			refs = append(refs, "refs/heads/"+name)
		} else if id, _ := branch["id"].(string); id == "" {
			return nil, nil, protocol.PlainError("Claim GraphQL commit has no resolved branch target")
		}
		if changes, ok := input["fileChanges"]; ok {
			record, ok := changes.(object)
			if !ok {
				return nil, nil, protocol.PlainError("Claim GraphQL commit has no resolved file changes")
			}
			for _, key := range []string{"additions", "deletions"} {
				list, present := record[key]
				if !present {
					continue
				}
				items, ok := list.([]any)
				if !ok || len(items) > 4096 {
					return nil, nil, protocol.PlainError("Claim GraphQL commit requires bounded file changes")
				}
				for _, item := range items {
					change, _ := item.(object)
					path, _ := change["path"].(string)
					if path == "" {
						return nil, nil, protocol.PlainError("Claim GraphQL commit has an unresolved file path")
					}
					paths = append(paths, path)
				}
			}
			if len(paths) > 4096 {
				return nil, nil, protocol.PlainError("Claim GraphQL commit path count exceeded")
			}
		}
	}
	if field == "createRef" || field == "updateRefs" {
		updates, ok := []any{input}, true
		if field == "updateRefs" {
			updates, ok = input["refUpdates"].([]any)
		}
		if !ok || len(updates) == 0 || len(updates) > 128 {
			return nil, nil, protocol.PlainError("Claim GraphQL ref requires bounded native names")
		}
		for _, item := range updates {
			update, _ := item.(object)
			name, _ := update["name"].(string)
			if !strings.HasPrefix(name, "refs/") || len(name) <= 5 {
				return nil, nil, protocol.PlainError("Claim GraphQL ref has no resolved native name")
			}
			refs = append(refs, name)
		}
	}
	return refs, paths, nil
}

// gateGraphMutation authorizes every repository, node, ref and path a mutation
// writes; it returns the repositories touched and the authorized targets.
func (x *claimExecution) gateGraphMutation(ctx context.Context, query string, variables object) ([]string, []object, error) {
	roots, err := mutationArguments(query, variables)
	if err != nil {
		return nil, nil, err
	}
	repositories, targets := []string{}, []object{}
	addRepository := func(repository string) {
		if !slices.Contains(repositories, repository) {
			repositories = append(repositories, repository)
		}
	}
	for _, root := range roots {
		input, _ := root.Args["input"].(object)
		if input == nil {
			input = object{}
		}
		refs, paths, err := graphCommitTargets(root.Field, input)
		if err != nil {
			return nil, nil, err
		}
		authorizeTarget := func(repository string, number any, target object) error {
			candidates := []any{}
			for _, ref := range refs {
				candidates = append(candidates, ref)
			}
			if len(candidates) == 0 {
				candidates = append(candidates, target["ref"])
			}
			for _, ref := range candidates {
				if existing, ok := target["ref"]; ok && ref != existing {
					return protocol.PlainError("Claim GraphQL ref conflicts with its native node target")
				}
				pathCandidates := []any{nil}
				if len(paths) > 0 {
					pathCandidates = pathCandidates[:0]
					for _, path := range paths {
						pathCandidates = append(pathCandidates, path)
					}
				}
				for _, path := range pathCandidates {
					scoped := object{}
					maps.Copy(scoped, target)
					if ref != nil {
						scoped["ref"] = ref
					}
					if path != nil {
						scoped["path"] = path
					}
					authorized, err := x.authorizeTarget(ctx, repository, number, scoped)
					if err != nil {
						return err
					}
					targets = append(targets, authorized)
				}
			}
			return nil
		}
		ids := []string{}
		if err := collectNodeIDs(root.Args, &ids, 0); err != nil {
			return nil, nil, err
		}
		named := 0
		var namedRepositories func(value any, depth int) error
		namedRepositories = func(value any, depth int) error {
			if depth > 16 {
				return protocol.PlainError("Claim effect target depth exceeded")
			}
			var keys []string
			var get func(string) any
			switch value := value.(type) {
			case object:
				keys, get = sliceutil.SortedKeys(value), func(key string) any { return value[key] }
			case []any:
				for index := range value {
					keys = append(keys, strconv.Itoa(index))
				}
				get = func(key string) any {
					index := 0
					for _, c := range key {
						index = index*10 + int(c-'0')
					}
					return value[index]
				}
			default:
				return nil
			}
			for _, key := range keys {
				nested := get(key)
				if key == "repositoryNameWithOwner" {
					repository, ok := nested.(string)
					if !ok {
						return protocol.PlainError("Claim GraphQL repository target is invalid")
					}
					target, err := resolveRepositoryTarget(ctx, x.rt.Env, x.client, object{"repository": repository})
					if err != nil {
						return err
					}
					if err := authorizeTarget(repository, nil, target); err != nil {
						return err
					}
					addRepository(repository)
					named++
				} else if isJSONContainer(nested) {
					if err := namedRepositories(nested, depth+1); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := namedRepositories(root.Args, 0); err != nil {
			return nil, nil, err
		}
		if len(ids) == 0 {
			if named > 0 {
				continue
			}
			return nil, nil, protocol.PlainError("Claim GraphQL effect has no resolved node targets")
		}
		trusted, err := envAPITrusted(x.rt.Env)
		if err != nil {
			return nil, nil, err
		}
		host := ""
		if trusted {
			if host, err = envServerHost(x.rt.Env); err != nil {
				return nil, nil, err
			}
		}
		idValues := make([]any, len(ids))
		for index, id := range ids {
			idValues[index] = id
		}
		var response any
		if err := graphQL(ctx, x.client, effectNodeQuery, map[string]any{"ids": idValues}, &response); err != nil {
			return nil, nil, err
		}
		data, err := requestObject(response, true)
		if err != nil {
			return nil, nil, err
		}
		nodes, ok := data["nodes"].([]any)
		if !ok || len(nodes) != len(ids) {
			return nil, nil, protocol.PlainError("Claim GraphQL effect targets could not be independently resolved")
		}
		for index, value := range nodes {
			node, err := requestObject(value, true)
			if err != nil {
				return nil, nil, err
			}
			if node["id"] != ids[index] {
				return nil, nil, protocol.PlainError("Claim GraphQL effect node identity mismatch")
			}
			resourceValue := any(node)
			for _, key := range []string{"issue", "pullRequest", "discussion"} {
				if nested, ok := node[key].(object); ok {
					resourceValue = nested
					break
				}
			}
			resource, err := requestObject(resourceValue, true)
			if err != nil {
				return nil, nil, err
			}
			repositoryValue, present := resource["repository"]
			nativeRepository, err := requestObject(repositoryValue, present)
			if err != nil {
				return nil, nil, err
			}
			repository, _ := nativeRepository["nameWithOwner"].(string)
			if repository == "" {
				repository = ""
				if node["__typename"] == "Repository" {
					repository, _ = node["nameWithOwner"].(string)
				}
			}
			if repository == "" {
				return nil, nil, protocol.PlainError("Unsupported Claim GraphQL effect resource")
			}
			target := object{}
			if typename, _ := resource["__typename"].(string); typename == "Issue" {
				target["kind"] = "issue"
			} else if typename == "PullRequest" {
				target["kind"] = "pull_request"
			}
			if databaseID, ok := resource["databaseId"]; ok && node["__typename"] != "Repository" {
				if target["resource_id"], err = nativeDecimalIdentity(databaseID); err != nil {
					return nil, nil, err
				}
			}
			if node["__typename"] == "Repository" {
				if target["repository_id"], err = nativeDecimalIdentity(node["databaseId"]); err != nil {
					return nil, nil, err
				}
			} else if databaseID, ok := nativeRepository["databaseId"]; ok {
				if target["repository_id"], err = nativeDecimalIdentity(databaseID); err != nil {
					return nil, nil, err
				}
			}
			if typename, _ := node["__typename"].(string); (typename == "IssueComment" || typename == "PullRequestReviewComment") && protocol.Has(node, "databaseId") {
				if target["comment_id"], err = nativeDecimalIdentity(node["databaseId"]); err != nil {
					return nil, nil, err
				}
			}
			if host != "" {
				target["host"] = host
			}
			if node["__typename"] == "Ref" {
				name, _ := node["name"].(string)
				prefix, _ := node["prefix"].(string)
				if name == "" || !strings.HasPrefix(prefix, "refs/") || !strings.HasSuffix(prefix, "/") {
					return nil, nil, protocol.PlainError("Claim GraphQL Ref has no resolved native name")
				}
				target["ref"] = prefix + name
			}
			var number any
			if value, ok := resource["number"]; ok {
				if number, err = nativeDecimalIdentity(value); err != nil {
					return nil, nil, err
				}
			}
			if err := authorizeTarget(repository, number, target); err != nil {
				return nil, nil, err
			}
			addRepository(repository)
		}
	}
	return repositories, targets, nil
}

// isGraphMutation reports whether a GraphQL document defines a mutation. It
// reads the document's top-level definitions from its tokens, so keywords in
// strings, comments or selections never decide; a document whose definitions
// cannot be read is an error, never a read.
func isGraphMutation(query string) (bool, error) {
	tokens, err := graphTokens(query)
	if err != nil {
		return false, err
	}
	malformed := protocol.PlainError("Malformed Claim GraphQL document")
	mutation, operations := false, 0
	for index := 0; index < len(tokens); {
		kind := "query"
		if tokens[index] != "{" {
			kind = tokens[index]
			if !slices.Contains([]string{"query", "mutation", "subscription", "fragment"}, kind) {
				return false, malformed
			}
			// The definition header (name, variables, type condition, directives)
			// runs to its selection set; braces in variable defaults are values.
			parentheses := 0
			for index < len(tokens) && (tokens[index] != "{" || parentheses > 0) {
				switch tokens[index] {
				case "(":
					parentheses++
				case ")":
					parentheses--
				}
				index++
			}
			if index == len(tokens) {
				return false, malformed
			}
		}
		depth := 0
		for ; index < len(tokens); index++ {
			if tokens[index] == "{" {
				depth++
			} else if tokens[index] == "}" {
				if depth--; depth == 0 {
					index++
					break
				}
			}
		}
		if depth != 0 {
			return false, malformed
		}
		mutation = mutation || kind == "mutation"
		if kind != "fragment" {
			operations++
		}
	}
	if operations == 0 {
		return false, malformed
	}
	return mutation, nil
}

// graphEffectIdentity is the receipt ID of a GraphQL effect.
func graphEffectIdentity(query string, variables, response any) (string, error) {
	data, err := protocol.CanonicalValue(map[string]any{"query": query, "variables": variables, "response": response})
	if err != nil {
		return "", err
	}
	return protocol.HashBytes(data), nil
}

// graphCall gates and performs one GraphQL operation of the Claim's effect client.
func (x *claimExecution) graphCall(ctx context.Context, query string, variables object) (any, error) {
	mutation, err := isGraphMutation(query)
	if err != nil {
		return nil, err
	}
	if !mutation {
		var response any
		err := graphQL(ctx, x.client, query, variables, &response)
		return response, err
	}
	repositories, _, err := x.gateGraphMutation(ctx, query, variables)
	if err != nil {
		return nil, err
	}
	var repository any
	if len(repositories) == 1 {
		repository = repositories[0]
	}
	claimsLog.Printf("effect.mutate.start graphql=true repositories=%d", len(repositories))
	fields := object{"repository": repository, "number": nil, "kind": "graphql", "outcome": "unknown"}
	commit := commitOnBranchMutation(query, variables)
	if commit != nil {
		commit.apply(fields)
	}
	attempt := x.record(fields)
	var response any
	if err := graphQL(ctx, x.client, query, variables, &response); err != nil {
		claimsLog.Printf("effect.mutate.failed status=%d", httpStatus(err))
		return nil, err
	}
	id, err := graphEffectIdentity(query, variables, response)
	if err != nil {
		return nil, err
	}
	attempt.fields["id"] = id
	attempt.fields["outcome"] = "succeeded"
	if commit != nil {
		data, _ := response.(object)
		result, _ := data["createCommitOnBranch"].(object)
		inner, _ := result["commit"].(object)
		if oid, ok := inner["oid"].(string); ok {
			attempt.fields["commit"] = oid
		}
	}
	return response, nil
}

// commitOnBranch is the branch and expected head of a single createCommitOnBranch
// mutation. Its receipt carries them so that a lost acknowledgment, verified by
// read-only evidence, completes exactly this attempt.
type commitOnBranch struct {
	branchName, expectedHeadOID any
}

// commitOnBranchMutation is the createCommitOnBranch target of a single-root
// mutation, or nil for any other operation.
func commitOnBranchMutation(query string, variables object) *commitOnBranch {
	roots, err := mutationArguments(query, variables)
	if err != nil || len(roots) != 1 || roots[0].Field != "createCommitOnBranch" {
		return nil
	}
	input, _ := roots[0].Args["input"].(object)
	branch, _ := input["branch"].(object)
	return &commitOnBranch{branchName: branch["branchName"], expectedHeadOID: input["expectedHeadOid"]}
}

// apply adds the receipt fields to an effect record; absent members stay absent.
func (c *commitOnBranch) apply(fields object) {
	fields["operation"] = "createCommitOnBranch"
	if c.branchName != nil {
		fields["branch_name"] = c.branchName
	}
	if c.expectedHeadOID != nil {
		fields["expected_head_oid"] = c.expectedHeadOID
	}
}
