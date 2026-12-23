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
          count: '30'
          # label
          label: "normal"
        env:
          TEST: false
          PATH_LABEL: 'C:\it''s "here" 🔒' # keep
          OWNER: 'James''
            report'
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
          PATH_LABEL: "C:\\it's \"here\" 🔒" # keep
          OWNER: 'James''
            report'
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

func TestFormatWorkflowPreservesStepSources(t *testing.T) {
	input := `jobs:
  build:
    steps:
      - name: Shared
        uses: example/action@v1
        with: &inputs
          KEY: shared
        env: *inputs
      - working-directory: src
        run: |+
          echo done

      - uses: example/action@v1
        with:
          label: example
        env:
          MESSAGE: |+
            hello

      - name: Empty
        env:
          EMPTY:
          NEXT: value
        run: echo
`
	got, err := FormatWorkflow(input, "")
	require.NoError(t, err)
	require.Contains(t, got, "with: &inputs\n          KEY: shared\n        env: *inputs")
	require.Contains(t, got, "- run: |+\n          echo done\n\n        working-directory: src")
	require.Contains(t, got, "MESSAGE: |+\n            hello\n\n        with:")
	require.Contains(t, got, "EMPTY: \"\"\n          NEXT: \"value\"")
	again, err := FormatWorkflow(got, "")
	require.NoError(t, err)
	require.Equal(t, got, again)
}
