package regexpmatchstringinfunction

import re "regexp"

func alias(s string, b []byte) {
	_, _ = re.MatchString("alias", s) // want `regexp match with constant pattern inside function recompiles the pattern`
	_, _ = re.Match("alias", b)       // want `regexp match with constant pattern inside function recompiles the pattern`
}
