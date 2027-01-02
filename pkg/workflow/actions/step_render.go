package actions

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/token"
	"go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

// InsertStepEnv preserves the producer's order without changing its input maps.
func InsertStepEnv(step Step, env map[string]any, key, value, before string) (Step, error) {
	opts, err := options(step)
	if err != nil {
		return nil, err
	}
	order := orderedKeys(env, opts.envOrder)
	at := 0
	if before != "" {
		at = slices.Index(order, before)
	}
	if _, exists := env[key]; exists || at < 0 || len(order) == 0 || opts.Env == nil {
		return nil, fmt.Errorf("cannot insert step environment entry %q before %q", key, before)
	}
	opts.envOrder = slices.Insert(order, at, key)
	opts.Env = maps.Clone(opts.Env)
	opts.Env[key] = Literal(value)
	switch s := step.(type) {
	case RunStep:
		s.StepOptions = opts
		step = s
	case ActionStep:
		s.StepOptions = opts
		step = s
	default:
		return nil, errInvalidStep
	}
	env[key] = value
	return step, nil
}

// unverifiedCreatorActionPrefixes lists action owner/repo prefixes whose publishers are not
// GitHub-verified on the Marketplace. The compiler injects a zizmor suppression comment before
// any uses: line whose action reference starts with one of these prefixes so that the
// informational github_action_from_unverified_creator_used finding is acknowledged in the
// compiled output. All such actions are already SHA-pinned by the compiler, so the residual
// risk is publisher-identity compromise rather than mutable-ref tampering.
var unverifiedCreatorActionPrefixes = []string{
	"safedep/",
	"super-linter/",
	"actions-ecosystem/",
	"erlef/",
	"astral-sh/",
}

// RenderStep writes a lowered compiler step. Keep the semantic maps intact for
// reference checks and token binding; order and comments belong only to emission.
func RenderStep(step Step, fields map[string]any) (string, error) {
	return renderStep(step, fields, false)
}

// RenderQuotedStep keeps multiline author values on one line in agent sections.
func RenderQuotedStep(step Step, fields map[string]any) (string, error) {
	return renderStep(step, fields, true)
}

// ExternalLayoutChanges avoids re-encoding source blocks unnecessarily. In
// particular, a folded script cannot be reconstructed from its decoded value.
func ExternalLayoutChanges(step ast.Node) bool {
	last := -1
	for _, field := range sourceMappingEntries(step) {
		key := sourceKey(field.Key)
		rank := slices.Index(constants.PriorityStepFields, key)
		if rank < 0 {
			rank = len(constants.PriorityStepFields)
		}
		if rank < last {
			return true
		}
		last = rank
		if key == "env" && len(sourceMappingEntries(field.Value)) > 0 {
			return true
		}
		if text, ok := field.Value.(*ast.StringNode); ok {
			if text.Token.Type == token.SingleQuoteType || text.Token.Type == token.DoubleQuoteType || key == "if" && conditions.IsExpression(text.Value) {
				return true
			}
		}
	}
	return false
}

