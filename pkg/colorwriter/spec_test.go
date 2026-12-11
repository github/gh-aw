//go:build !integration

package colorwriter_test

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/colorwriter"
)

// TestSpec_PublicAPI_New validates the writer-wrapping behavior documented in the package README.
func TestSpec_PublicAPI_New(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		environ []string
		input   string
		want    string
	}{
		{name: "NO_COLOR strips ANSI", environ: []string{"NO_COLOR=1"}, input: "\x1b[31mdocumented output\x1b[0m", want: "documented output"},
		{name: "color terminal environment", environ: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}, input: "documented output", want: "documented output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var destination bytes.Buffer
			writer := colorwriter.New(&destination, tt.environ)
			require.NotNil(t, writer, "New should return a usable io.Writer")
			want := tt.want
			if runtime.GOOS == "js" || runtime.GOARCH == "wasm" {
				assert.Same(t, &destination, writer, "the README's wasm variant should return the original writer")
				want = tt.input
			}
			_, err := io.WriteString(writer, tt.input)
			require.NoError(t, err, "the color-profile-aware writer should accept writes")
			assert.Equal(t, want, destination.String(), "writes should follow the README's platform-specific color behavior")
		})
	}
}

// TestSpec_PublicAPI_Stderr validates the documented convenience helper.
func TestSpec_PublicAPI_Stderr(t *testing.T) {
	writer := colorwriter.Stderr()
	require.NotNil(t, writer, "Stderr should return a writer")
	assert.Implements(t, (*io.Writer)(nil), writer, "Stderr should return the documented io.Writer type")
	if runtime.GOOS == "js" || runtime.GOARCH == "wasm" {
		assert.Same(t, os.Stderr, writer, "the README's wasm variant should return os.Stderr directly")
	}
}

// TestSpec_PublicAPI_Degrade validates the README's NO_COLOR example and wasm variant.
func TestSpec_PublicAPI_Degrade(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "documented ANSI warning", input: "\x1b[31mwarning\x1b[0m", want: "warning"},
		{name: "plain text remains plain", input: "warning", want: "warning"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := colorwriter.Degrade(tt.input, []string{"NO_COLOR=1", "TERM=xterm-256color"})
			want := tt.want
			if runtime.GOOS == "js" || runtime.GOARCH == "wasm" {
				want = tt.input
			}
			assert.Equal(t, want, got, "Degrade should strip ANSI with NO_COLOR on native builds and preserve the input on wasm")
		})
	}
}

// SPEC_AMBIGUITY: The README does not define exact degradation results for
// COLORTERM or terminal-capability combinations, so they are not asserted.
