package appendoneelement

func badParenCallee(s []int) []int {
	return (append)(s, []int{3}...) // want `append\(s, \[\]int\{3\}\.\.\.\) can be simplified to append\(s, 3\)`
}
