//go:build !integration

package workflow

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
)

type hostRecordingRoundTripper struct {
	host string
	body string
}

func (rt *hostRecordingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.host = req.URL.Host
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(rt.body)),
	}, nil
}

func TestRepositoryFeatureChecksUseRepositoryHost(t *testing.T) {
	const host = "github.example.com"

	tests := []struct {
		name  string
		body  string
		check func(*testing.T, api.ClientOptions)
	}{
		{
			name: "discussions GraphQL",
			body: `{"data":{"repository":{"hasDiscussionsEnabled":true}}}`,
			check: func(t *testing.T, options api.ClientOptions) {
				t.Helper()
				client, err := api.NewGraphQLClient(options)
				if err != nil {
					t.Fatalf("failed to create GraphQL client: %v", err)
				}
				if _, err := checkRepositoryHasDiscussionsUncachedWithClient("owner/repo", client); err != nil {
					t.Fatalf("feature check failed: %v", err)
				}
			},
		},
		{
			name: "issues REST",
			body: `{"has_issues":true}`,
			check: func(t *testing.T, options api.ClientOptions) {
				t.Helper()
				client, err := api.NewRESTClient(options)
				if err != nil {
					t.Fatalf("failed to create REST client: %v", err)
				}
				if _, err := checkRepositoryHasIssuesUncachedWithClient("owner/repo", client); err != nil {
					t.Fatalf("feature check failed: %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &hostRecordingRoundTripper{body: tt.body}
			options := repositoryFeaturesClientOptions(host)
			options.AuthToken = "test-token"
			options.CacheDir = t.TempDir()
			options.Transport = transport

			tt.check(t, options)

			if transport.host != host {
				t.Errorf("feature check queried host %q, want %q", transport.host, host)
			}
		})
	}
}

func TestRepositoryFeaturesCacheKeyIncludesHost(t *testing.T) {
	const repo = "owner/repo"
	if repositoryFeaturesCacheKey(repo, "github.example.com") == repositoryFeaturesCacheKey(repo, "github.com") {
		t.Fatal("repository feature cache keys must differ across hosts")
	}
}
