package jobsteps

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Legacy positions are consumed on entry. No insertion has to adjust them.
type Legacy struct {
	Slots             []Slot
	Tokens            []TokenField
	Checkouts         []CheckoutStart
	CheckoutFragments bool
}

// Unconverted producers retain their existing validation, including expressions
// in scripts. This is neither an authored mapping nor a typed RunStep. Remove
// this form with LegacyText in 11b.
type legacyStep struct {
	fields         []field
	diagnosticName string
	fragmentCount  int
	leadingLines   int
	node           ast.Node
}

// Preserve each field's spelling: re-encoding a YAML node loses whitespace in
// scripts, quoting, and scanner comments. Block env entries are separate fields.
type field struct {
	key                   string
	env                   bool
	prefix, value, suffix string
	token                 *TokenField
}

func (s *legacyStep) yaml() string {
	var out strings.Builder
	size := 0
	for _, f := range s.fields {
		size += len(f.prefix) + len(f.value) + len(f.suffix)
	}
	out.Grow(size)
	for _, f := range s.fields {
		out.WriteString(f.prefix)
		out.WriteString(f.value)
		out.WriteString(f.suffix)
	}
	return out.String()
}

// LegacyText is the only migration boundary for producers still emitting YAML.
func LegacyText(fragments []string, meta *Legacy) List {
	if meta == nil {
		meta = &Legacy{}
	}
	var list List
	slots := slices.Clone(meta.Slots)
	source := strings.Join(fragments, "")
	doc, err := parser.ParseBytes([]byte(source), 0)
	if err != nil {
		return List{err: err}
	}
	var sequence ast.SequenceNode
	if len(doc.Docs) != 0 && doc.Docs[0].Body != nil {
		seq, ok := doc.Docs[0].Body.(*ast.SequenceNode)
		if !ok || seq.IsFlowStyle {
			return List{err: errors.New("expected a sequence of complete legacy steps")}
		}
		sequence = *seq
	}
	nodes := sequence.Values
	lines := []int{0}
	for i := range len(source) {
		if source[i] == '\n' || source[i] == '\r' && (i+1 == len(source) || source[i+1] != '\n') {
			lines = append(lines, i+1)
		}
	}
	starts := make([]int, len(nodes)+1)
	for i, entry := range sequence.Entries {
		starts[i] = lines[entry.GetToken().Position.Line-1]
	}
	starts[len(nodes)] = len(source)
	// Keep checkout and diagnostic positions on the dash even when an
	// insertion moves leading comments with the following step.
	begins := starts
	if len(slots) != 0 {
		begins = slices.Clone(starts)
	}
	offsets := make([]int, len(fragments)+1)
	for i, fragment := range fragments {
		offsets[i+1] = offsets[i] + len(fragment)
	}
	typedLeader := make([]bool, len(fragments)+1)
	for i := range slots {
		slot := &slots[i]
		if slot.Before < 0 || slot.Before > len(fragments) {
			slot.err = fmt.Errorf("invalid fragment %d", slot.Before)
			continue
		}
		if slot.Offset < 0 || slot.Offset > offsets[min(slot.Before+1, len(fragments))]-offsets[slot.Before] {
			slot.err = fmt.Errorf("invalid fragment offset %d", slot.Offset)
			continue
		}
		at := offsets[slot.Before] + slot.Offset
		slot.internal = typedLeader[slot.Before] || slot.Offset > 0 && at < offsets[slot.Before+1]
		if slot.StartsFragment && slot.Offset == 0 && slot.Before < len(fragments) {
			typedLeader[slot.Before] = true
		}
		position, ok := slices.BinarySearch(starts, at)
		switch {
		case at == 0:
			position = 0
		case source[at-1] != '\n':
			slot.err = errors.New("not at a line boundary")
		case !ok && position < len(nodes) && leadingComments(source[at:starts[position]], sequence.Entries[position].GetToken().Position.Column):
			begins[position] = min(begins[position], at)
		case !ok:
			slot.err = errors.New("not between complete steps")
		}
		slot.Before = position
	}
	tokens := make(map[int]TokenField, len(meta.Tokens))
	for _, token := range meta.Tokens {
		if token.Fragment < 0 || token.Fragment >= len(fragments) || token.Offset < 0 || token.Offset >= len(fragments[token.Fragment]) {
			return List{err: fmt.Errorf("invalid token position in fragment %d at offset %d", token.Fragment, token.Offset)}
		}
		tokens[offsets[token.Fragment]+token.Offset] = token
	}
	list.steps = make([]step, 0, len(nodes))
	for i, node := range nodes {
		begin := begins[i]
		if i == 0 {
			begin = 0
		}
		legacy := parseFields(source, lines, node, begin, begins[i+1], tokens)
		legacy.leadingLines = LineBreaks(source[begin:starts[i]])
		fields := legacy.indexFields()
		list.steps = append(list.steps, step{legacy: legacy, fields: fields})
	}
	// Duplicate diagnostics historically cover only fragment leaders. Do not
	// start rejecting repeated names inside a multi-step producer block.
	for i, fragment := range fragments {
		if len(nodes) == 0 {
			break
		}
		if typedLeader[i] {
			continue
		}
		pos, ok := slices.BinarySearch(starts, offsets[i])
		if !ok || pos == len(nodes) {
			pos = max(0, pos-1)
		}
		s := list.steps[pos].legacy
		s.fragmentCount++
		if strings.HasPrefix(strings.TrimSpace(fragment), "-") {
			s.diagnosticName, _ = list.steps[pos].fields["name"].(string)
		}
	}
	origins := meta.Checkouts
	if meta.CheckoutFragments {
		origins = slices.Clone(origins)
		for i, fragment := range fragments {
			if fragment != "" {
				origins = append(origins, CheckoutStart{Fragment: i})
			}
		}
	}
	for _, origin := range origins {
		if origin.Fragment < 0 || origin.Fragment >= len(fragments) {
			return List{err: errors.New("invalid generator fragment")}
		}
		line := LineBreaks(source[:offsets[origin.Fragment]]) + origin.Line
		if line < 0 || line >= len(lines) {
			return List{err: errors.New("invalid checkout line")}
		}
		i, ok := slices.BinarySearch(starts, lines[line])
		if !ok || i == len(nodes) {
			return List{err: fmt.Errorf("no step at generated line %d", line+1)}
		}
		list.steps[i].checkout = true
	}
	for _, token := range tokens {
		return List{err: fmt.Errorf("expected default token field %q in fragment %d at offset %d", token.Fallback, token.Fragment, token.Offset)}
	}
	list.Reserve(slots...)
	return list
}

