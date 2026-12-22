//go:build !integration

package workflowyaml

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFormatWorkflowSteps(t *testing.T) {
	header := `jobs:
  build:
    runs-on: windows-latest
    env:
      JOB: 30
    steps:
      # zizmor: ignore[example]
`
	script := "        run: | # keep\n          echo hi\n             \n          echo done\n"
	input := header + `      - id: build
` + script + `        name: "Build"
        shell: bash
        if: ${{ !cancelled() }}
        env:
          Z: 30
          # keep this
          A: "${{ github.ref }}"
          BODY: "run ${{ github.run_id }}\n\nDetails"
      - uses: example/action@v1 # pin
        with:
          count: "30"
          # label
          label: "normal"
        env:
          TEST: false
`
	want := header + `      - name: Build
        id: build
        if: "!cancelled()"
        env:
          Z: "30"
          # keep this
          A: ${{ github.ref }}
          BODY: "run ${{ github.run_id }}\n\nDetails"
        shell: bash
` + script + `      - uses: example/action@v1 # pin
        env:
          TEST: "false"
        with:
          count: "30"
          # label
          label: normal
`
	got, err := FormatWorkflow(input, "")
	require.NoError(t, err)
	require.Equal(t, want, got)
	again, err := FormatWorkflow(got, "")
	require.NoError(t, err)
	require.Equal(t, got, again)
}