// RenderExternalStep keeps callback comments and script styles on their source
// nodes. Steps sharing anchors must retain their original declaration order.
func RenderExternalStep(source string, changed map[string]any) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(source), &doc); err != nil {
		return "", err
	}
	if len(doc.Content) == 0 || len(doc.Content[0].Content) != 1 {
		return "", errors.New("expected one engine step")
	}
	step := doc.Content[0].Content[0]
	if step.Kind != yaml.MappingNode || step.Style&yaml.FlowStyle != 0 {
		if changed != nil {
			return RenderStep(AuthoredStep(changed), changed)
		}
		return source, nil
	}
	pairs := make(map[string][]*yaml.Node)
	var keys []string
	for i := 0; i < len(step.Content); i += 2 {
		key, value := step.Content[i].Value, step.Content[i+1]
		pairs[key] = step.Content[i : i+2]
		keys = append(keys, key)
		if key == "env" && value.Kind == yaml.MappingNode && value.Style == 0 {
			for j := 1; j < len(value.Content); j += 2 {
				externalScalar(value.Content[j], true)
			}
		} else {
			if key == "if" && conditions.IsExpression(value.Value) {
				value.Value = conditions.StripExpressionWrapper(value.Value)
			}
			externalScalar(value, false)
		}
	}
	if changed != nil {
		updated, err := stepNode(AuthoredStep(changed), changed, StepOptions{}, stepLayout{})
		if err != nil {
			return "", err
		}
		for i := 0; i < len(updated.Content); i += 2 {
			key := updated.Content[i]
			if pair := pairs[key.Value]; pair != nil {
				key.HeadComment = pair[0].HeadComment
			}
		}
		step.Content = updated.Content
	} else {
		step.Content = nil
		for _, key := range append(slices.Clone(constants.PriorityStepFields), keys...) {
			step.Content = append(step.Content, pairs[key]...)
			delete(pairs, key)
		}
	}
	text, err := encodeStep(step)
	if err != nil {
		return "", err
	}
	return indentStep(text), nil
}

func externalScalar(value *yaml.Node, env bool) {
	if value.Kind != yaml.ScalarNode || value.Style & ^(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 || !env && value.Style == 0 {
		return
	}
	value.Tag = "!!str"
	value.Style = 0
	if NeedsScalarQuotes(value.Value, env) {
		value.Style = yaml.DoubleQuotedStyle
	}
}

func encodeStep(node *yaml.Node) (string, error) {
	var out strings.Builder
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode([]*yaml.Node{node}); err != nil {
		return "", fmt.Errorf("encoding step: %w", err)
	}
	return out.String(), nil
}

func renderStep(step Step, fields map[string]any, quoted bool) (string, error) {
	opts, err := options(step)
	if err != nil {
		return "", err
	}
	node, err := stepNode(step, fields, opts, stepLayout{quoted: quoted})
	if err != nil {
		return "", err
	}
	run, isRun := step.(RunStep)
	_, isAction := step.(ActionStep)
	authored := !isAction && !isRun
	text, err := encodeStep(node)
	if err != nil {
		return "", err
	}
	// yaml.v3 escapes supplementary Unicode and uses YAML-specific control
	// escapes. Match the formatter without touching comments or block scripts.
	if strings.Contains(text, "|2") || strings.Contains(text, `"`) && strings.IndexFunc(text, func(r rune) bool { return r == '\\' || r > '~' }) >= 0 {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			return "", fmt.Errorf("reading generated step quotes: %w", err)
		}
		lines := strings.Split(text, "\n")
		quoteStepValues(lines, &doc)
		if authored {
			mapping := doc.Content[0].Content[0]
			for i := 0; i < len(mapping.Content); i += 2 {
				key, value := mapping.Content[i], mapping.Content[i+1]
				if key.Value == "run" && (!quoted || !token.IsNeedQuoted(value.Value)) {
					formatQuotedBlock(lines, key, value)
				}
				if key.Value == "with" && value.Kind == yaml.MappingNode {
					for j := 0; j < len(value.Content); j += 2 {
						input := value.Content[j+1]
						if !quoted || !token.IsNeedQuoted(input.Value) {
							formatQuotedBlock(lines, value.Content[j], input)
						}
					}
				}
			}
		}
		if len(opts.blockEnv) > 0 || run.authorText {
			formatStepBlocks(lines, doc.Content[0].Content[0], opts, run.authorText)
		}
		text = strings.Join(lines, "\n")
	}
	if run.BlankLineAfter {
		text += "\n"
	}
	return indentStep(text), nil
}

type stepLayout struct {
	quoted, parallel bool
}

