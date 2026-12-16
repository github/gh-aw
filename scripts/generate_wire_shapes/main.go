// Package main generates the wire-record field sets read by actions/setup/js.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/github/gh-aw/pkg/cli"
)

const schemaPath = "actions/setup/js/wire_shapes.schema.json"

func main() {
	data, err := cli.GenerateWireShapesSchema()
	if err == nil {
		err = os.WriteFile(filepath.FromSlash(schemaPath), data, 0644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
