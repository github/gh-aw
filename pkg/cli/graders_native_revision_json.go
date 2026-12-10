package cli

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The revision graders fingerprint observations with JavaScript's JSON.stringify,
// so they need a JSON model that keeps object property order, duplicate-key
// replacement in place and lone UTF-16 surrogates. Strings are held as WTF-8.

type nativeJSKind uint8

const (
	nativeJSNull nativeJSKind = iota
	nativeJSBool
	nativeJSNumberKind
	nativeJSString
	nativeJSArray
	nativeJSObject
)

const nativeJSMaxDepth = 10000

type nativeJSValue struct {
	kind   nativeJSKind
	bool   bool
	number float64
	str    string
	items  []*nativeJSValue
	keys   []string // JavaScript own-property order
	fields map[string]*nativeJSValue
}

func (v *nativeJSValue) isRecord() bool { return v != nil && v.kind == nativeJSObject }

// get returns nil for a missing property or a non-object receiver.
func (v *nativeJSValue) get(key string) *nativeJSValue {
	if !v.isRecord() {
		return nil
	}
	return v.fields[key]
}

func (v *nativeJSValue) has(key string) bool {
	_, ok := v.fields[key]
	return v.isRecord() && ok
}

func (v *nativeJSValue) stringValue() (string, bool) {
	if v == nil || v.kind != nativeJSString {
		return "", false
	}
	return v.str, true
}

func (v *nativeJSValue) isString(s string) bool {
	value, ok := v.stringValue()
	return ok && value == s
}

func (v *nativeJSValue) isTrue() bool { return v != nil && v.kind == nativeJSBool && v.bool }

// safeIndex mirrors Number.isSafeInteger(value) && value >= 0.
func (v *nativeJSValue) safeIndex() (int64, bool) {
	if v == nil || v.kind != nativeJSNumberKind {
		return 0, false
	}
	count, ok := safeInteger(v.number)
	return int64(count), ok
}

// isDeepStrictEqual for parsed JSON: key order is ignored and -0 differs from 0.
func (v *nativeJSValue) deepStrictEqual(other *nativeJSValue) bool {
	if v == nil || other == nil || v.kind != other.kind {
		return v == other
	}
	switch v.kind {
	case nativeJSBool:
		return v.bool == other.bool
	case nativeJSNumberKind:
		return v.number == other.number && math.Signbit(v.number) == math.Signbit(other.number)
	case nativeJSString:
		return v.str == other.str
	case nativeJSArray:
		return slices.EqualFunc(v.items, other.items, (*nativeJSValue).deepStrictEqual)
	case nativeJSObject:
		if len(v.fields) != len(other.fields) {
			return false
		}
		for key, value := range v.fields {
			if otherValue, ok := other.fields[key]; !ok || !value.deepStrictEqual(otherValue) {
				return false
			}
		}
	}
	return true
}

// appendStringify writes an encoding that is equal for two values exactly when
// JSON.stringify output is equal. A nil value is undefined, which arrays render as null.
func (v *nativeJSValue) appendStringify(b *strings.Builder) {
	if v == nil {
		b.WriteString("null")
		return
	}
	switch v.kind {
	case nativeJSNull:
		b.WriteString("null")
	case nativeJSBool:
		b.WriteString(strconv.FormatBool(v.bool))
	case nativeJSNumberKind:
		switch {
		case math.IsInf(v.number, 0):
			b.WriteString("null")
		case v.number == 0:
			b.WriteString("0")
		default:
			b.WriteString(strconv.FormatFloat(v.number, 'g', -1, 64))
		}
	case nativeJSString:
		b.WriteString(strconv.Quote(v.str))
	case nativeJSArray:
		b.WriteByte('[')
		for i, item := range v.items {
			if i > 0 {
				b.WriteByte(',')
			}
			item.appendStringify(b)
		}
		b.WriteByte(']')
	case nativeJSObject:
		b.WriteByte('{')
		for i, key := range v.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Quote(key))
			b.WriteByte(':')
			v.fields[key].appendStringify(b)
		}
		b.WriteByte('}')
	}
}

