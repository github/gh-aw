package workflow

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The range is half-open and follows the step fragments through job assembly.
type checkoutStepRange struct {
	start, end stepFragmentPosition
}

type stepFragmentPosition struct {
	fragment, line int // Zero-based line within the fragment.
}

func (job *Job) appendOwnedCheckoutSteps(steps []string) {
	if len(steps) == 0 {
		return
	}
	start := len(job.Steps)
	job.Steps = append(job.Steps, steps...)
	job.checkoutStepRanges = append(job.checkoutStepRanges, checkoutStepRange{
		start: stepFragmentPosition{fragment: start},
		end:   stepFragmentPosition{fragment: len(job.Steps)},
	})
}

func writeOwnedCheckoutSteps(out *strings.Builder, steps []string, origins *[]checkoutStepRange) {
	start := out.Len()
	for _, step := range steps {
		out.WriteString(step)
	}
	if origins != nil && start < out.Len() {
		content := out.String()
		firstLine := strings.Count(content[:start], "\n")
		*origins = append(*origins, checkoutStepRange{
			start: stepFragmentPosition{line: firstLine},
			end:   stepFragmentPosition{line: firstLine + strings.Count(content[start:], "\n")},
		})
	}
}

// Resolve fragment positions to step ordinals from the assembled job's syntax.
// Ownership comes only from the generator ranges, not the contents of a step.
func (job *Job) indexCheckoutOrigins() error {
	if len(job.checkoutStepRanges) == 0 {
		return nil
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(job.Steps, "")), &document); err != nil {
		return fmt.Errorf("indexing checkout origins in job %q: %w", job.Name, err)
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.SequenceNode { //nolint:uncheckedsliceindex // The length check precedes the access.
		return fmt.Errorf("indexing checkout origins in job %q: expected a steps sequence", job.Name)
	}
	steps := document.Content[0].Content //nolint:uncheckedsliceindex // The length was checked above.
	job.checkoutOrigins = make([]bool, len(steps))
	fragmentLines := make([]int, 1, len(job.Steps)+1)
	fragmentLines[0] = 1
	for _, fragment := range job.Steps {
		fragmentLines = append(fragmentLines, fragmentLines[len(fragmentLines)-1]+strings.Count(fragment, "\n"))
	}
	ordinal := 0
	for _, owned := range job.checkoutStepRanges {
		if owned.start.fragment < 0 || owned.start.fragment >= len(job.Steps) ||
			owned.end.fragment < owned.start.fragment || owned.end.fragment > len(job.Steps) {
			return fmt.Errorf("indexing checkout origins in job %q: invalid generator fragment range", job.Name)
		}
		start := fragmentLines[owned.start.fragment] + owned.start.line //nolint:uncheckedsliceindex // The fragment range is checked above.
		end := fragmentLines[owned.end.fragment] + owned.end.line       //nolint:uncheckedsliceindex // The fragment range is checked above.
		for ; ordinal < len(steps); ordinal++ {
			line := steps[ordinal].Line //nolint:uncheckedsliceindex // The loop bounds check ordinal.
			if line >= end {
				break
			}
			job.checkoutOrigins[ordinal] = line >= start
		}
	}
	return nil
}
