package workqueue

import (
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHostHTTPSAuthority(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		host string
	}{
		{raw: "https://github.com", host: "github.com"},
		{raw: "HTTPS://GitHub.example.com/api/v3", host: "github.example.com"},
		{raw: "http://github.com"},
		{raw: "https://user@github.com"},
		{raw: "https://user:pass@github.com"},
		{raw: "https://github.com:443"},
		{raw: "https://github.com?x=1"},
		{raw: "https://github.com/?"},
		{raw: "https://github.com#top"},
		{raw: "https://"},
		{raw: "https://under_score.com"},
		{raw: "https://-leading.com"},
		{raw: "https://%zz"},
		{raw: "github.com"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			parsed, ok := protocol.HttpsAuthority(tc.raw)
			require.Equal(t, tc.host != "", ok)
			if ok {
				require.Equal(t, tc.host, strings.ToLower(parsed.Hostname()))
			}
		})
	}
}

func TestHostExpectedGitHubHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		server string
		host   string
	}{
		{server: "", host: "github.com"},
		{server: "https://GHE.example.com", host: "ghe.example.com"},
		{server: "https://ghe.example.com/", host: "ghe.example.com"},
		{server: "https://ghe.example.com/path"},
		{server: "http://ghe.example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.server, func(t *testing.T) {
			t.Parallel()
			host, err := protocol.ExpectedGitHubHost(tc.server)
			if tc.host == "" {
				require.EqualError(t, err, "Work queue requires a valid GITHUB_SERVER_URL")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.host, host)
		})
	}
}

func TestHostTrustedGitHubAPIURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		server  string
		api     string
		trusted bool
		message string
	}{
		{name: "api subdomain", server: "https://github.com", api: "https://api.github.com", trusted: true},
		{name: "same host path", server: "https://ghe.example.com", api: "https://GHE.example.com/api/v3", trusted: true},
		{name: "other host", server: "https://github.com", api: "https://api.evil.example"},
		{name: "invalid api url", server: "https://github.com", api: "http://api.github.com", message: "Work queue requires a valid GITHUB_API_URL"},
		{name: "invalid server url", server: "ftp://github.com", api: "https://api.github.com", message: "Work queue requires a valid GITHUB_SERVER_URL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			trusted, err := protocol.TrustedGitHubAPIURL(tc.server, tc.api)
			if tc.message != "" {
				require.EqualError(t, err, tc.message)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.trusted, trusted)
		})
	}
}

func TestHostExpectedResourceHost(t *testing.T) {
	cases := []struct {
		server string
		host   string
	}{
		{server: "https://ghe.example.com", host: "ghe.example.com"},
		{server: "https://ghe.example.com:8443"},
	}
	for _, tc := range cases {
		t.Run(tc.server, func(t *testing.T) {
			t.Setenv("GITHUB_SERVER_URL", tc.server)
			host, err := protocol.ExpectedResourceHost()
			if tc.host == "" {
				requireCode(t, err, "resource_invalid")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.host, host)
		})
	}
}
