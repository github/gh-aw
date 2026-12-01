package coverage

import "regexp"

func examples(s string) {
	_, _ = regexp.MatchString("pattern", s) // want `regexp match with constant pattern inside function recompiles the pattern`
	_, _ = regexp.MatchString("pattern", s)
}
