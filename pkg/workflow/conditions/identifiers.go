package conditions

// IsIdentifierChar reports whether a byte can appear in a GitHub
// Actions expression identifier token (ASCII letter, digit, or underscore).
func IsIdentifierChar(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_'
}

// IsIdentifierStart reports whether inner[i] begins an identifier
// token rather than landing in the middle of one.
func IsIdentifierStart(inner string, i int) bool {
	if i >= len(inner) {
		return false
	}
	return IsIdentifierChar(inner[i]) && (i == 0 || !IsIdentifierChar(inner[i-1]))
}

// ConsumeSingleQuotedString skips over a single-quoted GitHub
// expression string literal, honoring doubled single quotes as escapes. It returns
// the first byte position after the closing quote, or len(inner) if unterminated.
func ConsumeSingleQuotedString(inner string, start int) int {
	i := start + 1
	for i < len(inner) {
		if inner[i] != '\'' {
			i++
			continue
		}
		if i+1 < len(inner) && inner[i+1] == '\'' {
			i += 2
			continue
		}
		return i + 1
	}
	return i
}
