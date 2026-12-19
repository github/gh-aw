//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestSafeOutputBlankOptionalFieldConformance(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("Node.js is required for safe-output conformance tests")
	}
	config, err := safeoutputs.GetValidationConfigJSONWithDataSchema(nil, nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	jsDir, err := filepath.Abs("../../actions/setup/js")
	if err != nil {
		t.Fatal(err)
	}
	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "blank_optional_field_conformance.cjs"))
	cmd.Dir = jsDir
	cmd.Env = append(os.Environ(), "GH_AW_VALIDATION_CONFIG="+config)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Blank optional field conformance failed: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
