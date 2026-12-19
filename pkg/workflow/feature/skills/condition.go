package skills

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

// Condition carries only boolean operators and static assignment comparisons.
// Neither Actions nor JavaScript evaluates the authored expression as code.
type Condition struct {
	Op         string       `json:"op"`
	Experiment string       `json:"experiment,omitempty"`
	Variant    string       `json:"variant,omitempty"`
	Args       []*Condition `json:"args,omitempty"`
}

func decodeCondition(value any) (*Condition, error) {
	switch v := value.(type) {
	case bool:
		return &Condition{Op: strconv.FormatBool(v)}, nil
	case string:
		if expr, ok := actionslanguageservice.WrappedExpression(v); ok {
			return booleanCondition(expr)
		}
	}
	return nil, errors.New("expected a boolean or a single expression such as ${{ experiments.review == 'treatment' }}")
}

func booleanCondition(expr *actionslanguageservice.Expression) (*Condition, error) {
	if expr.Kind == "group" {
		return booleanCondition(expr.Child(0))
	}
	op := expr.Token.Kind
	switch op {
	case "true", "false":
		return &Condition{Op: op}, nil
	case "!", "&&", "||":
		result := &Condition{Op: op}
		for _, child := range expr.Children {
			arg, err := booleanCondition(child)
			if err != nil {
				return nil, err
			}
			result.Args = append(result.Args, arg)
		}
		return result, nil
	case "==", "!=":
		left, right := expr.Child(0), expr.Child(1)
		for left.Kind == "group" {
			left = left.Child(0)
		}
		for right.Kind == "group" {
			right = right.Child(0)
		}
		if left.Token.Kind == "string" {
			left, right = right, left
		}
		ref, ok := actionslanguageservice.Reference(left)
		variant, literal := right.Token.Value.(string)
		if ok && len(ref) == 2 && ref[0] == "experiments" && right.Token.Kind == "string" && literal && variant != "" {
			return &Condition{Op: op, Experiment: ref[1], Variant: variant}, nil
		}
	}
	return nil, errors.New("expected a boolean comparison such as experiments.review == 'treatment'; supported operators: ==, !=, !, &&, ||")
}

func (c *Condition) validate(variants map[string][]string) error {
	if c.Op == "==" || c.Op == "!=" {
		values, ok := variants[c.Experiment]
		if !ok {
			return fmt.Errorf("undeclared experiment %q", c.Experiment)
		}
		if !slices.Contains(values, c.Variant) {
			return fmt.Errorf("unknown variant %q for experiments.%s", c.Variant, c.Experiment)
		}
	}
	for _, arg := range c.Args {
		if err := arg.validate(variants); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) ValidateConditions(variants map[string][]string) error {
	for i, ref := range c.References {
		if ref.Enabled != nil {
			if err := ref.Enabled.validate(variants); err != nil {
				return fmt.Errorf("skills[%d].enabled: %w", i, err)
			}
		}
	}
	return nil
}
