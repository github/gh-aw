//go:build !integration

package setup

import (
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSetupCheckoutLineEndings(t *testing.T) {
	t.Parallel()
	for _, file := range []string{
		"sh/mask_otlp_headers.sh",
		"js/append_agent_step_summary.cjs",
		"copilot-sdk/node/package-lock.json",
		"typescript-lsp/package-lock.json",
	} {
		out, err := exec.Command("git", "check-attr", "eol", "--", file).CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Equal(t, file+": eol: lf\n", string(out))
	}
}
