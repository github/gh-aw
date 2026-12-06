package bom

import (
	"testing"

	"github.com/stretchr/testify/require"
)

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

func TestCanonicalizeJSONRejectsInvalidOrAmbiguousInput(t *testing.T) {
	for _, input := range [][]byte{
		[]byte(`{"key":1,"key":2}`),
		[]byte(`"\ud800"`),
		[]byte(`"\udc00"`),
		[]byte(`1e400`),
		[]byte(`{} []`),
	} {
		t.Run(string(input), func(t *testing.T) {
			_, err := canonicalizeJSON(input)
			require.Error(t, err)
		})
	}
}
