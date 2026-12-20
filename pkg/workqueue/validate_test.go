package workqueue

import (
	"testing"
	"unicode"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// TestIsSpaceMatchesBothFormerSets pins isSpace to the two white-space sets it
// replaced: Unicode White_Space without U+0085 plus U+FEFF, and the ECMAScript
// WhiteSpace and LineTerminator productions.
func TestIsSpaceMatchesBothFormerSets(t *testing.T) {
	regexpSpace := func(r rune) bool { return r == 0xFEFF || r != 0x85 && unicode.IsSpace(r) }
	trimSpace := func(r rune) bool {
		return r == '\uFEFF' || unicode.Is(unicode.Zs, r) || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == '\u2028' || r == '\u2029'
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if protocol.IsSpace(r) != regexpSpace(r) || protocol.IsSpace(r) != trimSpace(r) {
			t.Fatalf("U+%04X: isSpace=%v, former sets %v and %v", r, protocol.IsSpace(r), regexpSpace(r), trimSpace(r))
		}
	}
}
