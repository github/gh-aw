package jobsteps

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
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
	fields []field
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
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(source), &doc); err != nil {
		return List{err: err}
	}
	var nodes []*yaml.Node
	if len(doc.Content) != 0 {
		if doc.Content[0].Kind != yaml.SequenceNode {
			return List{err: errors.New("expected a sequence of complete legacy steps")}
		}
		nodes = doc.Content[0].Content
	}
	lines := []int{0}
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' || source[i] == '\r' && (i+1 == len(source) || source[i+1] != '\n') {
			lines = append(lines, i+1)
		}
	}
	starts := make([]int, len(nodes)+1)
	for i, node := range nodes {
		starts[i] = lines[node.Line-1]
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
	for i, node := range nodes {
		var fields map[string]any
		if err := node.Decode(&fields); err != nil {
			return List{err: err}
		}
		begin := starts[i]
		if i == 0 {
			begin = 0
		}
		legacy := parseFields(source, lines, node, begin, starts[i+1])
		list.steps = append(list.steps, step{legacy: legacy, fields: fields})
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

func parseFields(source string, lines []int, node *yaml.Node, begin, end int) *legacyStep {
	s := &legacyStep{}
	last := begin
	add := func(key, value *yaml.Node, env bool) {
		at := lines[key.Line-1]
		if len(s.fields) != 0 {
			if at <= last {
				return
			}
			s.fields[len(s.fields)-1].suffix = source[last:at]
			begin = at
		}
		f := field{key: key.Value, env: env}
		last = at
		if value.Kind == yaml.ScalarNode && value.Line == key.Line {
			start := at + value.Column - 1
			spelling := value.Value
			if value.Style == yaml.SingleQuotedStyle {
				spelling = "'" + strings.ReplaceAll(spelling, "'", "''") + "'"
			}
			if start <= end && strings.HasPrefix(source[start:end], spelling) {
				f.prefix, f.value = source[begin:start], spelling
				last = start + len(spelling)
			}
		}
		if last == at {
			last = begin
		}
		s.fields = append(s.fields, f)
	}
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		add(key, value, false)
		if key.Value == "env" && value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0 {
			for j := 0; j < len(value.Content); j += 2 {
				add(value.Content[j], value.Content[j+1], true)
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
