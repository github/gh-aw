//go:build !integration

package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCreateSecurityAdvisoryAuthentication(t *testing.T) {
	app := &model.GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}"}
	for _, tt := range []struct {
		name        string
		handler     model.BaseSafeOutputConfig
		globalToken string
		globalApp   *model.GitHubAppConfig
		staged      *model.TemplatableBool
		wantToken   string
		wantError   bool
	}{
		{name: "missing credentials", wantError: true},
		{name: "handler PAT", handler: model.BaseSafeOutputConfig{GitHubToken: "${{ secrets.ADVISORY_TOKEN }}"}, wantToken: "${{ secrets.ADVISORY_TOKEN }}"},
		{name: "global PAT", globalToken: "${{ secrets.GLOBAL_TOKEN }}", wantToken: "${{ secrets.GLOBAL_TOKEN }}"},
		{name: "handler App", handler: model.BaseSafeOutputConfig{GitHubApp: app}, wantToken: "${{ steps.create-security-advisory-app-token.outputs.token }}"},
		{name: "global App", globalApp: app, wantToken: "${{ steps.safe-outputs-app-token.outputs.token }}"},
		{name: "handler overrides global", handler: model.BaseSafeOutputConfig{GitHubToken: "${{ secrets.ADVISORY_TOKEN }}"}, globalApp: app, wantToken: "${{ secrets.ADVISORY_TOKEN }}"},
		{name: "Actions token", handler: model.BaseSafeOutputConfig{GitHubToken: "${{ github.token }}"}, wantError: true},
		{name: "Actions secret", globalToken: "${{ secrets.GITHUB_TOKEN }}", wantError: true},
		{name: "bracket notation", globalToken: "${{ secrets['GITHUB_TOKEN'] }}", wantError: true},
		{name: "Actions fallback", globalToken: "${{ secrets.PAT || github.token }}", wantError: true},
		{name: "blank token", globalToken: " ", wantError: true},
		{name: "handler staged", handler: model.BaseSafeOutputConfig{Staged: templatableBoolPtr("true")}},
		{name: "global staged", staged: templatableBoolPtr("true")},
		{name: "dynamic staged still needs credentials", staged: templatableBoolPtr("${{ inputs.preview }}"), wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := &model.SafeOutputsConfig{
				CreateSecurityAdvisory: &model.CreateSecurityAdvisoryConfig{BaseSafeOutputConfig: tt.handler},
				GitHubToken:            tt.globalToken, GitHubApp: tt.globalApp, Staged: tt.staged,
			}
			err := validateSafeOutputsCreateSecurityAdvisory(config)
			if tt.wantError {
				require.ErrorContains(t, err, "requires an external github-token")
				return
			}
			require.NoError(t, err)
			if tt.wantToken == "" {
				assert.Empty(t, runtimeSafeOutputBuilder("create_security_advisory")(config)["github-token"])
			} else {
				assert.Equal(t, tt.wantToken, runtimeSafeOutputBuilder("create_security_advisory")(config)["github-token"])
			}
		})
	}
}
