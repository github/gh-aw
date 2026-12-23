//go:build !integration

package cli

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPInspectHeaderRedirects(t *testing.T) {
	t.Parallel()
	const endpoint = "https://mcp.example.com/api"
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
	require.NoError(t, err)
	headers := map[string]string{"Authorization": "Bearer test", "X-Custom": "value"}
	client := newMCPInspectHTTPClient(req.URL, headers)
	hops := []struct {
		url  string
		send bool
	}{
		{endpoint, true},
		{"https://MCP.example.com:443/api/", true},
		{"https://other.example.com/api", false},
		{"https://mcp.example.com:8443/api", false},
		{"http://mcp.example.com:443/api", false},
		{endpoint, true},
	}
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