func stepNode(step Step, fields map[string]any, opts StepOptions, layout stepLayout) (*yaml.Node, error) {
	var err error
	action, isAction := step.(ActionStep)
	run, isRun := step.(RunStep)
	authored := !isAction && !isRun
	node := &yaml.Node{Kind: yaml.MappingNode, HeadComment: opts.Comment}
	for _, key := range orderedKeys(fields, constants.PriorityStepFields) {
		value := fields[key]
		child := &yaml.Node{}
		switch key {
		case "parallel":
			children, ok := value.([]any)
			if !ok {
				return nil, errors.New("step parallel must be a sequence")
			}
			child.Kind = yaml.SequenceNode
			for i, raw := range children {
				fields, ok := raw.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("parallel[%d] must be a mapping", i)
				}
				nested, err := stepNode(AuthoredStep(fields), fields, StepOptions{}, stepLayout{parallel: true})
				if err != nil {
					return nil, fmt.Errorf("parallel[%d]: %w", i, err)
				}
				child.Content = append(child.Content, nested)
			}
		case "env", "with":
			order := opts.envOrder
			if key == "with" {
				order = action.withOrder
			}
			entries, ok := value.(map[string]any)
			if values, stringsOnly := value.(map[string]string); stringsOnly {
				entries = make(map[string]any, len(values))
				for k, v := range values {
					entries[k] = v
				}
				ok = true
			}
			if authored && !ok {
				child, err = stepScalar(value, false, false)
				if err != nil {
					return nil, err
				}
				break
			}
			if !ok {
				return nil, fmt.Errorf("step %s must be a mapping", key)
			}
			child.Kind = yaml.MappingNode
			for _, name := range orderedKeys(entries, order) {
				entry, err := stepScalar(entries[name], key == "env" && !layout.parallel && !opts.blockEnv[name], false)
				if err != nil {
					return nil, err
				}
				if layout.quoted && entry.Style == yaml.LiteralStyle && token.IsNeedQuoted(entry.Value) {
					entry.Style = yaml.DoubleQuotedStyle
				}
				addStepField(child, name, entry, opts.Before[key+"."+name])
			}
		default:
			var comment string
			switch key {
			case "continue-on-error":
				if literal, ok := opts.ContinueOnError.(Boolean); ok {
					value = bool(literal)
				}
			case "uses":
				uses, ok := value.(string)
				if !ok {
					return nil, errors.New("step uses must be a string")
				}
				value, comment = SplitUsesComment(uses)
			case "if":
				condition, ok := value.(string)
				if !ok && authored {
					break
				}
				if !ok {
					return nil, errors.New("step condition must be a string")
				}
				condition = conditions.StripExpressionWrapper(condition)
				if opts.BlockIf {
					condition += "\n"
				}
				value = condition
			case "run":
				comment = run.RunComment
			}
			if strings.ContainsAny(comment, "\r\n") {
				return nil, fmt.Errorf("step %s comment must be a single line", key)
			}
			child, err = stepScalar(value, false, !authored && key == "run")
			if err != nil {
				return nil, err
			}
			if layout.quoted && child.Style == yaml.LiteralStyle && token.IsNeedQuoted(child.Value) {
				child.Style = yaml.DoubleQuotedStyle
			}
			child.LineComment = comment
		}
		before := opts.Before[key]
		if key == "uses" {
			const annotation = "zizmor: ignore[github_action_from_unverified_creator_used]"
			_, ref, _ := strings.Cut(child.Value, "@")
			for _, prefix := range unverifiedCreatorActionPrefixes {
				if strings.HasPrefix(child.Value, prefix) && gitutil.IsValidFullSHACaseInsensitive(ref) && !strings.Contains(before, annotation) {
					before = strings.TrimPrefix(before+"\n"+annotation, "\n")
					break
				}
			}
		}
		addStepField(node, key, child, before)
	}
	return node, nil
}

