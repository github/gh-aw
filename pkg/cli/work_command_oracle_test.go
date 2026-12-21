//go:build !js && !wasm

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The oracle reads only stdin: it must answer outside any GitHub checkout,
// where repository inference would fail.
func TestWorkCommandOracleRunsOutsideARepository(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GH_REPO", "")
	t.Setenv("GH_HOST", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	command := NewWorkCommand()
	var output bytes.Buffer
	command.SetIn(strings.NewReader(`{"cases":[{"op":"shapes","input":null}]}`))
	command.SetOut(&output)
	command.SetErr(io.Discard)
	command.SetArgs([]string{"oracle"})
	require.NoError(t, command.Execute())

	var response struct {
		OK bool `json:"ok"`
	}
	require.NoError(t, json.Unmarshal(output.Bytes(), &response), output.String())
	require.True(t, response.OK, output.String())
}
