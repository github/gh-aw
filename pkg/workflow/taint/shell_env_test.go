package taint

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShellEnvUnsetVariable(t *testing.T) {
	for _, option := range []string{"-u", "--unset"} {
		t.Run(option, func(t *testing.T) {
			result := checkSecretScript(t, "env "+option+" TOKEN printenv TOKEN")
			require.Empty(t, result.Gaps)
			require.Empty(t, result.Findings)
		})
	}
}

func TestShellEnvIgnoreEnvironment(t *testing.T) {
	for _, tt := range []struct {
		name    string
		run     string
		cleared bool
	}{
		{name: "short option clears secret", run: "env -i printenv TOKEN", cleared: true},
		{name: "long option clears secret", run: "env --ignore-environment printenv TOKEN", cleared: true},
		{name: "unrelated env keeps secret", run: "env printenv TOKEN"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := checkSecretScript(t, tt.run)
			if tt.cleared {
				require.Empty(t, result.Findings)
				return
			}
			require.NotEmpty(t, result.Findings)
		})
	}
}