// Match the existing literal layout where yaml.v3 emits an explicit indent
// indicator or escapes supplementary Unicode instead of writing a block.
func formatStepBlocks(lines []string, step *yaml.Node, opts StepOptions, authorText bool) {
	for i := 0; i < len(step.Content); i += 2 {
		if authorText && step.Content[i].Value == "run" {
			formatQuotedBlock(lines, step.Content[i], step.Content[i+1])
		}
		if step.Content[i].Value != "env" {
			continue
		}
		env := step.Content[i+1]
		for j := 0; j < len(env.Content); j += 2 {
			key, value := env.Content[j], env.Content[j+1]
			if !opts.blockEnv[key.Value] || !strings.Contains(value.Value, "\n") || strings.HasSuffix(value.Value, "\n\n") {
				continue
			}
			first := strings.TrimLeft(value.Value, "\n")
			if first == "" || first[0] == ' ' || first[0] == '\t' {
				continue
			}
			line := value.Line - 1
			if value.Style == yaml.LiteralStyle && strings.HasPrefix(value.Value, "\n") {
				lines[line] = strings.Replace(lines[line], "|2", "|", 1)
				if opts.SeparateLeadingBlocks {
					// Each YAML line receives at most one trailing newline here.
					lines[line+strings.Count(strings.TrimSuffix(value.Value, "\n"), "\n")+1] += "\n" //nolint:stringsconcatloop
				}
			} else if strings.IndexFunc(value.Value, func(r rune) bool { return r > 0xffff }) >= 0 {
				formatQuotedBlock(lines, key, value)
			}
		}
	}
}

// yaml.v3 quotes whole scripts for trailing spaces or supplementary Unicode.
// A single escaped line can exceed the runner's expression length limit.
func formatQuotedBlock(lines []string, key, value *yaml.Node) {
	text := value.Value
	if value.Style != yaml.DoubleQuotedStyle || value.LineComment != "" || !strings.Contains(text, "\n") ||
		strings.HasSuffix(text, "\n\n") || strings.IndexFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' && !unicode.IsPrint(r)
	}) >= 0 {
		return
	}
	first := strings.TrimLeft(text, "\n")
	if first == "" || first[0] == ' ' || first[0] == '\t' {
		return
	}
	header := "|-"
	if strings.HasSuffix(text, "\n") {
		header = "|"
	}
	padding := strings.Repeat(" ", key.Column+1)
	body := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for k, part := range body {
		if part != "" {
			body[k] = padding + part
		}
	}
	line := value.Line - 1
	lines[line] = string([]rune(lines[line])[:value.Column-1]) + header + "\n" + strings.Join(body, "\n")
}

func quoteStepValues(lines []string, node *yaml.Node) {
	for i, child := range node.Content {
		if node.Kind == yaml.MappingNode && i%2 == 0 {
			continue
		}
		if child.Style&yaml.DoubleQuotedStyle == 0 {
			quoteStepValues(lines, child)
			continue
		}
		line := lines[child.Line-1]
		start := len(string([]rune(line)[:child.Column-1]))
		end := strings.LastIndexByte(strings.TrimSuffix(line, child.LineComment), '"')
		lines[child.Line-1] = line[:start] + strconv.Quote(child.Value) + line[end+1:]
	}
}

// A configured mirror prefix can itself contain a hash. Only a note after
// the action ref is a version comment.
func SplitUsesComment(uses string) (string, string) {
	start := strings.IndexByte(uses, '@') + 1
	ref, comment, _ := strings.Cut(uses[start:], " # ")
	return uses[:start] + ref, comment
}

func indentStep(text string) string {
	var out strings.Builder
	for line := range strings.Lines(text) {
		if line != "\n" {
			out.WriteString("      ")
		}
		out.WriteString(line)
	}
	return out.String()
}

func orderedKeys(fields map[string]any, order []string) []string {
	remaining := maps.Clone(fields)
	keys := make([]string, 0, len(fields))
	for _, key := range order {
		if _, exists := remaining[key]; exists {
			keys = append(keys, key)
			delete(remaining, key)
		}
	}
	return append(keys, sortedKeys(remaining)...)
}