func nativeJSStringify(values ...*nativeJSValue) string {
	var b strings.Builder
	(&nativeJSValue{kind: nativeJSArray, items: values}).appendStringify(&b)
	return b.String()
}

func newNativeJSString(s string) *nativeJSValue { return &nativeJSValue{kind: nativeJSString, str: s} }

var nativeJSNullValue = &nativeJSValue{kind: nativeJSNull}

// parseNativeJS mirrors JSON.parse(new TextDecoder().decode(payload)).
func parseNativeJS(payload []byte) (*nativeJSValue, error) {
	p := nativeJSParser{text: decodeWHATWGUTF8(payload)}
	p.space()
	value, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos != len(p.text) {
		return nil, errors.New("unexpected trailing JSON")
	}
	return value, nil
}

type nativeJSParser struct {
	text string
	pos  int
}

func (p *nativeJSParser) space() {
	for p.pos < len(p.text) && strings.IndexByte(" \t\n\r", p.text[p.pos]) >= 0 {
		p.pos++
	}
}

func (p *nativeJSParser) consume(token string) bool {
	if strings.HasPrefix(p.text[p.pos:], token) {
		p.pos += len(token)
		return true
	}
	return false
}

func (p *nativeJSParser) value(depth int) (*nativeJSValue, error) {
	if depth > nativeJSMaxDepth {
		return nil, errors.New("exceeded max JSON depth")
	}
	if p.pos >= len(p.text) {
		return nil, errors.New("unexpected end of JSON")
	}
	switch c := p.text[p.pos]; {
	case c == '{':
		return p.object(depth)
	case c == '[':
		return p.array(depth)
	case c == '"':
		s, err := p.string()
		return newNativeJSString(s), err
	case c == '-' || (c >= '0' && c <= '9'):
		return p.numberValue()
	case p.consume("true"):
		return &nativeJSValue{kind: nativeJSBool, bool: true}, nil
	case p.consume("false"):
		return &nativeJSValue{kind: nativeJSBool}, nil
	case p.consume("null"):
		return nativeJSNullValue, nil
	}
	return nil, errors.New("invalid JSON value")
}

func (p *nativeJSParser) array(depth int) (*nativeJSValue, error) {
	p.pos++
	result := &nativeJSValue{kind: nativeJSArray}
	p.space()
	if p.consume("]") {
		return result, nil
	}
	for {
		p.space()
		item, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		result.items = append(result.items, item)
		p.space()
		if p.consume("]") {
			return result, nil
		}
		if !p.consume(",") {
			return nil, errors.New("invalid JSON array")
		}
	}
}

func (p *nativeJSParser) object(depth int) (*nativeJSValue, error) {
	p.pos++
	result := &nativeJSValue{kind: nativeJSObject, fields: make(map[string]*nativeJSValue)}
	p.space()
	if !p.consume("}") {
		for {
			p.space()
			if p.pos >= len(p.text) || p.text[p.pos] != '"' {
				return nil, errors.New("invalid JSON object key")
			}
			key, err := p.string()
			if err != nil {
				return nil, err
			}
			p.space()
			if !p.consume(":") {
				return nil, errors.New("invalid JSON object")
			}
			p.space()
			item, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			// A repeated key replaces the value but keeps its first position.
			if _, ok := result.fields[key]; !ok {
				result.keys = append(result.keys, key)
			}
			result.fields[key] = item
			p.space()
			if p.consume("}") {
				break
			}
			if !p.consume(",") {
				return nil, errors.New("invalid JSON object")
			}
		}
	}
	// Ordinary objects list array-index keys first, in ascending numeric order.
	slices.SortStableFunc(result.keys, func(a, b string) int {
		x, xIndex := nativeJSArrayIndex(a)
		y, yIndex := nativeJSArrayIndex(b)
		switch {
		case xIndex && yIndex:
			return cmp.Compare(x, y)
		case xIndex:
			return -1
		case yIndex:
			return 1
		}
		return 0
	})
	return result, nil
}

