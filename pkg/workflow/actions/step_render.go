package actions

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"go.yaml.in/yaml/v3"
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

// RenderStep writes a lowered compiler step. Keep the semantic maps intact for
// reference checks and token binding; order and comments belong only to emission.
func RenderStep(step Step, fields map[string]any) (string, error) {
	opts, err := options(step)
	if err != nil {
		return "", err
	}
	action, _ := step.(ActionStep)
	run, _ := step.(RunStep)
	node := &yaml.Node{Kind: yaml.MappingNode, HeadComment: opts.Comment}
	for _, key := range orderedKeys(fields, constants.PriorityStepFields) {
		value := fields[key]
		child := &yaml.Node{}
		switch key {
		case "env", "with":
			order := opts.envOrder
			if key == "with" {
				order = action.withOrder
			}
			entries, ok := value.(map[string]any)
			if !ok {
				return "", fmt.Errorf("step %s must be a mapping", key)
			}
			child.Kind = yaml.MappingNode
			for _, name := range orderedKeys(entries, order) {
				entry, err := stepScalar(entries[name], key == "env" && !opts.blockEnv[name], false)
				if err != nil {
					return "", err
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
				value, comment, _ = strings.Cut(action.Uses, " # ")
			case "if":
				condition, ok := value.(string)
				if !ok {
					return "", errors.New("step condition must be a string")
				}
				value = conditions.StripExpressionWrapper(condition)
			case "run":
				comment = run.RunComment
			}
			if strings.ContainsAny(comment, "\r\n") {
				return "", fmt.Errorf("step %s comment must be a single line", key)
			}
			child, err = stepScalar(value, key == "working-directory", key == "run")
			if err != nil {
				return "", err
			}
			child.LineComment = comment
		}
		addStepField(node, key, child, opts.Before[key])
	}
	var out strings.Builder
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode([]*yaml.Node{node}); err != nil {
		return "", fmt.Errorf("encoding generated step: %w", err)
	}
	text := out.String()
	// yaml.v3 escapes supplementary Unicode and uses YAML-specific control
	// escapes. Match the formatter without touching comments or block scripts.
	if strings.Contains(text, `"`) && strings.IndexFunc(text, func(r rune) bool { return r == '\\' || r > '~' }) >= 0 {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			return "", fmt.Errorf("reading generated step quotes: %w", err)
		}
		lines := strings.Split(text, "\n")
		quoteStepValues(lines, &doc)
		text = strings.Join(lines, "\n")
	}
	return indentStep(text), nil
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
	if err := node.Encode(value); err != nil {
		return nil, fmt.Errorf("encoding step value: %w", err)
	}
	// Keep plain shell commands plain, including URLs with fragments.
	if run && node.Style == 0 {
		return &node, nil
	}
	if text, ok := value.(string); ok && (!strings.Contains(text, "\n") || env) {
		if strings.HasPrefix(text, "\n") {
			first := strings.TrimLeft(text, "\n")
			if first != "" && !strings.HasPrefix(first, " ") && !strings.HasPrefix(first, "\t") {
				return &node, nil
			}
		}
		// An internal "- " (such as the shell's -- separator) cannot start a YAML sequence.
		check := text
		if run && !strings.HasPrefix(text, "- ") {
			check = strings.ReplaceAll(text, "- ", "x ")
		}
		if node.Style == yaml.SingleQuotedStyle || env && !strings.Contains(text, "${{") || needsStepQuotes(check) {
			node.Style = yaml.DoubleQuotedStyle
		}
	}
	return &node, nil
}
