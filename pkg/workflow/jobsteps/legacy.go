package jobsteps

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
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
	list := List{slots: slices.Clone(meta.Slots)}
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
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' || source[i] == '\r' && (i+1 == len(source) || source[i+1] != '\n') {
			lines = append(lines, i+1)
		}
	}
	starts := make([]int, len(nodes)+1)
	for i, entry := range sequence.Entries {
		starts[i] = lines[entry.GetToken().Position.Line-1]
	}
	starts[len(nodes)] = len(source)
	offsets := make([]int, len(fragments)+1)
	for i, fragment := range fragments {
		offsets[i+1] = offsets[i] + len(fragment)
	}
	for i := range list.slots {
		slot := &list.slots[i]
		if slot.Before < 0 || slot.Before > len(fragments) {
			slot.err = fmt.Errorf("invalid fragment %d", slot.Before)
			continue
		}
		at := offsets[slot.Before]
		position, ok := slices.BinarySearch(starts, at)
		switch {
		case at == 0:
			position = 0
		case source[at-1] != '\n':
			slot.err = errors.New("not at a line boundary")
		case !ok:
			slot.err = errors.New("not between complete steps")
		}
		slot.Before = position
	}
	var decoded []map[string]any
	if len(nodes) > 0 && len(ast.Filter(ast.AliasType, &sequence)) == 0 {
		if err := yaml.NodeToValue(&sequence, &decoded); err != nil {
			return List{err: err}
		}
	}
	list.steps = make([]step, 0, len(nodes))
	for i, node := range nodes {
		begin := starts[i]
		if i == 0 {
			begin = 0
		}
		legacy := parseFields(source, lines, node, begin, starts[i+1])
		var fields map[string]any
		if decoded != nil {
			fields = decoded[i]
		} else {
			fields = legacy.indexFields()
		}
		if decoded != nil && len(ast.Filter(ast.AnchorType, node)) == 0 {
			legacy.node = nil
		}
		list.steps = append(list.steps, step{legacy: legacy, fields: fields})
	}
	// Duplicate diagnostics historically cover only fragment leaders. Do not
	// start rejecting repeated names inside a multi-step producer block.
	for i, fragment := range fragments {
		if len(nodes) == 0 {
			break
		}
		pos, ok := slices.BinarySearch(starts, offsets[i])
		if !ok || pos == len(nodes) {
			pos = max(0, pos-1)
		}
		s := list.steps[pos].legacy
		s.fragmentCount++
		if strings.HasPrefix(strings.TrimSpace(fragment), "-") {
			s.diagnosticName = ExtractStepName(fragment)
		}
	}
	if meta.CheckoutFragments {
		for i, fragment := range fragments {
			if fragment == "" {
				continue
			}
			at, ok := slices.BinarySearch(starts, offsets[i])
			if !ok || at == len(nodes) {
				return List{err: fmt.Errorf("no checkout at fragment %d", i)}
			}
			list.steps[at].checkout = true
		}
	}
	for _, origin := range meta.Checkouts {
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
	for _, token := range meta.Tokens {
		if err := list.attachToken(token, offsets, starts); err != nil {
			return List{err: err}
		}
	}
	return list
}

func mapping(node ast.Node) *ast.MappingNode {
	if anchor, ok := node.(*ast.AnchorNode); ok {
		node = anchor.Value
	}
	m, _ := node.(*ast.MappingNode)
	return m
}

func (s *legacyStep) indexFields() map[string]any {
	fields := make(map[string]any)
	if m := mapping(s.node); m != nil {
		for _, pair := range m.Values {
			key := pair.Key.GetToken().Value
			if key == "with" {
				if inputs := mapping(pair.Value); inputs != nil {
					values := make(map[string]any)
					for _, input := range inputs.Values {
						values[input.Key.GetToken().Value] = input.Value.GetToken().Value
					}
					fields[key] = values
				}
			} else {
				fields[key] = pair.Value.GetToken().Value
			}
		}
	}
	return fields
}

func parseFields(source string, lines []int, node ast.Node, begin, end int) *legacyStep {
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

type EnvEntry struct{ Key, Value, Before string }

func (job *List) FillEnv(slotName string, entry EnvEntry, missingStep, missingEnv error) error {
	at := job.Position(slotName)
	if at < 0 || at >= job.Len() {
		return missingStep
	}
	s := &job.steps[at]
	if s.legacy == nil {
		return missingEnv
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
