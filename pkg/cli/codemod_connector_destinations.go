package cli

import (
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/codemod"
)

var (
	connectorSecretName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	linearLowercaseUUID   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	jiraProjectKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	jiraIssueKeyPattern   = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-[1-9][0-9]*$`)
	legacyLinearOptions   = map[string][]string{
		"linear-create-issue": {"team-id", "project-id"},
		"linear-add-comment":  {"target"},
		"linear-update-issue": {"target", "title", "body"},
	}
)

// connectorMigrationProblem is one destination that gh aw fix cannot bind without operator review.
type connectorMigrationProblem struct {
	input   string
	detail  string
	example string
}

// connectorMigrationPlan holds bindings derived only from exact authored literals or reviewed grants.
type connectorMigrationPlan struct {
	inputs        map[string]any
	removals      [][]string
	renames       map[string]string
	transferToken bool
	problems      []connectorMigrationProblem
	placeholders  []string
}

func newConnectorMigrationPlan() *connectorMigrationPlan {
	return &connectorMigrationPlan{inputs: map[string]any{}, renames: map[string]string{}}
}

func (p *connectorMigrationPlan) block(input, example, format string, args ...any) {
	p.problems = append(p.problems, connectorMigrationProblem{input: input, detail: fmt.Sprintf(format, args...), example: example})
}

// grant binds a single-item allowlist from an exact legacy literal, or accepts an existing reviewed grant.
// It returns false when neither source establishes the destination.
func (p *connectorMigrationPlan) grant(inputs map[string]any, key, literal string, source string) bool {
	if value, exists := inputs[key]; exists && !isConnectorInputPlaceholder(value) {
		if !hasConnectorGrant(inputs, key) || len(invalidListItems(value, linearLowercaseUUID)) > 0 {
			p.block(key, "", "the existing %s grant must contain only lowercase UUIDs; review and correct it", key)
			return true
		}
	}
	if literal != "" {
		want := []any{literal}
		if pending, exists := p.inputs[key]; exists && !reflect.DeepEqual(pending, want) {
			p.block(key, "", "%s %q and another legacy destination require different %s grants; the connector shares one %s allowlist across operations, so bind %s manually after review", source, literal, key, key, key)
			return true
		}
		if !hasConnectorGrant(inputs, key) {
			p.inputs[key] = want
			return true
		}
		if !reflect.DeepEqual(normalizeConnectorList(inputs[key]), want) {
			p.block(key, "", "the existing %s grant %v differs from legacy %s %q; reconcile them so the grant matches the reviewed destination, then remove the legacy option", key, inputs[key], source, literal)
		}
		return true
	}
	return hasConnectorGrant(inputs, key)
}

func connectorImportInputs(entry any) map[string]any {
	mapping, ok := entry.(map[string]any)
	if !ok {
		return nil
	}
	for _, field := range []string{"with", "inputs"} {
		if inputs, ok := mapping[field].(map[string]any); ok {
			return inputs
		}
	}
	return nil
}

func isConnectorInputPlaceholder(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	}
	return false
}

func normalizeConnectorList(value any) []any {
	list, _ := value.([]any)
	return list
}

func hasConnectorGrant(inputs map[string]any, key string) bool {
	list, ok := inputs[key].([]any)
	if !ok || len(list) == 0 {
		return false
	}
	for _, item := range list {
		if text, ok := item.(string); !ok || strings.TrimSpace(text) == "" {
			return false
		}
	}
	return true
}

func connectorPlaceholders(inputs map[string]any, keys ...string) []string {
	var found []string
	for _, key := range keys {
		if value, exists := inputs[key]; exists && isConnectorInputPlaceholder(value) {
			found = append(found, key)
		}
	}
	return found
}

// legacyEnvValue returns an authored safe-outputs.env or top-level env value and its frontmatter path.
func legacyEnvValue(f *codemod.Frontmatter, name string) (any, string, bool) {
	for _, path := range [][]string{{"safe-outputs", "env", name}, {"env", name}} {
		if value, found := f.Lookup(path...); found {
			return value, strings.Join(path, "."), true
		}
	}
	return nil, "", false
}

// authoredLiteral returns a trimmed string only when it is not a GitHub Actions expression.
func authoredLiteral(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)
	if text == "" || strings.Contains(text, "${{") {
		return "", false
	}
	return text, true
}

func describeLegacyValue(value any) string {
	if text, ok := value.(string); ok {
		return fmt.Sprintf("%q", text)
	}
	return fmt.Sprintf("%v", value)
}

func isConnectorSiteOrigin(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && strings.HasPrefix(value, "https://") && parsed.Hostname() != "" && parsed.User == nil &&
		!strings.ContainsAny(parsed.Host, "*\\") &&
		!strings.ContainsAny(value, "?#") && (parsed.Path == "" || parsed.Path == "/")
}

func planJiraMigration(f *codemod.Frontmatter, imported bool, inputs map[string]any, selected []string) (*connectorMigrationPlan, bool) {
	plan := newConnectorMigrationPlan()
	plan.placeholders = connectorPlaceholders(inputs, "site", "issue-types", "projects", "issues")
	if imported && len(plan.placeholders) == 0 {
		return plan, false
	}

	planJiraSite(f, plan, inputs)
	creates := slices.Contains(selected, "jira-create-issue")
	if creates {
		if !hasConnectorGrant(inputs, "projects") {
			detail := "legacy jira-create-issue let the agent choose any project key; the connector creates issues only in exact approved project keys"
			if value, path, found := legacyEnvValue(f, "JIRA_PROJECT_KEY"); found {
				detail += fmt.Sprintf(". Legacy %s (%s) was only prompt context, not an enforced destination, so it is not copied automatically", path, describeLegacyValue(value))
			}
			plan.block("projects", "[<APPROVED_PROJECT_KEY>]", "%s", detail)
		} else if invalid := invalidListItems(inputs["projects"], jiraProjectKeyPattern); len(invalid) > 0 {
			plan.block("projects", "", "%v are not exact Jira project keys (uppercase, for example APP)", invalid)
		}
		if !hasConnectorGrant(inputs, "issue-types") {
			plan.block("issue-types", "[<Approved issue type name>]", "legacy jira-create-issue let the agent choose any issue type; bind the exact approved type names (the connector's Task specimen default is not applied)")
		} else if slices.ContainsFunc(normalizeConnectorList(inputs["issue-types"]), func(item any) bool {
			_, ok := authoredLiteral(item)
			return !ok
		}) {
			plan.block("issue-types", "[<Approved issue type name>]", "issue-types must contain exact literal names, not runtime expressions")
		}
	}
	existingWrites := slices.ContainsFunc(selected, func(output string) bool { return output != "jira-create-issue" })
	if existingWrites && !hasConnectorGrant(inputs, "issues") {
		plan.block("issues", "[<APPROVED-ISSUE-KEY>]", "legacy %s could target any issue the token can reach; the connector writes only to exact approved issue keys", strings.Join(selected, ", "))
	} else if existingWrites && len(invalidListItems(inputs["issues"], jiraIssueKeyPattern)) > 0 {
		invalid := invalidListItems(inputs["issues"], jiraIssueKeyPattern)
		plan.block("issues", "", "%v are not exact Jira issue keys (for example APP-123)", invalid)
	}

	if secret, ok := inputs["rest-writer-secret"].(string); !ok || !connectorSecretName.MatchString(strings.TrimSpace(secret)) {
		plan.block("rest-writer-secret", "<SECRET_NAME>", "legacy credentials are separate values; the REST writer needs one Actions secret containing base64(account-email:api-token) without the Basic prefix. Create it, then bind its name explicitly (even JIRA_REST_BASIC_AUTH) to confirm it")
	}
	return plan, true
}

func planJiraSite(f *codemod.Frontmatter, plan *connectorMigrationPlan, inputs map[string]any) {
	if site, ok := inputs["site"].(string); ok && strings.TrimSpace(site) != "" {
		if !isConnectorSiteOrigin(strings.TrimSpace(site)) {
			plan.block("site", "", "the existing site is not an exact HTTPS origin without credentials, path, query or fragment")
		} else if value, _, found := legacyEnvValue(f, "JIRA_BASE_URL"); found {
			if literal, ok := authoredLiteral(value); ok && isConnectorSiteOrigin(literal) && !strings.EqualFold(strings.TrimSuffix(site, "/"), strings.TrimSuffix(literal, "/")) {
				plan.block("site", "", "the existing site differs from legacy JIRA_BASE_URL; reconcile the approved Jira origins before migration")
			}
		}
		return
	}
	const example = "https://<your-site>.atlassian.net"
	value, path, found := legacyEnvValue(f, "JIRA_BASE_URL")
	if !found {
		plan.block("site", example, "no legacy JIRA_BASE_URL literal was authored; bind the exact approved Jira Cloud HTTPS origin. gh aw fix never substitutes the connector's example.atlassian.net specimen")
		return
	}
	literal, isLiteral := authoredLiteral(value)
	switch {
	case !isLiteral:
		plan.block("site", example, "legacy %s is resolved only at runtime; gh aw fix does not read repository variables or secrets. Confirm the value and bind the exact approved Jira Cloud HTTPS origin. An Atlassian API gateway URL such as https://api.atlassian.com/ex/jira/<cloud-id> is not a site origin", path)
	case !isConnectorSiteOrigin(literal):
		plan.block("site", example, "legacy %s is not an exact HTTPS origin; the connector calls Jira REST paths on the site origin, so a gateway, path-prefixed or non-HTTPS URL is not equivalent. Bind the approved site origin after review", path)
	default:
		plan.inputs["site"] = literal
	}
}

func invalidListItems(value any, pattern *regexp.Regexp) []string {
	var invalid []string
	for _, item := range normalizeConnectorList(value) {
		if text, _ := item.(string); !pattern.MatchString(text) {
			invalid = append(invalid, fmt.Sprintf("%v", item))
		}
	}
	return invalid
}

func planLinearMigration(f *codemod.Frontmatter, imported bool, inputs map[string]any, selected []string) (*connectorMigrationPlan, bool, error) {
	plan := newConnectorMigrationPlan()
	placeholderKeys := []string{"writer-secret"}
	if slices.Contains(selected, "linear-create-issue") {
		placeholderKeys = append(placeholderKeys, "teams", "projects")
	}
	if slices.Contains(selected, "linear-add-comment") || slices.Contains(selected, "linear-update-issue") {
		placeholderKeys = append(placeholderKeys, "issues")
	}
	plan.placeholders = connectorPlaceholders(inputs, placeholderKeys...)
	options := map[string]map[string]any{}
	hasLegacyOption := false
	for _, output := range selected {
		value, _ := f.Lookup("safe-outputs", output)
		mapping, _ := value.(map[string]any)
		options[output] = mapping
		for _, option := range legacyLinearOptions[output] {
			if _, exists := mapping[option]; exists {
				hasLegacyOption = true
			}
		}
	}
	_, hasToken := f.Lookup("safe-outputs", "linear-token")
	if imported && !hasToken && !hasLegacyOption && len(plan.placeholders) == 0 {
		return plan, false, nil
	}

	if err := planLinearWriterSecret(f, plan, inputs, hasToken); err != nil {
		return nil, false, err
	}
	createOptions := options["linear-create-issue"]
	_, legacyTeam := createOptions["team-id"]
	_, legacyProject := createOptions["project-id"]
	if slices.Contains(selected, "linear-create-issue") && (!imported || legacyTeam || legacyProject || slices.Contains(plan.placeholders, "teams") || slices.Contains(plan.placeholders, "projects")) {
		planLinearCreate(f, plan, inputs, options["linear-create-issue"])
	}
	for _, output := range []string{"linear-add-comment", "linear-update-issue"} {
		if slices.Contains(selected, output) {
			planLinearIssueTarget(f, plan, inputs, output, options[output])
		}
	}
	return plan, true, nil
}

func planLinearWriterSecret(f *codemod.Frontmatter, plan *connectorMigrationPlan, inputs map[string]any, hasToken bool) error {
	if hasToken {
		if _, err := addLegacyLinearTokenInput(f, "linear", plan.inputs); err != nil {
			return err
		}
		if value, path, found := legacyEnvValue(f, "GH_AW_LINEAR_TOKEN"); found {
			text, ok := value.(string)
			if !ok || !connectorSecretReference.MatchString(text) || connectorSecretReference.ReplaceAllString(text, "$1") != plan.inputs["writer-secret"] {
				plan.block("writer-secret", "", "legacy linear-token conflicts with %s; reconcile the secret names before migration", path)
			}
		}
		plan.transferToken = true
		return nil
	}
	if !isConnectorInputPlaceholder(inputs["writer-secret"]) {
		if value, path, found := legacyEnvValue(f, "GH_AW_LINEAR_TOKEN"); found {
			text, ok := value.(string)
			if !ok || !connectorSecretReference.MatchString(text) || connectorSecretReference.ReplaceAllString(text, "$1") != inputs["writer-secret"] {
				plan.block("writer-secret", "", "the existing writer-secret conflicts with legacy %s; reconcile the secret names before migration", path)
			}
		}
		return nil
	}
	if value, path, found := legacyEnvValue(f, "GH_AW_LINEAR_TOKEN"); found {
		text, _ := value.(string)
		if !connectorSecretReference.MatchString(text) {
			plan.block("writer-secret", "<SECRET_NAME>", "legacy %s is not a single secrets.NAME reference; bind the Actions secret name that holds the Linear write API key", path)
			return nil
		}
		plan.inputs["writer-secret"] = connectorSecretReference.ReplaceAllString(text, "$1")
		return nil
	}
	// Legacy Linear safe outputs read secrets.LINEAR_API_KEY when no token was authored.
	plan.inputs["writer-secret"] = "LINEAR_API_KEY"
	return nil
}

func planLinearCreate(f *codemod.Frontmatter, plan *connectorMigrationPlan, inputs, options map[string]any) {
	const output = "linear-create-issue"
	if samples, exists := options["samples"]; exists && !isConnectorInputPlaceholder(samples) {
		plan.block("", "", "safe-outputs.%s.samples require review: add the connector's required destination arguments to each sample and remove the legacy creation options manually", output)
	}
	teamValue, teamPath, hasTeam := legacyLinearOption(f, options, output, "team-id", "LINEAR_TEAM_ID")
	teamLiteral, isTeamLiteral := authoredLiteral(teamValue)
	if !hasTeam {
		if !plan.grant(inputs, "teams", "", "") {
			plan.block("teams", "[<lowercase team UUID>]", "legacy %s had no team-id, so it used secrets.LINEAR_TEAM_ID at runtime; gh aw fix does not read secrets. Bind the reviewed team's lowercase UUID", output)
		}
	} else if isTeamLiteral && linearLowercaseUUID.MatchString(teamLiteral) {
		plan.grant(inputs, "teams", teamLiteral, teamPath)
	} else if !plan.grant(inputs, "teams", "", "") {
		reason := "is resolved only at runtime; gh aw fix does not read repository variables or secrets"
		if isTeamLiteral {
			reason = "is a team key, name or non-lowercase ID; connector write grants require the lowercase team UUID (team-references only resolves names, and resolved UUIDs must still be granted in teams)"
		}
		plan.block("teams", "[<lowercase team UUID>]", "legacy %s %s %s. Bind the reviewed team's lowercase UUID in teams. Do not copy LINEAR_TEAM_ID into create-team-secret: that input names an Actions secret for linear-create-issue-in-project, which also requires an approved create-project-slug, so it is not equivalent", teamPath, describeLegacyValue(teamValue), reason)
	}
	if hasTeam {
		plan.removeOption(options, output, "team-id")
	}

	projectValue, projectPath, hasProject := legacyLinearOption(f, options, output, "project-id", "LINEAR_PROJECT_ID")
	if hasProject {
		plan.removeOption(options, output, "project-id")
		if literal, ok := authoredLiteral(projectValue); ok && linearLowercaseUUID.MatchString(literal) {
			plan.grant(inputs, "projects", literal, projectPath)
		} else if !plan.grant(inputs, "projects", "", "") {
			plan.block("projects", "[<lowercase project UUID>]", "legacy %s %s is not a lowercase project UUID literal (a project URL slug ID must be resolved to its UUID); bind the reviewed project's lowercase UUID in projects", projectPath, describeLegacyValue(projectValue))
		}
		return
	}
	// Legacy creation without a project is team-only creation.
	const destination = "linear-create-issue-in-team"
	if _, exists := f.Lookup("safe-outputs", destination); exists {
		plan.block("", "", "legacy %s created issues without a project, which maps to %s, but %s already exists; merge them manually", output, destination, destination)
		return
	}
	plan.renames[output] = destination
}

func planLinearIssueTarget(f *codemod.Frontmatter, plan *connectorMigrationPlan, inputs map[string]any, output string, options map[string]any) {
	target, hasTarget := options["target"]
	path := "safe-outputs." + output + ".target"
	if hasTarget {
		plan.removeOption(options, output, "target")
		if literal, ok := authoredLiteral(target); ok && linearLowercaseUUID.MatchString(literal) {
			plan.grant(inputs, "issues", literal, path)
		} else if !plan.grant(inputs, "issues", "", "") || len(normalizeConnectorList(inputs["issues"])) != 1 {
			plan.block("issues", "[<lowercase issue UUID>]", "legacy %s %s is not a lowercase issue UUID literal; an identifier such as ENG-123 must be resolved to its UUID (issue-references alone do not grant writes). Bind the reviewed issue's lowercase UUID in issues", path, describeLegacyValue(target))
		}
		if _, hasSamples := options["samples"]; hasSamples {
			plan.block("", "", "safe-outputs.%s.samples require review: add the connector's required issue-id to each sample and remove the legacy target manually", output)
		}
	} else if !plan.grant(inputs, "issues", "", "") {
		plan.block("issues", "[<lowercase issue UUID>]", "legacy %s had no fixed target; the connector writes only to exact approved issue UUIDs", output)
	}
	if output != "linear-update-issue" {
		return
	}
	titleValue, hasTitle := options["title"]
	bodyValue, hasBody := options["body"]
	title, titleOK := titleValue.(bool)
	body, bodyOK := bodyValue.(bool)
	if (hasTitle && !titleOK) || (hasBody && !bodyOK) || ((hasTitle || hasBody) && !title && !body) {
		plan.block("", "", "safe-outputs.%s title and body must be boolean flags with at least one enabled; review the update policy", output)
	}
	if hasTitle {
		plan.removeOption(options, output, "title")
	}
	if hasBody {
		plan.removeOption(options, output, "body")
	}
	destination := ""
	switch {
	case title && !body:
		destination = "linear-update-issue-title"
	case body && !title:
		destination = "linear-update-issue-body"
	}
	if destination == "" {
		return
	}
	if _, exists := f.Lookup("safe-outputs", destination); exists {
		plan.block("", "", "legacy %s maps to %s, but %s already exists; merge them manually", output, destination, destination)
		return
	}
	plan.renames[output] = destination
}

func legacyLinearOption(f *codemod.Frontmatter, options map[string]any, output, option, envName string) (any, string, bool) {
	if value, exists := options[option]; exists {
		return value, "safe-outputs." + output + "." + option, true
	}
	return legacyEnvValue(f, envName)
}

func (p *connectorMigrationPlan) removeOption(options map[string]any, output, option string) {
	if _, exists := options[option]; exists {
		p.removals = append(p.removals, []string{"safe-outputs", output, option})
	}
}

// blockedError renders an actionable, fail-closed guided error for unresolved destinations.
func (p *connectorMigrationPlan) blockedError(provider, source, inputField string) error {
	title := map[string]string{"jira": "Jira", "linear": "Linear"}[provider]
	var b strings.Builder
	fmt.Fprintf(&b, "cannot migrate legacy %s safe outputs automatically; no changes were written. ", title)
	b.WriteString("gh aw fix binds connector destinations only from exact authored literals or operator-reviewed import inputs; it does not read repository variables or secrets, substitute connector specimen defaults, or drop legacy destination constraints.")
	if len(p.placeholders) > 0 {
		fmt.Fprintf(&b, "\nEmpty import inputs (%s), such as placeholders written by an earlier gh aw fix, are not bindings; replace them with reviewed values.", strings.Join(p.placeholders, ", "))
	}
	b.WriteString("\nResolve each item, then rerun gh aw fix:")

	examples := map[string]string{}
	for key, value := range p.inputs {
		examples[key] = formatConnectorExampleValue(value)
	}
	for _, problem := range p.problems {
		if problem.input == "" {
			fmt.Fprintf(&b, "\n  - %s", problem.detail)
			continue
		}
		fmt.Fprintf(&b, "\n  - %s: %s", problem.input, problem.detail)
		if problem.example != "" {
			examples[problem.input] = problem.example
		}
	}
	for _, source := range slices.Sorted(maps.Keys(p.renames)) {
		fmt.Fprintf(&b, "\nOnce resolved, gh aw fix renames safe-outputs.%s to %s, preserving the legacy destination scope and max, staged and samples options.", source, p.renames[source])
	}
	if len(examples) > 0 {
		fmt.Fprintf(&b, "\nFor example, after review:\n  imports:\n    - uses: %s\n      %s:", source, inputField)
		keys := make([]string, 0, len(examples))
		for key := range examples {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			fmt.Fprintf(&b, "\n        %s: %s", key, examples[key])
		}
	}
	return fmt.Errorf("%s", b.String())
}

func formatConnectorExampleValue(value any) string {
	if list, ok := value.([]any); ok {
		items := make([]string, 0, len(list))
		for _, item := range list {
			items = append(items, fmt.Sprintf("%v", item))
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	return fmt.Sprintf("%v", value)
}
