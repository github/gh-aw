package jobsteps

import (
	"strings"
)

type CheckoutStart struct {
	Fragment, Line int // Zero-based line within the fragment.
}

// goccy/go-yaml counts LF, CRLF, and bare CR as line breaks.
func LineBreaks(source string) int {
	return strings.Count(source, "\n") + strings.Count(source, "\r") - strings.Count(source, "\r\n")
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

func (job *List) CheckoutOrigins() []int {
	var origins []int
	for i, s := range job.steps {
		if s.checkout {
			if origins == nil {
				origins = make([]int, job.Len())
			}
			origins[i] = i + 1
		}
	}
	return origins
}
