package contentscan

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScanResourceSecurity(t *testing.T) {
	const source = "const template = `<script>alert(1)</script>`;\n"
	require.Empty(t, ScanResourceSecurity([]byte(source)))

	content := []byte(source + "const value = 'safe\u202Eunsafe';")
	findings := ScanResourceSecurity(content)
	require.Len(t, findings, 1)
	require.Equal(t, CategoryUnicodeAbuse, findings[0].Category)
	require.Equal(t, 2, findings[0].Line)
	require.Nil(t, ScanResourceSecurity(append(content, 0xff)))
}