func addStepField(parent *yaml.Node, key string, value *yaml.Node, comment string) {
	name := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key, HeadComment: comment}
	parent.Content = append(parent.Content, name, value)
}

func stepScalar(value any, env, run bool) (*yaml.Node, error) {
	// Number inputs lower to float64, which YAML can emit as 3.2e+07 instead of 32000000.
	if n, ok := value.(float64); ok && n >= math.MinInt64 && n < 1<<63 && math.Trunc(n) == n {
		value = int64(n)
	}
	var node yaml.Node
	text, isString := value.(string)
	// Encode writes and reparses a whole YAML document. Only probe the
	// style of single-line strings for commands, ambiguous prefixes
	// (e.g. 1:20, ? and document markers) and YAML line separators.
	multiline := strings.Contains(text, "\n")
	probeStyle := !multiline && (run || strings.IndexAny(text, "?+-0123456789.") == 0 || strings.ContainsAny(text, "\u2028\u2029"))
	if isString && !probeStyle {
		node.SetString(text)
	} else if err := node.Encode(value); err != nil {
		return nil, fmt.Errorf("encoding step value: %w", err)
	}
	// Keep plain shell commands plain, including URLs with fragments.
	if run && node.Style == 0 {
		return &node, nil
	}
	if isString && (!multiline || env) {
		// An internal "- " (such as the shell's -- separator) cannot start a YAML sequence.
		check := text
		if run && !strings.HasPrefix(text, "- ") {
			check = strings.ReplaceAll(text, "- ", "x ")
		}
		if node.Style == yaml.SingleQuotedStyle || NeedsScalarQuotes(check, env) {
			node.Style = yaml.DoubleQuotedStyle
		}
	}
	return &node, nil
}

// NeedsScalarQuotes applies the same string policy to job and step values.
func NeedsScalarQuotes(text string, env bool) bool {
	if env && !strings.Contains(text, "${{") {
		return true
	}
	if text == "?" || strings.HasPrefix(text, "? ") || strings.ContainsAny(text, "\r\n\t") || token.IsNeedQuoted(text) {
		return true
	}
	plain := yaml.Node{Kind: yaml.ScalarNode, Value: text}
	return plain.ShortTag() != "!!str"
}

// AppendEngineCommand preserves the public engine API's partial header,
// command-first ordering and historical scalar spelling. Jobs use RenderStep.
func AppendEngineCommand(lines []string, command *string, env map[string]string, trailing ...string) []string {
	if command != nil {
		lines = append(lines, "        run: |")
		for line := range strings.SplitSeq(*command, "\n") {
			if line != "" {
				line = "          " + line
			}
			lines = append(lines, line)
		}
	}
	if len(env) == 0 && len(trailing) == 0 {
		return lines
	}
	lines = append(lines, "        env:")
	for _, key := range slices.Sorted(maps.Keys(env)) {
		value := strings.TrimSuffix(env[key], "\n")
		prefix := "          " + key + ": "
		if strings.Contains(value, "\n") {
			lines = append(lines, prefix+"|")
			for line := range strings.SplitSeq(value, "\n") {
				lines = append(lines, "            "+line)
			}
			continue
		}
		lines = append(lines, prefix+engineScalar(key, value))
	}
	return append(lines, trailing...)
}

func engineScalar(key, value string) string {
	if key == "COPILOT_PROVIDER_WIRE_MODEL" || key == "GH_AW_ASSETS_BRANCH" || key == "GH_AW_ASSETS_ALLOWED_EXTS" {
		return strconv.Quote(value)
	}
	if value == "" || value == "true" || value == "false" {
		return value
	}
	switch value[0] {
	case '{', '[':
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	case '"', '\'', '|', '>':
		return value
	}
	switch strings.ToLower(value) {
	case "true", "false", "yes", "no", "on", "off", "y", "n", "null", "~":
		return strconv.Quote(value)
	}
	if strings.Contains(value, ": ") {
		return strconv.Quote(value)
	}
	return value
}
