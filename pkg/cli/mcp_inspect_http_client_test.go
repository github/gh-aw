package cli

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewMCPInspectHTTPClient(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Received", r.Header.Get("X-Test"))
	}))
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	require.NoError(t, err)
	client := newMCPInspectHTTPClient(req.URL, map[string]string{"X-Test": "value"})
	require.Equal(t, MCPServerHTTPTimeout, client.Timeout)

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, "value", resp.Header.Get("X-Received"))
	require.Empty(t, req.Header.Values("X-Test"))
}
