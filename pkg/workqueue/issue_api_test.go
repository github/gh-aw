//go:build !js && !wasm

package workqueue

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIssueAPIStatusNamesSkipsDraft(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"name":"Draft","category":"backlog"},{"name":"Backlog","category":"backlog"},{"name":"Todo","category":"planned"}]`))
	}))
	defer server.Close()

	api := issueAPI{client: newHTTPGitHub(server.URL, "token"), owner: "owner", repo: "repo"}
	names, err := api.statusNames(context.Background())
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"backlog": "Backlog", "planned": "Todo"}, names)
}