func nativeJSArrayIndex(key string) (uint64, bool) {
	if key == "" || len(key) > 10 || (key[0] == '0' && key != "0") {
		return 0, false
	}
	index, err := strconv.ParseUint(key, 10, 64)
	return index, err == nil && index < math.MaxUint32
}

func (p *nativeJSParser) numberValue() (*nativeJSValue, error) {
	start := p.pos
	p.consume("-")
	digits := func() int {
		begin := p.pos
		for p.pos < len(p.text) && p.text[p.pos] >= '0' && p.text[p.pos] <= '9' {
			p.pos++
		}
		return p.pos - begin
	}
	if p.consume("0") {
		// A leading zero cannot be followed by more integer digits.
	} else if digits() == 0 {
		return nil, errors.New("invalid JSON number")
	}
	if p.consume(".") && digits() == 0 {
		return nil, errors.New("invalid JSON number")
	}
	if p.consume("e") || p.consume("E") {
		if !p.consume("+") {
			p.consume("-")
		}
		if digits() == 0 {
			return nil, errors.New("invalid JSON number")
		}
	}
	// Out-of-range values round to ±Inf or ±0, as in JavaScript.
	number, err := strconv.ParseFloat(p.text[start:p.pos], 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return nil, err
	}
	return &nativeJSValue{kind: nativeJSNumberKind, number: number}, nil
}

func (p *nativeJSParser) string() (string, error) {
	p.pos++
	var units []uint16
	for {
		if p.pos >= len(p.text) {
			return "", errors.New("unterminated JSON string")
		}
		c := p.text[p.pos]
		switch {
		case c == '"':
			p.pos++
			return encodeWTF8(units), nil
		case c < 0x20:
			return "", errors.New("control character in JSON string")
		case c == '\\':
			if p.pos+1 >= len(p.text) {
				return "", errors.New("unterminated JSON string")
			}
			escape := p.text[p.pos+1]
			p.pos += 2
			if escape == 'u' {
				if p.pos+4 > len(p.text) {
					return "", errors.New("invalid JSON unicode escape")
				}
				unit, err := strconv.ParseUint(p.text[p.pos:p.pos+4], 16, 16)
				if err != nil {
					return "", errors.New("invalid JSON unicode escape")
				}
				units = append(units, uint16(unit))
				p.pos += 4
				continue
			}
			index := strings.IndexByte(`"\/bfnrt`, escape)
			if index < 0 {
				return "", errors.New("invalid JSON escape")
			}
			units = append(units, uint16("\"\\/\b\f\n\r\t"[index]))
		default:
			r, size := utf8.DecodeRuneInString(p.text[p.pos:])
			p.pos += size
			if r >= 0x10000 {
				hi, lo := utf16Pair(r)
				units = append(units, hi, lo)
			} else {
				units = append(units, uint16(r))
			}
		}
	}
}

func utf16Pair(r rune) (uint16, uint16) {
	r -= 0x10000
	return uint16(0xD800 + r>>10), uint16(0xDC00 + r&0x3FF)
}

// encodeWTF8 combines surrogate pairs and keeps lone surrogates distinct.
func encodeWTF8(units []uint16) string {
	var b strings.Builder
	for i := 0; i < len(units); i++ {
		r := rune(units[i])
		if r >= 0xD800 && r < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
			r = 0x10000 + (r-0xD800)<<10 + rune(units[i+1]-0xDC00)
			i++
		}
		appendWTF8(&b, r)
	}
	return b.String()
}

