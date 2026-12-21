//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOracleCommandAnswersShapes(t *testing.T) {
	cmd := OracleCommand()
	var out bytes.Buffer
	cmd.SetIn(strings.NewReader(`{"cases":[{"op":"shapes","input":null}]}`))
	cmd.SetOut(&out)
	cmd.SetArgs(nil)
	require.NoError(t, cmd.Execute())
	var response struct {
		OK     bool `json:"ok"`
		Result struct {
			Results []struct {
				OK bool `json:"ok"`
			} `json:"results"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &response))
	require.True(t, response.OK)
	require.Len(t, response.Result.Results, 1)
	require.True(t, response.Result.Results[0].OK)
}
