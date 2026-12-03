package lenstringzero

func parenCall(s string) bool {
	return (len(s)) == 0 // want `use s == "" to check for empty string instead of \(len\(s\)\) == 0`
}

func parenCallee(s string) bool {
	return (len)(s) != 0 // want `use s != "" to check for non-empty string instead of \(len\)\(s\) != 0`
}

func parenCallFlipped(s string) bool {
	return 0 < (len(s)) // want `use s != "" to check for non-empty string instead of \(len\(s\)\) > 0`
}