func appendWTF8(b *strings.Builder, r rune) {
	if r >= 0xD800 && r < 0xE000 {
		b.WriteByte(byte(0xE0 | r>>12))
		b.WriteByte(byte(0x80 | (r>>6)&0x3F))
		b.WriteByte(byte(0x80 | r&0x3F))
		return
	}
	b.WriteRune(r)
}

// decodeWTF8 yields code points, with lone surrogates as their own values.
func decodeWTF8(s string) []rune {
	runes := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 {
			runes = append(runes, rune(s[i]&0x0F)<<12|rune(s[i+1]&0x3F)<<6|rune(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		runes = append(runes, r)
		i += size
	}
	return runes
}

// utf16Length mirrors String.prototype.length.
func utf16Length(s string) int {
	n := 0
	for _, r := range decodeWTF8(s) {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// decodeWHATWGUTF8 replaces each maximal invalid subpart with U+FFFD, as TextDecoder does.
func decodeWHATWGUTF8(input []byte) string {
	if utf8.Valid(input) {
		return string(input)
	}
	var b strings.Builder
	var codePoint rune
	needed, seen := 0, 0
	lower, upper := byte(0x80), byte(0xBF)
	for i := 0; i < len(input); i++ {
		c := input[i]
		if needed == 0 {
			switch {
			case c <= 0x7F:
				b.WriteByte(c)
			case c >= 0xC2 && c <= 0xDF:
				needed, codePoint = 1, rune(c&0x1F)
			case c >= 0xE0 && c <= 0xEF:
				if c == 0xE0 {
					lower = 0xA0
				} else if c == 0xED {
					upper = 0x9F
				}
				needed, codePoint = 2, rune(c&0x0F)
			case c >= 0xF0 && c <= 0xF4:
				if c == 0xF0 {
					lower = 0x90
				} else if c == 0xF4 {
					upper = 0x8F
				}
				needed, codePoint = 3, rune(c&0x07)
			default:
				b.WriteRune(utf8.RuneError)
			}
			continue
		}
		if c < lower || c > upper {
			codePoint, needed, seen, lower, upper = 0, 0, 0, 0x80, 0xBF
			b.WriteRune(utf8.RuneError)
			i--
			continue
		}
		lower, upper = 0x80, 0xBF
		codePoint = codePoint<<6 | rune(c&0x3F)
		if seen++; seen == needed {
			b.WriteRune(codePoint)
			codePoint, needed, seen = 0, 0, 0
		}
	}
	if needed != 0 {
		b.WriteRune(utf8.RuneError)
	}
	return b.String()
}

// nativeJSToLowerCase mirrors String.prototype.toLowerCase in the root locale:
// simple mappings plus the unconditional U+0130 expansion and Final_Sigma.
func nativeJSToLowerCase(s string) string {
	runes := decodeWTF8(s)
	var b strings.Builder
	for i, r := range runes {
		switch r {
		case 0x130:
			b.WriteString("i\u0307")
		case 0x3A3:
			if nativeCasedNeighbour(runes, i, -1) && !nativeCasedNeighbour(runes, i, 1) {
				b.WriteRune(0x3C2)
			} else {
				b.WriteRune(0x3C3)
			}
		default:
			appendWTF8(&b, unicode.ToLower(r))
		}
	}
	return b.String()
}

// Like ICU, skip case-ignorable characters before testing for a cased one.
func nativeCasedNeighbour(runes []rune, index, step int) bool {
	for i := index + step; i >= 0 && i < len(runes); i += step {
		r := runes[i]
		if nativeCaseIgnorable(r) {
			continue
		}
		return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase)
	}
	return false
}

func nativeCaseIgnorable(r rune) bool {
	switch r {
	// Word_Break MidLetter, MidNumLet and Single_Quote.
	case '\'', '.', ':', 0xB7, 0x387, 0x55F, 0x5F4, 0x2018, 0x2019, 0x2024, 0x2027, 0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}
