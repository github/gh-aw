package jobsteps

import (
	"strings"
)

// goccy/go-yaml counts LF, CRLF, and bare CR as line breaks.
func LineBreaks(source string) int {
	return strings.Count(source, "\n") + strings.Count(source, "\r") - strings.Count(source, "\r\n")
}

func (job *List) HasCheckouts() bool {
	for _, s := range job.steps {
		if s.checkout {
			return true
		}
	}
	return false
}
