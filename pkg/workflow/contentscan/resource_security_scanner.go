package contentscan

import "unicode/utf8"

// ScanResourceSecurity checks non-Markdown resources for Unicode obfuscation
// without interpreting their source code or data as rendered Markdown.
func ScanResourceSecurity(content []byte) []SecurityFinding {
	if !utf8.Valid(content) {
		return nil
	}
	return scanUnicodeAbuse(string(content))
}
