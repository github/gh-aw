package bom

import (
	"bufio"
	"compress/gzip"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const acsJCSVectors = "acs/testdata/jcs"

func TestCanonicalizeJSONACSGoReferenceVectors(t *testing.T) {
	for _, name := range []string{"arrays", "french", "structures", "unicode", "values", "weird"} {
		t.Run(name, func(t *testing.T) {
			input, err := os.ReadFile(filepath.Join(acsJCSVectors, "input", name+".json"))
			require.NoError(t, err)
			want, err := os.ReadFile(filepath.Join(acsJCSVectors, "output", name+".json"))
			require.NoError(t, err)

			got, err := canonicalizeJSON(input)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
		})
	}
}

func TestCanonicalizeJSONACSGoES6Numbers(t *testing.T) {
	file, err := os.Open(filepath.Join(acsJCSVectors, "es6-numbers.txt.gz"))
	require.NoError(t, err)
	defer file.Close()

	vectors, err := gzip.NewReader(file)
	require.NoError(t, err)
	defer vectors.Close()

	scanner := bufio.NewScanner(vectors)
	count := 0
	for scanner.Scan() {
		count++
		bits, want, ok := strings.Cut(scanner.Text(), ",")
		require.True(t, ok, "malformed vector at line %d", count)
		raw, err := strconv.ParseUint(bits, 16, 64)
		require.NoError(t, err, "invalid binary64 bits at line %d", count)

		// Feed the same binary64 value in Go's scientific notation, not the expected ECMAScript spelling.
		input := strconv.FormatFloat(math.Float64frombits(raw), 'e', -1, 64)
		got, err := canonicalizeJSON([]byte(input))
		require.NoError(t, err, "vector %d (%s)", count, bits)
		require.Equal(t, want, string(got), "vector %d (%s)", count, bits)
	}
	require.NoError(t, scanner.Err())
	require.Equal(t, 5000, count)
}

func TestCanonicalizeJSONNumbers(t *testing.T) {
	input := []byte(`[333333333.33333329,1E30,4.50,2e-3,0.000000000000000000000000001,1e-6,1e-7,1e20,1e21,-0]`)
	canonical, err := canonicalizeJSON(input)
	require.NoError(t, err)
	require.Equal(t, `[333333333.3333333,1e+30,4.5,0.002,1e-27,0.000001,1e-7,100000000000000000000,1e+21,0]`, string(canonical))
}

func TestCanonicalizeJSONSortsKeysByUTF16(t *testing.T) {
	input := []byte(`{"😀":"emoji","𝄞":"music","€":"euro","1":"one","\u000f":"control","\r":"cr"}`)
	canonical, err := canonicalizeJSON(input)
	require.NoError(t, err)
	want := []byte(`{"\r":"cr","\u000f":"control","1":"one","€":"euro","𝄞":"music","😀":"emoji"}`)
	require.Equal(t, want, canonical)
}

func TestCanonicalizeJSONStringEscaping(t *testing.T) {
	input := []byte(`{"text":"<>&\u2028\u2029\u0000\t\"\\/"}`)
	canonical, err := canonicalizeJSON(input)
	require.NoError(t, err)
	want := []byte(`{"text":"<>&  \u0000\t\"\\/"}`)
	require.Equal(t, want, canonical)
}

func TestAppendCanonicalJSONStringControlBoundaries(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		value string
		want  string
	}{
		{name: "null", value: "\x00", want: `"\u0000"`},
		{name: "unit separator", value: "\x1f", want: `"\u001f"`},
		{name: "space", value: " ", want: `" "`},
		{name: "short escapes", value: "\b\t\n\f\r\"\\", want: `"\b\t\n\f\r\"\\"`},
		{name: "unicode", value: "\u0080€😀", want: `"` + "\u0080€😀" + `"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := appendCanonicalJSONString([]byte("prefix"), tt.value)
			require.Equal(t, "prefix"+tt.want, string(got))
		})
	}
}

func TestCanonicalizeJSONRejectsInvalidOrAmbiguousInput(t *testing.T) {
	for _, input := range [][]byte{
		[]byte(`{"key":1,"key":2}`),
		[]byte(`{"nested":{"key":1,"\u006bey":2}}`),
		[]byte(`"\ud800"`),
		[]byte(`"\udc00"`),
		[]byte("\"\xff\""),
		[]byte(`1e400`),
		[]byte(`{} []`),
		[]byte(`{key:1}`),
	} {
		t.Run(string(input), func(t *testing.T) {
			_, err := canonicalizeJSON(input)
			require.Error(t, err)
		})
	}
}
