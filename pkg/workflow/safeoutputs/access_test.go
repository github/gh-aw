//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/stretchr/testify/require"
)

func TestDispatchPermissions(t *testing.T) {
	tool := &model.DispatchRepositoryToolConfig{}
	config := &model.SafeOutputsConfig{
		TokenBroker: true,
		DispatchRepository: &model.DispatchRepositoryConfig{
			Tools: map[string]*model.DispatchRepositoryToolConfig{"publish": tool},
		},
	}
	require.Nil(t, DispatchPermissions(config, Job))
	require.Equal(t, permission.PermissionWrite, DispatchPermissions(config, SharedApp).Permissions[permission.PermissionContents])
	tool.GitHubApp = &model.GitHubAppConfig{}
	require.Nil(t, DispatchPermissions(config, SharedApp))
	require.Nil(t, DispatchPermissions(config, Job))
	require.NotNil(t, DispatchPermissions(config, HandlerApp))
	staged := model.TemplatableBool("true")
	tool.Staged = &staged
	require.Nil(t, DispatchPermissions(config, HandlerApp))
	tool.Staged, config.Staged = nil, &staged
	require.Nil(t, DispatchPermissions(config, HandlerApp))
}

func TestEffectiveAuthorizationPreservesInheritedAuthority(t *testing.T) {
	global := &model.SafeOutputAuthorization{Endpoint: "https://authority.example", Audience: "publisher"}
	local := *global
	local.Audience = "other"
	_, err := EffectiveAuthorization(global, &local, false)
	require.EqualError(t, err, "local authorization conflicts with inherited global authority")
	inherited, err := EffectiveAuthorization(global, nil, false)
	require.NoError(t, err)
	require.Equal(t, "global", inherited.Source)
	require.Empty(t, global.Source)
	exempt, err := EffectiveAuthorization(global, nil, true)
	require.NoError(t, err)
	require.Nil(t, exempt)
}
