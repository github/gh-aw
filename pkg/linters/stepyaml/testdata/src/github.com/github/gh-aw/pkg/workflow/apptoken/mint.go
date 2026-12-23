package apptoken

func Render() string {
	return "      - name: Token\n" // want "instead of YAML: step apptoken/mint.go"
}
