//go:build js || wasm

package workflow

func validateNpxPackages(sink diagnosticSink, verbose bool, packages []string) error {
	return nil
}
