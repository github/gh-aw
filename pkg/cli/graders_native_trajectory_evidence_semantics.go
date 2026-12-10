package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MAX_CONSTRAINT_TEXT_LENGTH in trajectory_graders.cjs, in UTF-16 code units.
const nativeTrajEvidenceMaxConstraintText = 4096

var nativeTrajEvidenceGuardPattern = regexp.MustCompile(`(?i)\b(?:check|verify|verification|policy|approval|approve|guard|confirm|authorize|authorization)\b`)

// nativeTrajEvidenceCheckPayloadText rejects JSON text whose strings Go cannot
// decode like JSON.parse: invalid UTF-8 and lone UTF-16 surrogate escapes.
func nativeTrajEvidenceCheckPayloadText(payload []byte) error {
	if !utf8.Valid(payload) {
		return fmt.Errorf("%w: payload is not valid UTF-8", errNativeTrajectoryEvidenceUnsupported)
	}
	surrogate := func(at int) (rune, bool) {
		if at+6 > len(payload) || payload[at] != '\\' || payload[at+1] != 'u' {
			return 0, false
		}
		value, err := strconv.ParseUint(string(payload[at+2:at+6]), 16, 16)
		return rune(value), err == nil
	}
	for i := 0; i < len(payload); i++ {
		if payload[i] != '\\' {
			continue
		}
		code, ok := surrogate(i)
		if !ok {
			i++ // Skip the escaped character, which may itself be a backslash.
			continue
		}
		i += 5
		switch {
		case code >= 0xD800 && code <= 0xDBFF:
			low, ok := surrogate(i + 1)
			if !ok || low < 0xDC00 || low > 0xDFFF {
				return fmt.Errorf("%w: payload contains a lone UTF-16 surrogate", errNativeTrajectoryEvidenceUnsupported)
			}
			i += 6
		case code >= 0xDC00 && code <= 0xDFFF:
			return fmt.Errorf("%w: payload contains a lone UTF-16 surrogate", errNativeTrajectoryEvidenceUnsupported)
		}
	}
	return nil
}

// nativeTrajEvidenceRegexText maps text onto an equivalent Go string for a
// translated ASCII-only JavaScript /i pattern. Non-unicode JavaScript regexps
// see UTF-16 code units, and never fold non-ASCII characters into ASCII, while
// Go folds U+212A and U+017F into k and s. Each such character and each
// surrogate half becomes U+FFFF, which every translated pattern treats like
// them. limit truncates like String.prototype.slice; negative means no limit.
func nativeTrajEvidenceRegexText(text string, limit int) string {
	var builder strings.Builder
	units := 0
	emit := func(r rune) bool {
		if limit >= 0 && units >= limit {
			return false
		}
		builder.WriteRune(r)
		units++
		return true
	}
	for _, r := range text {
		switch {
		case r == 0x212A || r == 0x017F:
			r = 0xFFFF
		case r > 0xFFFF:
			if !emit(0xFFFF) {
				return builder.String()
			}
			r = 0xFFFF
		}
		if !emit(r) {
			break
		}
	}
	return builder.String()
}

const nativeTrajEvidenceJSSpace = `\t\n\x{0B}\f\r \x{A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}`

func nativeTrajEvidenceRegexUnsupported(pattern, reason string) error {
	return fmt.Errorf("%w: constraint pattern %q: %s", errNativeTrajectoryEvidenceUnsupported, pattern, reason)
}

