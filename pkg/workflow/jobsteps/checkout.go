package jobsteps

import (
	"fmt"
	"slices"
	"strings"
)

type CheckoutStart struct {
	Fragment, Line int // Zero-based line within the fragment.
}

// goccy/go-yaml counts LF, CRLF, and bare CR as line breaks.
func LineBreaks(source string) int {
	return strings.Count(source, "\n") + strings.Count(source, "\r") - strings.Count(source, "\r\n")
}

func (job *List) AppendCheckout(steps []string) {
	for _, step := range steps {
		if step != "" {
			job.checkoutStepStarts = append(job.checkoutStepStarts, CheckoutStart{Fragment: len(job.fragments)})
			job.fragments = append(job.fragments, step)
		}
	}
}

func WriteCheckout(out *strings.Builder, steps []string, origins *[]CheckoutStart) {
	line := 0
	if origins != nil && len(steps) > 0 {
		line = LineBreaks(out.String())
	}
	for _, step := range steps {
		if origins != nil && step != "" {
			*origins = append(*origins, CheckoutStart{Line: line})
			line += LineBreaks(step)
		}
		out.WriteString(step)
	}
}

// Resolve fragment positions to step ordinals from the assembled job's syntax.
// Only the recorded step starts count, even if a fragment spans more YAML steps.
func (job *List) IndexCheckoutOrigins(name string) error {
	if len(job.checkoutStepStarts) == 0 {
		return nil
	}
	sequence, err := parseLegacyStepSequence(job.fragments)
	if err != nil {
		return fmt.Errorf("indexing checkout origins in job %q: %w", name, err)
	}
	if sequence == nil {
		return fmt.Errorf("indexing checkout origins in job %q: expected a steps sequence", name)
	}
	steps := sequence.Entries
	job.checkoutOrigins = make([]int, len(steps))
	fragmentLines := make([]int, 1, len(job.fragments)+1)
	fragmentLines[0] = 1
	for _, fragment := range job.fragments {
		line := fragmentLines[len(fragmentLines)-1] + LineBreaks(fragment)
		if i := len(fragmentLines) - 2; i >= 0 && strings.HasSuffix(job.fragments[i], "\r") && strings.HasPrefix(fragment, "\n") { //nolint:uncheckedsliceindex // i is the preceding fragment.
			line--
		}
		fragmentLines = append(fragmentLines, line)
	}
	ordinals := make(map[int]int, len(steps))
	for i, step := range steps {
		ordinals[step.GetToken().Position.Line] = i
	}
	for _, start := range job.checkoutStepStarts {
		if start.Fragment < 0 || start.Fragment >= len(job.fragments) {
			return fmt.Errorf("indexing checkout origins in job %q: invalid generator fragment", name)
		}
		line := fragmentLines[start.Fragment] + start.Line //nolint:uncheckedsliceindex // The fragment index is checked above.
		ordinal, ok := ordinals[line]
		if !ok {
			return fmt.Errorf("indexing checkout origins in job %q: no step at generated line %d", name, line)
		}
		job.checkoutOrigins[ordinal] = line
	}
	return nil
}

func (job *List) CheckoutOrigins() []int { return slices.Clone(job.checkoutOrigins) }
func (job *List) HasCheckouts() bool     { return len(job.checkoutStepStarts) > 0 }
func (job *List) MarkCheckouts(starts []CheckoutStart) {
	job.checkoutStepStarts = append(job.checkoutStepStarts, starts...)
}
