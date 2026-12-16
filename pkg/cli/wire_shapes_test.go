//go:build !integration

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestWireShapesSchemaIsCurrent fails when a wire struct tag changed without
// regenerating the field sets that actions/setup/js reads.
func TestWireShapesSchemaIsCurrent(t *testing.T) {
	t.Parallel()

	expected, err := GenerateWireShapesSchema()
	if err != nil {
		t.Fatalf("generate wire shapes: %v", err)
	}
	path := filepath.Join("..", "..", "actions", "setup", "js", "wire_shapes.schema.json")
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !bytes.Equal(actual, expected) {
		t.Errorf("%s is stale; run make sync-wire-shapes", path)
	}
}
