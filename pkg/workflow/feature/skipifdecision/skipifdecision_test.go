//go:build !integration

package skipifdecision

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("empty slice returns zero config", func(t *testing.T) {
		cfg, err := Decode([]any{})
		require.NoError(t, err)
		assert.Nil(t, cfg.Questions)
	})

	t.Run("decodes valid list", func(t *testing.T) {
		cfg, err := Decode([]any{"Is @context/task.md done?", "Is further execution unnecessary?"})
		require.NoError(t, err)
		assert.Equal(t, []string{"Is @context/task.md done?", "Is further execution unnecessary?"}, cfg.Questions)
	})

	t.Run("enforces 64-question limit", func(t *testing.T) {
		atLimit := make([]any, 64)
		for i := range atLimit {
			atLimit[i] = "Is the task complete?"
		}
		cfg, err := Decode(atLimit)
		require.NoError(t, err)
		assert.Len(t, cfg.Questions, 64)

		overLimit := make([]any, 65)
		for i := range overLimit {
			overLimit[i] = "Is the task complete?"
		}
		_, err = Decode(overLimit)
		require.ErrorContains(t, err, "at most 64 questions")
	})

	t.Run("rejects invalid shapes, blank questions, and expressions", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			raw     any
			wantErr string
		}{
			{name: "null", raw: nil, wantErr: "at most 64 questions"},
			{name: "scalar string", raw: "Done?", wantErr: "at most 64 questions"},
			{name: "object", raw: map[string]any{"question": "Done?"}, wantErr: "at most 64 questions"},
			{name: "non-string item", raw: []any{true}, wantErr: "skip-if-decision question 1 must be a non-empty string"},
			{name: "blank item", raw: []any{" \n"}, wantErr: "skip-if-decision question 1 must be a non-empty string"},
			{name: "actions expression", raw: []any{"Is ${{ secrets.TOKEN }} complete?"}, wantErr: "skip-if-decision question 1 cannot contain Actions expressions"},
			{name: "blank before non-string reports first index", raw: []any{" ", 42}, wantErr: "skip-if-decision question 1 must be a non-empty string"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode(tc.raw)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})
}

func TestResolve(t *testing.T) {
	t.Run("empty config succeeds regardless of capabilities", func(t *testing.T) {
		resolved, err := Resolve(Config{}, Capabilities{FirewallEnabled: false, ProtectedSessionCapture: true})
		require.NoError(t, err)
		assert.Equal(t, Config{}, resolved)
	})

	t.Run("succeeds with firewall enabled and no protected session capture without aliasing", func(t *testing.T) {
		input := []string{"Is there no actionable work remaining?"}
		resolved, err := Resolve(Config{Questions: input}, Capabilities{FirewallEnabled: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"Is there no actionable work remaining?"}, resolved.Questions)
		resolved.Questions[0] = "MUTATED"
		assert.Equal(t, "Is there no actionable work remaining?", input[0])
	})

	t.Run("rejects disabled firewall", func(t *testing.T) {
		_, err := Resolve(Config{Questions: []string{"Done?"}}, Capabilities{FirewallEnabled: false})
		require.ErrorContains(t, err, "skip-if-decision requires the AWF agent sandbox")
	})

	t.Run("rejects protected session capture", func(t *testing.T) {
		_, err := Resolve(Config{Questions: []string{"Done?"}}, Capabilities{
			FirewallEnabled:         true,
			ProtectedSessionCapture: true,
		})
		require.ErrorContains(t, err, "skip-if-decision is incompatible with protected-session-capture")
		require.ErrorContains(t, err, "remove skip-if-decision")
	})
}

func TestConfigEnabledFor(t *testing.T) {
	empty := Config{}
	assert.False(t, empty.EnabledFor(RunKindAgent))
	assert.False(t, empty.EnabledFor(RunKindDetection))
	assert.False(t, empty.EnabledFor(RunKindEvals))

	configured := Config{Questions: []string{"Done?"}}
	assert.True(t, configured.EnabledFor(RunKindAgent))
	assert.False(t, configured.EnabledFor(RunKindDetection))
	assert.False(t, configured.EnabledFor(RunKindEvals))
	assert.False(t, configured.EnabledFor(RunKind("")))
}
