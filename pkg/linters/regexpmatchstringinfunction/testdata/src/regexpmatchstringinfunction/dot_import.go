package regexpmatchstringinfunction

import . "regexp"

// not flagged: dot-import calls are bare identifiers (known limitation shared
// with regexpcompileinfunction).
func DotImportMatch(s string) bool {
	ok, _ := MatchString(`^[a-z]+$`, s)
	return ok
}
