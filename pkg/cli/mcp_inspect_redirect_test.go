//go:build !integration

package cli

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type mcpRedirectHop struct {
	url  string
	send bool
}

func TestMCPInspectHeaderRedirects(t *testing.T) {
	t.Parallel()
	const endpoint = "https://%CF%83.example.com/api"
	checkMCPRedirects(t, []mcpRedirectHop{
		{endpoint, true},
		{"https://XN--4XA.example.com:0443/api/", true},
		{"https://%CF%82.example.com/api", false},
		{"https://other.example.com/api", false},
		{"https://%CF%83.example.com:8443/api", false},
		{"http://%CF%83.example.com:443/api", false},
		{endpoint, true},
	})
	checkMCPRedirects(t, []mcpRedirectHop{
		{"http://[::1]:8080/api", true},
		{"http://[0:0:0:0:0:0:0:1]:8080/api/", true},
		{"http://[::1%25eth0]:8080/api", false},
	})
}

func checkMCPRedirects(t *testing.T, hops []mcpRedirectHop) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, hops[0].url, nil)
	require.NoError(t, err)
	headers := map[string]string{"Authorization": "Bearer test", "X-Custom": "value"}
	client := newMCPInspectHTTPClient(req.URL, headers)
	i := 0
	client.Transport.(*headerRoundTripper).base = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, hops[i].url, r.URL.String())
		for key, value := range headers {
			if hops[i].send {
				require.Equal(t, value, r.Header.Get(key))
			} else {
				require.Empty(t, r.Header.Values(key), "%s at %s", key, r.URL)
			}
		}
		i++
		resp := &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: make(http.Header)}
		if i < len(hops) {
			resp.StatusCode = http.StatusFound
			resp.Header.Set("Location", hops[i].url)
		}
		return resp, nil
	})
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, len(hops), i)
}