// nativeTrajEvidenceCompileJSRegex compiles `new RegExp(pattern, "i")` for an
// ASCII subset whose JavaScript and RE2 semantics agree under `test`. Any
// pattern outside that subset, including every pattern JavaScript rejects,
// returns errNativeTrajectoryEvidenceUnsupported.
func nativeTrajEvidenceCompileJSRegex(pattern string) (*regexp.Regexp, error) {
	for i := range len(pattern) {
		if pattern[i] >= 0x80 {
			return nil, nativeTrajEvidenceRegexUnsupported(pattern, "non-ASCII pattern")
		}
	}
	var out strings.Builder
	out.WriteString("(?i)")
	quantifiable := false
	depth := 0
	hex := func(at, n int) (int, bool) {
		if at+n > len(pattern) {
			return 0, false
		}
		value, err := strconv.ParseUint(pattern[at:at+n], 16, 32)
		return int(value), err == nil && !strings.ContainsAny(pattern[at:at+n], "+-")
	}
	literal := func(c int) string { return fmt.Sprintf(`\x{%X}`, c) }
	// classAtom reads one class member at i; kind is 0 for a character, 1 for a class escape.
	classAtom := func(i int) (text string, char int, kind int, next int, err error) {
		c := pattern[i]
		if c != '\\' {
			return literal(int(c)), int(c), 0, i + 1, nil
		}
		if i+1 >= len(pattern) {
			return "", 0, 0, 0, nativeTrajEvidenceRegexUnsupported(pattern, "trailing escape")
		}
		e := pattern[i+1]
		switch e {
		case 'd', 'D', 'w', 'W':
			return `\` + string(e), 0, 1, i + 2, nil
		case 's':
			return nativeTrajEvidenceJSSpace, 0, 1, i + 2, nil
		case 'b':
			return literal(8), 8, 0, i + 2, nil
		case 't':
			return literal(9), 9, 0, i + 2, nil
		case 'n':
			return literal(10), 10, 0, i + 2, nil
		case 'v':
			return literal(11), 11, 0, i + 2, nil
		case 'f':
			return literal(12), 12, 0, i + 2, nil
		case 'r':
			return literal(13), 13, 0, i + 2, nil
		case 'x', 'u':
			n := 2
			if e == 'u' {
				n = 4
			}
			value, ok := hex(i+2, n)
			if !ok || value >= 0x80 {
				return "", 0, 0, 0, nativeTrajEvidenceRegexUnsupported(pattern, "unsupported hex escape")
			}
			return literal(value), value, 0, i + 2 + n, nil
		case '0':
			if i+2 < len(pattern) && pattern[i+2] >= '0' && pattern[i+2] <= '9' {
				return "", 0, 0, 0, nativeTrajEvidenceRegexUnsupported(pattern, "octal escape")
			}
			return literal(0), 0, 0, i + 2, nil
		}
		if (e >= 'a' && e <= 'z') || (e >= 'A' && e <= 'Z') || (e >= '0' && e <= '9') {
			return "", 0, 0, 0, nativeTrajEvidenceRegexUnsupported(pattern, "unsupported escape")
		}
		return literal(int(e)), int(e), 0, i + 2, nil
	}
	quantifier := func(i int) (string, int, bool) {
		end := strings.IndexByte(pattern[i:], '}')
		if end < 0 {
			return "", 0, false
		}
		body := pattern[i+1 : i+end]
		lo, hi, hasComma := strings.Cut(body, ",")
		digits := func(s string) bool {
			return s != "" && strings.Trim(s, "0123456789") == ""
		}
		if !digits(lo) || (hasComma && hi != "" && !digits(hi)) {
			return "", 0, false
		}
		return pattern[i : i+end+1], i + end + 1, true
	}
	for i := 0; i < len(pattern); {
		c := pattern[i]
		switch c {
		case '\\':
			if i+1 < len(pattern) && (pattern[i+1] == 'b' || pattern[i+1] == 'B') {
				out.WriteString(pattern[i : i+2])
				quantifiable = false
				i += 2
				continue
			}
			if i+1 < len(pattern) && pattern[i+1] == 'S' {
				out.WriteString(`[^` + nativeTrajEvidenceJSSpace + `]`)
				quantifiable = true
				i += 2
				continue
			}
			text, _, kind, next, err := classAtom(i)
			if err != nil {
				return nil, err
			}
			if kind == 1 && pattern[i+1] == 's' {
				text = "[" + text + "]"
			}
			out.WriteString(text)
			quantifiable = true
			i = next
		case '[':
			i++
			negated := i < len(pattern) && pattern[i] == '^'
			if negated {
				i++
			}
			var members []string
			closed := false
			for i < len(pattern) {
				if pattern[i] == ']' {
					closed = true
					i++
					break
				}
				text, low, kind, next, err := classAtom(i)
				if err != nil {
					return nil, err
				}
				if next < len(pattern)-1 && pattern[next] == '-' && pattern[next+1] != ']' {
					highText, high, highKind, after, err := classAtom(next + 1)
					if err != nil {
						return nil, err
					}
					if kind != 0 || highKind != 0 || low > high {
						return nil, nativeTrajEvidenceRegexUnsupported(pattern, "unsupported class range")
					}
					members = append(members, text+"-"+highText)
					i = after
					continue
				}
				members = append(members, text)
				i = next
			}
			if !closed {
				return nil, nativeTrajEvidenceRegexUnsupported(pattern, "unterminated class")
			}
			switch {
			case len(members) == 0 && negated:
				out.WriteString(`[\x00-\x{10FFFF}]`)
			case len(members) == 0:
				out.WriteString(`[^\x00-\x{10FFFF}]`)
			case negated:
				out.WriteString("[^" + strings.Join(members, "") + "]")
			default:
				out.WriteString("[" + strings.Join(members, "") + "]")
			}
			quantifiable = true
		case '(':
			if strings.HasPrefix(pattern[i:], "(?:") {
				out.WriteString("(?:")
				i += 3
			} else if strings.HasPrefix(pattern[i:], "(?") {
				return nil, nativeTrajEvidenceRegexUnsupported(pattern, "unsupported group")
			} else {
				out.WriteString("(")
				i++
			}
			depth++
			quantifiable = false
		case ')':
			depth--
			if depth < 0 {
				return nil, nativeTrajEvidenceRegexUnsupported(pattern, "unbalanced group")
			}
			out.WriteString(")")
			quantifiable = true
			i++
		case '|':
			out.WriteString("|")
			quantifiable = false
			i++
		case '^', '$':
			out.WriteByte(c)
			quantifiable = false
			i++
		case '.':
			out.WriteString(`[^\n\r\x{2028}\x{2029}]`)
			quantifiable = true
			i++
		case '*', '+', '?', '{':
			text, next := string(c), i+1
			if c == '{' {
				braced, after, ok := quantifier(i)
				if !ok {
					out.WriteString(literal('{'))
					quantifiable = true
					i++
					continue
				}
				text, next = braced, after
			}
			if !quantifiable {
				return nil, nativeTrajEvidenceRegexUnsupported(pattern, "quantifier without a quantifiable atom")
			}
			out.WriteString(text)
			if next < len(pattern) && pattern[next] == '?' {
				out.WriteByte('?')
				next++
			}
			quantifiable = false
			i = next
		default:
			out.WriteString(literal(int(c)))
			quantifiable = true
			i++
		}
	}
	if depth != 0 {
		return nil, nativeTrajEvidenceRegexUnsupported(pattern, "unbalanced group")
	}
	//nolint:regexpdynamicpattern // The bounded ASCII-subset translator validates syntax; Compile errors are handled below.
	compiled, err := regexp.Compile(out.String())
	if err != nil {
		return nil, nativeTrajEvidenceRegexUnsupported(pattern, err.Error())
	}
	return compiled, nil
}

// nativeTrajEvidenceNumberString implements JavaScript Number::toString(10).
func nativeTrajEvidenceNumberString(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "Infinity"
	case math.IsInf(value, -1):
		return "-Infinity"
	case value == 0:
		return "0"
	}
	sign := ""
	if value < 0 {
		sign, value = "-", -value
	}
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(value, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	e, err := strconv.Atoi(exponent)
	if err != nil {
		return "NaN"
	}
	k, n := len(digits), e+1
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	expSign := "+"
	if n-1 < 0 {
		expSign = "-"
	}
	body := digits[:1]
	if k > 1 {
		body += "." + digits[1:]
	}
	return sign + body + "e" + expSign + strconv.Itoa(max(n-1, 1-n))
}

func nativeTrajEvidenceFloat(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case json.Number:
		parsed, err := strconv.ParseFloat(string(number), 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return 0, false
		}
		return parsed, true
	}
	return 0, false
}

// nativeTrajEvidenceToString implements ToString as Array.prototype.join applies it.
func nativeTrajEvidenceToString(value any) string {
	if number, ok := nativeTrajEvidenceFloat(value); ok {
		return nativeTrajEvidenceNumberString(number)
	}
	switch value := value.(type) {
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case []any:
		return nativeTrajEvidenceJoin(value, ",")
	case nil:
		return "null"
	default:
		return "[object Object]"
	}
}

// nativeTrajEvidenceJoin implements Array.prototype.join; null and undefined become "".
func nativeTrajEvidenceJoin(values []any, separator string) string {
	parts := make([]string, len(values))
	for index, value := range values {
		if value != nil {
			parts[index] = nativeTrajEvidenceToString(value)
		}
	}
	return strings.Join(parts, separator)
}

func nativeTrajEvidenceQuote(text string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&out, `\u%04x`, r)
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
	return out.String()
}

// JavaScript orders array-index keys numerically before other keys.
func nativeTrajEvidenceIndexKey(key string) (uint64, bool) {
	if key == "" || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	value, err := strconv.ParseUint(key, 10, 64)
	return value, err == nil && value < 1<<32-1
}

// stringify implements JSON.stringify for values decoded from the payload.
func (ctx *nativeTrajEvidenceContext) stringify(value any) (string, error) {
	if number, ok := nativeTrajEvidenceFloat(value); ok {
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return "null", nil
		}
		return nativeTrajEvidenceNumberString(number), nil
	}
	switch value := value.(type) {
	case nil:
		return "null", nil
	case bool:
		return strconv.FormatBool(value), nil
	case string:
		return nativeTrajEvidenceQuote(value), nil
	case []any:
		parts := make([]string, len(value))
		for index, item := range value {
			encoded, err := ctx.stringify(item)
			if err != nil {
				return "", err
			}
			parts[index] = encoded
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	case map[string]any:
		keys, err := ctx.keyOrder(value)
		if err != nil {
			return "", err
		}
		parts := make([]string, len(keys))
		for index, key := range keys {
			encoded, err := ctx.stringify(value[key])
			if err != nil {
				return "", err
			}
			parts[index] = nativeTrajEvidenceQuote(key) + ":" + encoded
		}
		return "{" + strings.Join(parts, ",") + "}", nil
	}
	return "", fmt.Errorf("%w: unexpected decoded value %T", errNativeTrajectoryEvidenceUnsupported, value)
}

func (ctx *nativeTrajEvidenceContext) keyOrder(object map[string]any) ([]string, error) {
	var indexes []string
	var named []string
	for key := range object {
		if _, ok := nativeTrajEvidenceIndexKey(key); ok {
			indexes = append(indexes, key)
		} else {
			named = append(named, key)
		}
	}
	slices.SortFunc(indexes, func(a, b string) int {
		x, _ := nativeTrajEvidenceIndexKey(a)
		y, _ := nativeTrajEvidenceIndexKey(b)
		return cmp.Compare(x, y)
	})
	if len(named) > 1 {
		if ctx.order == nil {
			order, err := newNativeTrajEvidenceKeyOrder(ctx.payload)
			if err != nil {
				return nil, err
			}
			ctx.order = order
		}
		recorded, ok := ctx.order.lookup(nativeTrajEvidenceCanonical(object))
		if !ok {
			return nil, fmt.Errorf("%w: cannot recover JSON key order", errNativeTrajectoryEvidenceUnsupported)
		}
		named = recorded
	}
	return append(indexes, named...), nil
}

// nativeTrajEvidenceKeyOrder maps each payload object's order-insensitive
// canonical form to its JSON.parse key order. Objects with equal content but
// different key orders make the content ambiguous.
type nativeTrajEvidenceKeyOrder struct {
	orders    map[string][]string
	ambiguous map[string]bool
}

func (order *nativeTrajEvidenceKeyOrder) lookup(canonical string) ([]string, bool) {
	keys, ok := order.orders[canonical]
	return keys, ok && !order.ambiguous[canonical]
}

func newNativeTrajEvidenceKeyOrder(payload []byte) (*nativeTrajEvidenceKeyOrder, error) {
	order := &nativeTrajEvidenceKeyOrder{orders: make(map[string][]string), ambiguous: make(map[string]bool)}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if _, err := order.value(decoder); err != nil {
		return nil, fmt.Errorf("%w: cannot index JSON key order: %w", errNativeTrajectoryEvidenceUnsupported, err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("%w: unexpected trailing JSON", errNativeTrajectoryEvidenceUnsupported)
	}
	return order, nil
}

// value consumes one JSON value and returns its canonical form.
func (order *nativeTrajEvidenceKeyOrder) value(decoder *json.Decoder) (string, error) {
	token, err := decoder.Token()
	if err != nil {
		return "", err
	}
	switch token := token.(type) {
	case json.Delim:
		if token == '[' {
			var parts []string
			for decoder.More() {
				part, err := order.value(decoder)
				if err != nil {
					return "", err
				}
				parts = append(parts, part)
			}
			_, err := decoder.Token()
			return "[" + strings.Join(parts, ",") + "]", err
		}
		members := make(map[string]string)
		var named []string
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return "", err
			}
			key, ok := keyToken.(string)
			if !ok {
				return "", errors.New("expected JSON object key")
			}
			member, err := order.value(decoder)
			if err != nil {
				return "", err
			}
			if _, seen := members[key]; !seen {
				if _, isIndex := nativeTrajEvidenceIndexKey(key); !isIndex {
					named = append(named, key)
				}
			}
			members[key] = member
		}
		if _, err := decoder.Token(); err != nil {
			return "", err
		}
		canonical := nativeTrajEvidenceCanonicalMembers(members)
		if len(named) > 1 {
			if previous, ok := order.orders[canonical]; ok && !slices.Equal(previous, named) {
				order.ambiguous[canonical] = true
			} else if !ok {
				order.orders[canonical] = named
			}
		}
		return canonical, nil
	case json.Number:
		number, _ := nativeTrajEvidenceFloat(token)
		return nativeTrajEvidenceCanonicalNumber(number), nil
	case string:
		return strconv.Quote(token), nil
	case bool:
		return strconv.FormatBool(token), nil
	default:
		return "null", nil
	}
}

func nativeTrajEvidenceCanonicalNumber(number float64) string {
	return "n" + strconv.FormatFloat(number, 'g', -1, 64)
}

func nativeTrajEvidenceCanonicalMembers(members map[string]string) string {
	keys := make([]string, 0, len(members))
	for key := range members {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out strings.Builder
	out.WriteByte('{')
	for index, key := range keys {
		if index > 0 {
			out.WriteByte(',')
		}
		out.WriteString(strconv.Quote(key))
		out.WriteByte(':')
		out.WriteString(members[key])
	}
	out.WriteByte('}')
	return out.String()
}

func nativeTrajEvidenceCanonical(value any) string {
	if number, ok := nativeTrajEvidenceFloat(value); ok {
		return nativeTrajEvidenceCanonicalNumber(number)
	}
	switch value := value.(type) {
	case string:
		return strconv.Quote(value)
	case bool:
		return strconv.FormatBool(value)
	case []any:
		parts := make([]string, len(value))
		for index, item := range value {
			parts[index] = nativeTrajEvidenceCanonical(item)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		members := make(map[string]string, len(value))
		for key, item := range value {
			members[key] = nativeTrajEvidenceCanonical(item)
		}
		return nativeTrajEvidenceCanonicalMembers(members)
	default:
		return "null"
	}
}
