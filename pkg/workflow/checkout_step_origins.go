package workflow

import (
	"fmt"
	"strings"
)

type stepFragmentPosition struct {
	fragment, line int // Zero-based line within the fragment.
}

func (job *Job) appendOwnedCheckoutSteps(steps []string) {
	for _, step := range steps {
		if step != "" {
			job.checkoutStepStarts = append(job.checkoutStepStarts, stepFragmentPosition{fragment: len(job.Steps)})
			job.Steps = append(job.Steps, step)
		}
	}
}

func writeOwnedCheckoutSteps(out *strings.Builder, steps []string, origins *[]stepFragmentPosition) {
	line := 0
	if origins != nil && len(steps) > 0 {
		line = strings.Count(out.String(), "\n")
	}
	for _, step := range steps {
		if origins != nil && step != "" {
			*origins = append(*origins, stepFragmentPosition{line: line})
			line += strings.Count(step, "\n")
		}
		out.WriteString(step)
	}
}

// Resolve fragment positions to step ordinals from the assembled job's syntax.
// Only the recorded step starts count, even if a fragment spans more YAML steps.
func (job *Job) indexCheckoutOrigins() error {
	if len(job.checkoutStepStarts) == 0 {
		return nil
	}
	sequence, err := parseLegacyStepSequence(job.Steps)
	if err != nil {
		return fmt.Errorf("indexing checkout origins in job %q: %w", job.Name, err)
	}
	if sequence == nil {
		return fmt.Errorf("indexing checkout origins in job %q: expected a steps sequence", job.Name)
	}
	steps := sequence.Entries
	job.checkoutOrigins = make([]int, len(steps))
	fragmentLines := make([]int, 1, len(job.Steps)+1)
	fragmentLines[0] = 1
	for _, fragment := range job.Steps {
		fragmentLines = append(fragmentLines, fragmentLines[len(fragmentLines)-1]+strings.Count(fragment, "\n"))
	}
	ordinals := make(map[int]int, len(steps))
	for i, step := range steps {
		ordinals[step.GetToken().Position.Line] = i
	}
	for _, start := range job.checkoutStepStarts {
		if start.fragment < 0 || start.fragment >= len(job.Steps) {
			return fmt.Errorf("indexing checkout origins in job %q: invalid generator fragment", job.Name)
		}
		line := fragmentLines[start.fragment] + start.line //nolint:uncheckedsliceindex // The fragment index is checked above.
		ordinal, ok := ordinals[line]
		if !ok {
			return fmt.Errorf("indexing checkout origins in job %q: no step at generated line %d", job.Name, line)
		}
		job.checkoutOrigins[ordinal] = line
	}
	return nil
}
