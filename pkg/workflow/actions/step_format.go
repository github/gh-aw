package actions

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/goccy/go-yaml/token"
	"go.yaml.in/yaml/v3"
)

// FormatStepSections handles partial compiler documents where only the generated
// step sequences are parseable. Never scan the authored trigger section.
func FormatStepSections(content string) (string, error) {
	header, jobs, ok := strings.Cut(content, "\njobs:\n")
	if !ok {
		return "", errors.New("missing generated jobs section")
	}
	lines := strings.Split(jobs, "\n")
	for i := 0; i < len(lines); i++ {
		if lines[i] != "    steps:" {
			continue
		}
		end := i + 1
		for end < len(lines) && (strings.HasPrefix(lines[end], "      ") || strings.TrimSpace(lines[end]) == "") {
			end++
		}
		section := lines[i+1 : end]
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(strings.Join(section, "\n")+"\n"), &doc); err != nil {
			return "", fmt.Errorf("parsing generated steps: %w", err)
		}
		if len(doc.Content) != 0 {
			FormatSteps(section, doc.Content[0])
		}
		i = end - 1
	}
	return header + "\njobs:\n" + strings.Join(lines, "\n"), nil
}

// FormatSteps edits the generated block sequence in place. Move source spans,
// not re-encoded nodes: scripts, blank lines and scanner comments are significant.
func FormatSteps(lines []string, steps *yaml.Node) {
	if steps == nil || steps.Kind != yaml.SequenceNode || steps.Style&yaml.FlowStyle != 0 {
		return
	}
	for _, step := range steps.Content {
		if step.Kind != yaml.MappingNode || step.Style&yaml.FlowStyle != 0 || len(step.Content) == 0 {
			continue
		}
		formatStep(lines, step)
	}
}

type stepField struct {
	priority int
	lines    []string
}

func formatStep(lines []string, step *yaml.Node) {
	start := step.Line - 1
	indent := step.Column - 1
	if indent < 2 {
		return
	}
	padding := strings.Repeat(" ", indent)
	prefix := padding[:indent-2] + "- "
	if !strings.HasPrefix(lines[start], prefix) {
		return
	}
	end := start + 1
	for end < len(lines) && (strings.TrimSpace(lines[end]) == "" || strings.HasPrefix(lines[end], padding)) {
		end++
	}
	// The final split element represents the file terminator, not a blank line.
	if end == len(lines) && lines[end-1] == "" {
		end--
	}
	// Keep-chomping scalars own their trailing blank lines, even when moved.
	last := step
	for len(last.Content) > 0 {
		last = last.Content[len(last.Content)-1]
	}
	if last.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 || !strings.Contains(lines[last.Line-1], "+") {
		for end > start+1 && lines[end-1] == "" {
			end--
		}
	}
	fields := make([]stepField, len(step.Content)/2)
	next := end
	for i := len(step.Content) - 2; i >= 0; i -= 2 {
		key, value := step.Content[i], step.Content[i+1]
		from := key.Line - 1
		if from < start || from >= next {
			return
		}
		formatStepValue(lines, key, value, "")
		for from > start && strings.HasPrefix(lines[from-1], padding+"#") {
			from--
		}
		order := slices.Index(constants.PriorityStepFields, key.Value)
		if order < 0 {
			order = len(constants.PriorityStepFields)
		}
		fields[i/2] = stepField{order, lines[from:next]}
		next = from
	}
	if slices.IsSortedFunc(fields, compareFields) || containsStepAlias(step) {
		return
	}
	slices.SortStableFunc(fields, compareFields)
	lines[start] = padding + lines[start][indent:]
	ordered := make([]string, 0, end-start)
	for _, field := range fields {
		ordered = append(ordered, field.lines...)
	}
	copy(lines[start:end], ordered)
	lines[start] = prefix + lines[start][indent:]
}

// An alias must not move ahead of the field defining its anchor.
func containsStepAlias(node *yaml.Node) bool {
	return node.Kind == yaml.AliasNode || node.Anchor != "" || slices.ContainsFunc(node.Content, containsStepAlias)
}

func compareFields(a, b stepField) int {
	return cmp.Compare(a.priority, b.priority)
}

func formatStepValue(lines []string, key, value *yaml.Node, parent string) {
	if value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0 && parent == "" && (key.Value == "env" || key.Value == "with") {
		for i := 0; i+1 < len(value.Content); i += 2 {
			formatStepValue(lines, value.Content[i], value.Content[i+1], key.Value)
		}
		return
	}
	if value.Kind != yaml.ScalarNode || value.Line != key.Line || value.Anchor != "" || value.Style & ^(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		return
	}
	text := value.Value
	if parent == "" && key.Value == "if" && conditions.IsExpression(text) {
		text = conditions.StripExpressionWrapper(text)
	} else if parent != "env" && value.Style == 0 {
		return
	}
	line := lines[value.Line-1]
	col := len(string([]rune(line)[:value.Column-1]))
	if parent == "env" && value.Style == 0 && text == "" {
		lines[value.Line-1] = line[:col] + ` ""` + line[col:]
		return
	}
	source := line[col:]
	if value.LineComment != "" {
		source = strings.TrimRight(strings.TrimSuffix(source, value.LineComment), " \t")
	}
	if value.Style == 0 && source != value.Value || value.Style != 0 && (len(source) < 2 || source[0] != source[len(source)-1]) {
		return
	}
	// Doubled apostrophes at the end of a line do not close a multiline scalar.
	if value.Style == yaml.SingleQuotedStyle && strings.Count(source, "'")%2 != 0 {
		return
	}
	if parent == "env" && !strings.Contains(text, "${{") || needsStepQuotes(text) {
		if value.Style == yaml.DoubleQuotedStyle && text == value.Value {
			return
		}
		text = strconv.Quote(text)
	}

	lines[value.Line-1] = line[:col] + text + line[col+len(source):]
}

func needsStepQuotes(text string) bool {
	if strings.HasPrefix(text, "? ") || strings.ContainsAny(text, "\r\n\t") || token.IsNeedQuoted(text) {
		return true
	}
	plain := yaml.Node{Kind: yaml.ScalarNode, Value: text}
	return plain.ShortTag() != "!!str"
}
