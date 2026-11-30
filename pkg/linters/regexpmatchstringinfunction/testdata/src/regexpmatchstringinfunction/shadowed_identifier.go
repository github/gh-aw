package regexpmatchstringinfunction

type customRegexp struct{}

func (customRegexp) MatchString(_ string, _ string) (bool, error) { return false, nil }

// not flagged: local variable named "regexp" is not the stdlib package.
func ShadowedRegexp(s string) bool {
	regexp := customRegexp{}
	ok, _ := regexp.MatchString(`^[a-z]+$`, s)
	return ok
}
