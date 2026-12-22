package jobsteps

import (
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
)

type TokenPosition struct {
	Fragment, Offset int
}

type tokenMint struct {
	TokenPosition
	reserved     bool
	federatedRef string
}

type TokenField struct {
	TokenPosition
	Fallback, Minted string
}

// Legacy producers supply both multi-step blocks and individual lines. Inspect
// only candidate action steps as they enter the job, never the assembled job.
func acceptedTokenMints(steps []string, at int) ([]tokenMint, error) {
	if !slices.ContainsFunc(steps, func(s string) bool {
		return strings.Contains(s, "actions/create-github-app-token@")
	}) {
		return nil, nil
	}
	var mints []tokenMint
	var step strings.Builder
	var start TokenPosition
	accept := func() error {
		if !strings.Contains(step.String(), "actions/create-github-app-token@") {
			return nil
		}
		// Inspect syntax only: aliases may refer to earlier steps outside this block.
		sequence, err := parseLegacyStepSequence([]string{step.String()})
		if err != nil || sequence == nil {
			return err
		}
		for _, node := range sequence.Values {
			uses, ok := mintField(node, "uses").(*ast.StringNode)
			if !ok || !strings.HasPrefix(uses.Value, "actions/create-github-app-token@") {
				continue
			}
			id, _ := mintField(node, "id").(*ast.StringNode)
			mint := tokenMint{TokenPosition: start, reserved: id != nil && id.Value == "create-token"}
			with := mintField(node, "with")
			if mintField(with, "client-id") != nil && mintField(with, "private-key") == nil && mintField(with, "skip-token-revoke") != nil {
				mint.federatedRef = uses.Value
			}
			if mint.reserved || mint.federatedRef != "" {
				mints = append(mints, mint)
			}
		}
		return nil
	}
	for i, fragment := range steps {
		offset := 0
		for line := range strings.SplitAfterSeq(fragment, "\n") {
			if strings.HasPrefix(line, "      - ") {
				if err := accept(); err != nil {
					return nil, err
				}
				step.Reset()
				start = TokenPosition{at + i, offset}
			}
			step.WriteString(line)
			offset += len(line)
		}
	}
	err := accept()
	return mints, err
}

func (p TokenPosition) before(other TokenPosition) bool {
	return p.Fragment < other.Fragment || p.Fragment == other.Fragment && p.Offset < other.Offset
}

func mintField(node ast.Node, key string) ast.Node {
	if anchor, ok := node.(*ast.AnchorNode); ok {
		node = anchor.Value
	}
	if mapping, ok := node.(*ast.MappingNode); ok {
		for _, field := range mapping.Values {
			if field.Key.GetToken().Value == key {
				if anchor, ok := field.Value.(*ast.AnchorNode); ok {
					return anchor.Value
				}
				return field.Value
			}
		}
	}
	return nil
}

func (job *List) IndexMints() error {
	mints, err := acceptedTokenMints(job.fragments, 0)
	if err != nil {
		return err
	}
	job.tokenMints = mints
	return nil
}

// AppendWithTokens binds fields only to the producer's new fragment.
func (job *List) AppendWithTokens(fragment string, fields []TokenField) {
	for _, field := range fields {
		field.Fragment = len(job.fragments)
		job.tokenFields = append(job.tokenFields, field)
	}
	job.Append(fragment)
}

func (job *List) HasFederatedMint(refs []string) bool {
	return slices.ContainsFunc(job.tokenMints, func(mint tokenMint) bool {
		return mint.federatedRef != "" && slices.Contains(refs, mint.federatedRef)
	})
}

func (job *List) BindTokens(name string) (bool, error) {
	first := TokenPosition{Fragment: len(job.fragments)}
	for _, mint := range job.tokenMints {
		if mint.reserved && mint.before(first) {
			first = mint.TokenPosition
		}
	}
	if first.Fragment == len(job.fragments) {
		return false, nil
	}
	// Fill from the end so earlier offsets remain valid.
	for _, field := range slices.Backward(job.tokenFields) {
		if !first.before(field.TokenPosition) {
			continue
		}
		if field.Fragment < 0 || field.Fragment >= len(job.fragments) {
			return false, fmt.Errorf("compiler bug: job %q has %d fragments, missing token fragment %d at offset %d; please report this issue", name, len(job.fragments), field.Fragment, field.Offset)
		}
		block := job.fragments[field.Fragment]
		if field.Offset < 0 || field.Offset > len(block) || !strings.HasPrefix(block[field.Offset:], field.Fallback) {
			return false, fmt.Errorf("compiler bug: job %q expected default token field %q in fragment %d at offset %d; please report this issue", name, field.Fallback, field.Fragment, field.Offset)
		}
		job.fragments[field.Fragment] = block[:field.Offset] + field.Minted + block[field.Offset+len(field.Fallback):]
	}
	job.tokenFields = nil
	return true, nil
}
