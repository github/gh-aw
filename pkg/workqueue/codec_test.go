package workqueue

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

func TestCodecMarshalJSON(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value any
		want  string
	}{
		{"html characters stay raw", "<a>&</a>", `"<a>&</a>"`},
		{"line separators and DEL stay raw", "a\u2028b\u2029c\x7f", "\"a\u2028b\u2029c\x7f\""},
		{"escaped backslash before u2028 text", `\u2028`, `"\\u2028"`},
		{"C0 controls escaped", "\x01\n\t", `"\u0001\n\t"`},
		{"keys sort by UTF-8 bytes", map[string]any{"\U00010000": 1, "\uE000": 2, "\uFFFF": 3, "b": 4, "a": 5},
			"{\"a\":5,\"b\":4,\"\uE000\":2,\"\uFFFF\":3,\"\U00010000\":1}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := protocol.MarshalJSON(tc.value)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}
}

func TestCodecCanonicalGenericNested(t *testing.T) {
	t.Parallel()
	got, err := protocol.CanonicalGeneric(map[string]any{"z": []any{map[string]any{"y": "\u2028", "x": true}}, "a": nil})
	require.NoError(t, err)
	require.Equal(t, "{\"a\":null,\"z\":[{\"x\":true,\"y\":\"\u2028\"}]}", string(got)) //nolint:testifylint // byte-exact canonical form, not JSON equivalence
}

func TestCodecDecodeStrict(t *testing.T) {
	t.Parallel()
	// Depth counts the scalar inside depth arrays: the root is depth 0.
	nested := func(depth int) string { return strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth) }
	array := func(n int) string { return "[" + strings.TrimSuffix(strings.Repeat("0,", n), ",") + "]" }
	cases := []struct {
		name  string
		input string
		code  string
	}{
		{"duplicate key", `{"a":1,"a":2}`, "duplicate_key"},
		{"depth 64 allowed", nested(64), ""},
		{"depth 65 rejected", nested(65), "resource_limit"},
		{"16384 members allowed", array(16384), ""},
		{"16385 members rejected", array(16385), "resource_limit"},
		{"negative zero", `-0`, "noncanonical_number"},
		{"decimal fraction", `1.0`, "noncanonical_number"},
		{"exponent", `1e3`, "noncanonical_number"},
		{"2^53", `9007199254740992`, "noncanonical_number"},
		{"2^53-1 allowed", `9007199254740991`, ""},
		{"lone surrogate", `"\ud800"`, "invalid_unicode"},
		{"invalid UTF-8", "\"\xff\"", "invalid_utf8"},
		{"trailing data", `{} {}`, "codec_invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := protocol.DecodeStrict([]byte(tc.input))
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			requireCode(t, err, tc.code)
		})
	}
}
