package regexpmatchstringinfunction

import (
	"fmt"
	"regexp"
)

const pattern = "^prefix"

var _, _ = regexp.MatchString("package", "package")
var _, _ = regexp.Match("package", []byte("package"))
var compiled = regexp.MustCompile(pattern)
var closure = func(s string) {
	_, _ = regexp.MatchString("closure", s) // want `regexp match with constant pattern inside function recompiles the pattern`
}

func match(s, dynamic string, b []byte) {
	_, _ = regexp.MatchString("literal", s)   // want `regexp match with constant pattern inside function recompiles the pattern`
	_, _ = regexp.Match(pattern+"suffix", b)  // want `regexp match with constant pattern inside function recompiles the pattern`
	_, _ = (regexp.MatchString)((pattern), s) // want `regexp match with constant pattern inside function recompiles the pattern`
	for range b {
		_, _ = regexp.Match("loop", b) // want `regexp match with constant pattern inside function recompiles the pattern`
	}
	func() {
		_, _ = regexp.MatchString("nested", s) // want `regexp match with constant pattern inside function recompiles the pattern`
	}()
	_, _ = regexp.MatchString(dynamic, s)
	_, _ = regexp.Match(pattern+dynamic, b)
	_, _ = regexp.MatchString(fmt.Sprintf("%s", pattern), s)
	_ = compiled.MatchString(s)
	_ = compiled.Match(b)
	//nolint:regexpmatchstringinfunction
	_, _ = regexp.MatchString("suppressed", s)
	_, _ = regexp.Match("suppressed", b) //nolint:regexpmatchstringinfunction
}

type customRegexp struct{}

func (customRegexp) MatchString(_, _ string) (bool, error)  { return false, nil }
func (customRegexp) Match(_ string, _ []byte) (bool, error) { return false, nil }

func shadowed() {
	regexp := customRegexp{}
	_, _ = regexp.MatchString("pattern", "input")
	_, _ = regexp.Match("pattern", nil)
}
