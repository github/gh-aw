package regexpmatchstringinfunction

import re "regexp"

// flagged: aliased import must not cause a false negative.
func AliasMatch(s string) bool {
	ok, _ := re.MatchString(`^[a-z]+$`, s) // want `regexp match with constant pattern recompiles it on every call`
	return ok
}
