package regexpmatchstringinfunction

import "regexp"

const constPattern = `^\d+$`

var packageLevelMatch, _ = regexp.MatchString(`^a+$`, "aaa") // not flagged: package scope

var hoisted = regexp.MustCompile(`^[a-z]+$`)

// flagged: constant pattern.
func BadMatchString(s string) bool {
	ok, _ := regexp.MatchString(`^[a-z]+$`, s) // want `regexp match with constant pattern recompiles it on every call`
	return ok
}

// flagged: constant identifier pattern.
func BadConstIdent(s string) bool {
	ok, _ := regexp.MatchString(constPattern, s) // want `regexp match with constant pattern recompiles it on every call`
	return ok
}

// flagged: regexp.Match with constant pattern.
func BadMatch(b []byte) bool {
	ok, _ := regexp.Match(`^x`, b) // want `regexp match with constant pattern recompiles it on every call`
	return ok
}

// flagged: inside function literal.
var _ = func(s string) bool {
	ok, _ := regexp.MatchString(`y`, s) // want `regexp match with constant pattern recompiles it on every call`
	return ok
}

// not flagged: dynamic pattern (variable).
func DynamicVar(p, s string) bool {
	ok, _ := regexp.MatchString(p, s)
	return ok
}

// not flagged: dynamic pattern (concatenation).
func DynamicConcat(p, s string) bool {
	ok, _ := regexp.MatchString("^"+p+"$", s)
	return ok
}

// not flagged: method on *regexp.Regexp.
func MethodCall(s string) bool {
	return hoisted.MatchString(s)
}

// not flagged: suppressed.
func Suppressed(s string) bool {
	ok, _ := regexp.MatchString(`^z`, s) //nolint:regexpmatchstringinfunction
	return ok
}
