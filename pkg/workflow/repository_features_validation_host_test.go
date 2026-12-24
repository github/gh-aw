//go:build !integration

package workflow

import (
	"io"
	"net/http"
	"strings"
	"testing"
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

	t.Setenv("GH_HOST", "github.com")
	t.Setenv("GH_TOKEN", "test-token")
	t.Setenv("GH_ENTERPRISE_TOKEN", "test-token")
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	tests := []struct {
		name  string
		body  string
		check func(string, string) (bool, error)
	}{
		{
			name:  "discussions GraphQL",
			body:  `{"data":{"repository":{"hasDiscussionsEnabled":true}}}`,
			check: checkRepositoryHasDiscussionsUncachedOnHost,
		},
		{
			name:  "issues REST",
			body:  `{"has_issues":true}`,
			check: checkRepositoryHasIssuesUncachedOnHost,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &hostRecordingRoundTripper{body: tt.body}
			previous := http.DefaultTransport
			http.DefaultTransport = transport
			t.Cleanup(func() { http.DefaultTransport = previous })

			enabled, err := tt.check("owner/repo", host)
			if err != nil || !enabled {
				t.Fatalf("feature check = %v, %v; want true, nil", enabled, err)
			}
			if transport.host != host {
				t.Errorf("feature check queried host %q, want %q", transport.host, host)
			}
		})
	}
}

func TestGetCurrentRepositoryUncachedPreservesQualifiedHost(t *testing.T) {
	t.Setenv("GH_REPO", "github.example.com/owner/repo")
	t.Setenv("GH_HOST", "github.com")

	repo, err := getCurrentRepositoryUncached()
	if err != nil {
		t.Fatal(err)
	}
	if repo.name != "owner/repo" || repo.host != "github.example.com" {
		t.Errorf("repository = %#v, want owner/repo on github.example.com", repo)
	}
}

func TestRepositoryFeaturesCacheKeyIncludesHost(t *testing.T) {
	const repo = "owner/repo"
	if repositoryFeaturesCacheKey(repo, "github.example.com") == repositoryFeaturesCacheKey(repo, "github.com") {
		t.Fatal("repository feature cache keys must differ across hosts")
	}
}

func TestCompilerRepositoryFeaturesUseInstanceHost(t *testing.T) {
	t.Setenv("GH_REPO", "owner/repo")
	t.Setenv("GH_HOST", "")
	for _, host := range []string{"github.example.com", "github.com"} {
		c := NewCompiler(WithDefaultGHHost(host))
		repo, err := currentRepositoryDetails(c.requestContext(c.ctx))
		if err != nil {
			t.Fatal(err)
		}

		if repo.name != "owner/repo" || repo.host != host {
			t.Fatalf("repository = %#v, want owner/repo on %s", repo, host)
		}
	}
	t.Setenv("GH_REPO", "github.example.com/owner/repo")
	t.Setenv("GH_HOST", "github.com")
	compiler := NewCompiler()
	repo, err := currentRepositoryDetails(compiler.requestContext(compiler.ctx))
	if err != nil {
		t.Fatal(err)
	}
	if repo.host != "github.example.com" {
		t.Fatalf("repository = %#v, want explicit repository host", repo)
	}
}

func TestCompilerRepositoryFeaturesExplicitRepoBypassesCache(t *testing.T) {
	t.Setenv("GH_REPO", "github.example.com/owner/repo")
	t.Setenv("GH_HOST", "github.com")
	currentRepositoryCache.Override(currentRepository{name: "other/repo", host: "github.com"}, nil)
	t.Cleanup(currentRepositoryCache.Reset)

	compiler := NewCompiler(WithDefaultGHHost(""))
	repo, err := currentRepositoryDetails(compiler.requestContext(compiler.ctx))
	if err != nil {
		t.Fatal(err)
	}
	if repo.name != "owner/repo" || repo.host != "github.example.com" {
		t.Fatalf("repository = %#v, want explicit repository and host", repo)
	}
}
