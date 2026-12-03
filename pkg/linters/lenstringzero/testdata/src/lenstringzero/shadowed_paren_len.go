package lenstringzero

func goodShadowedParenLen(s string) bool {
	len := func(x string) int { return 0 }
	return (len)(s) == 0
}
