//go:build !integration

package githubapi

import (
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/require"
)

func TestClientOptions(t *testing.T) {
	t.Parallel()
	opts := ClientOptions("github.com", "token")
	require.Equal(t, "github.com", opts.Host, "ClientOptions() host")
	require.Equal(t, "token", opts.AuthToken, "ClientOptions() auth token")
	require.Equal(t, constants.DefaultHTTPClientTimeout, opts.Timeout, "ClientOptions() timeout")
}