func leadingComments(text string, column int) bool {
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if at := strings.IndexByte(line, '#'); at < 0 || at >= column || strings.TrimSpace(line[:at]) != "" {
			return false
		}
	}
	return true
}

func unanchor(node ast.Node) ast.Node {
	if anchor, ok := node.(*ast.AnchorNode); ok {
		return anchor.Value
	}
	return node
}

func mapping(node ast.Node) *ast.MappingNode {
	m, _ := unanchor(node).(*ast.MappingNode)
	return m
}

func (s *legacyStep) indexFields() map[string]any {
	var fields map[string]any
	// Only graph resolution needs decoded aliases and non-string IDs. Release
	// the parser's token chain for ordinary producer steps.
	keep := len(ast.Filter(ast.AnchorType, s.node)) > 0 || len(ast.Filter(ast.AliasType, s.node)) > 0
	if m := mapping(s.node); m != nil {
		for _, pair := range m.Values {
			key := pair.Key.GetToken().Value
			if key != "id" && key != "name" && key != "uses" && key != "with" {
				continue
			}
			if fields == nil {
				fields = make(map[string]any)
			}
			if key == "with" {
				if inputs := mapping(pair.Value); inputs != nil {
					var values map[string]any
					for _, input := range inputs.Values {
						k := input.Key.GetToken().Value
						if k == "client-id" || k == "private-key" || k == "skip-token-revoke" {
							if values == nil {
								values = make(map[string]any)
							}
							values[k] = input.Value.GetToken().Value
						}
					}
					fields[key] = values
				}
			} else {
				if _, ok := pair.Value.(*ast.StringNode); key == "id" && !ok {
					keep = true
				}
				fields[key] = unanchor(pair.Value).GetToken().Value
			}
		}
	} else {
		keep = true
	}
	if !keep {
		s.node = nil
	}
	return fields
}

func parseFields(source string, lines []int, node ast.Node, begin, end int, tokens map[int]TokenField) *legacyStep {
	s := &legacyStep{node: node, fields: make([]field, 0, 8)}
	last := begin
	add := func(pair *ast.MappingValueNode, env bool) {
		key, value := pair.Key.GetToken(), pair.Value.GetToken()
		at := lines[key.Position.Line-1]
		if len(s.fields) != 0 {
			if at <= last {
				return
			}
			s.fields[len(s.fields)-1].suffix = source[last:at]
			begin = at
		}
		f := field{key: key.Value, env: env}
		last = at
		if env && value.Position.Line == key.Position.Line {
			start := at + value.Position.Column - 1
			if start < end {
				stop := end
				if n := strings.IndexAny(source[start:end], "\r\n"); n >= 0 {
					stop = start + n
				}
				f.prefix, f.value = source[begin:start], source[start:stop]
				if token, ok := tokens[start]; ok && f.value == token.Fallback {
					f.token = &token
					delete(tokens, start)
				}
				last = stop
			}
		}
		if last == at {
			last = begin
		}
		s.fields = append(s.fields, f)
	}
	if m := mapping(node); m != nil {
		for _, pair := range m.Values {
			add(pair, false)
			if env := mapping(pair.Value); pair.Key.GetToken().Value == "env" && env != nil && !env.IsFlowStyle {
				for _, entry := range env.Values {
					add(entry, true)
				}
			}
		}
	}
	if len(s.fields) == 0 {
		s.fields = append(s.fields, field{})
	}
	s.fields[len(s.fields)-1].suffix = source[last:end]
	return s
}

type EnvEntry struct{ Key, Value, Before, LegacyValue, StepID string }

func (job *List) FillEnv(slotName string, entry EnvEntry, missingStep, missingEnv error) error {
	at := job.Position(slotName)
	if entry.StepID != "" {
		for i, s := range job.steps {
			if s.legacy == nil && s.fields["id"] == entry.StepID {
				at = i
				break
			}
		}
	}
	if at < 0 || at >= job.Len() {
		return missingStep
	}
	s := &job.steps[at]
	if s.legacy == nil {
		env, _ := s.fields["env"].(map[string]any)
		updated, err := actions.InsertStepEnv(s.typed, env, entry.Key, entry.Value, entry.Before)
		if err != nil {
			return fmt.Errorf("%w: %w", missingEnv, err)
		}
		s.typed = updated
		return nil
	}
	if entry.LegacyValue != "" {
		entry.Value = entry.LegacyValue
	}
	for i, f := range s.legacy.fields {
		if f.env && (entry.Before == "" || entry.Before == f.key) {
			s.legacy.fields = slices.Insert(s.legacy.fields, i, envField(entry.Key, entry.Value))
			return nil
		}
	}
	return missingEnv
}

func envField(key, value string) field {
	return field{key: key, env: true, prefix: "          " + key + ": ", value: value, suffix: "\n"}
}
