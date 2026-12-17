//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGithubDoSendsHeadersAndBody(t *testing.T) {
	t.Parallel()
	var got *http.Request
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("X-Test", "yes")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer server.Close()

	client := newHTTPGitHub(server.URL+"/", "secret-token")
	response, err := client.Do(context.Background(), apiRequest{
		Method: http.MethodPost, Path: "/repos/o/r/issues?state=open",
		Body: map[string]any{"title": "<a&b>"}, Headers: map[string]string{"X-GitHub-Api-Version": apiVersion},
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, response.Status)
	assert.Equal(t, "yes", response.Headers.Get("X-Test"))
	assert.JSONEq(t, `{"id":1}`, string(response.Body))

	require.NotNil(t, got)
	assert.Equal(t, http.MethodPost, got.Method)
	assert.Equal(t, "/repos/o/r/issues", got.URL.Path)
	assert.Equal(t, "state=open", got.URL.RawQuery)
	assert.Equal(t, "token secret-token", got.Header.Get("Authorization"))
	assert.Equal(t, "application/vnd.github+json", got.Header.Get("Accept"))
	assert.Equal(t, "gh-aw-work-queue", got.Header.Get("User-Agent"))
	assert.Equal(t, "application/json", got.Header.Get("Content-Type"))
	assert.Equal(t, "2026-03-10", got.Header.Get("X-GitHub-Api-Version"))
	var decoded map[string]string
	require.NoError(t, json.Unmarshal(body, &decoded))
	assert.Equal(t, "<a&b>", decoded["title"])
}

func TestGithubDoWithoutBodyOmitsContentType(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("Content-Type"))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	response, err := newHTTPGitHub(server.URL, "t").Do(context.Background(), apiRequest{Method: http.MethodGet, Path: "/x"})
	require.NoError(t, err)
	assert.Equal(t, http.StatusNoContent, response.Status)
}

func TestGithubGraphQLURL(t *testing.T) {
	t.Parallel()
	cases := []struct{ base, path, want string }{
		{"https://api.github.com", "/graphql", "https://api.github.com/graphql"},
		{"https://ghes.example/api/v3", "/graphql", "https://ghes.example/api/graphql"},
		{"https://ghes.example/api/v3", "/repos/o/r", "https://ghes.example/api/v3/repos/o/r"},
	}
	for _, c := range cases {
		g := &httpGitHub{baseURL: c.base}
		assert.Equal(t, c.want, g.url(c.path))
	}
}

func TestGithubHTTPError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		status  int
		body    string
		message string
	}{
		{"not found", http.StatusNotFound, `{"message":"Not Found"}`, "Not Found"},
		{"server error non-json", http.StatusBadGateway, `oops`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-GitHub-Request-Id", "ABCD:1234")
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer server.Close()
			_, err := newHTTPGitHub(server.URL, "t").Do(context.Background(), apiRequest{Method: http.MethodGet, Path: "/repos/o/r"})
			var httpErr *httpError
			require.ErrorAs(t, err, &httpErr)
			assert.Equal(t, c.status, httpErr.Status)
			assert.Equal(t, c.message, httpErr.Message)
			assert.Equal(t, "ABCD:1234", httpErr.Headers.Get("X-GitHub-Request-Id"))
			assert.Equal(t, c.body, string(httpErr.Body))
			assert.Equal(t, fmt.Sprintf("GitHub API GET /repos/o/r failed with HTTP %d: %s", c.status, c.message), err.Error())
			assert.Equal(t, c.status, httpStatus(err))
		})
	}
	assert.Equal(t, 0, httpStatus(errors.New("other")))
}

func TestGithubTransportError(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()
	_, err := newHTTPGitHub(url, "t").Do(context.Background(), apiRequest{Method: http.MethodGet, Path: "/x"})
	var transport *transportError
	require.ErrorAs(t, err, &transport)
	assert.Equal(t, "GitHub API GET /x failed before a response", err.Error())
	require.Error(t, errors.Unwrap(err))
	assert.Equal(t, 0, httpStatus(err))
}

func TestGithubRestJSONDecodesAndRejectsInvalid(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "v", r.Header.Get("X-Extra"))
		if r.URL.Path == "/bad" {
			_, _ = w.Write([]byte(`{`))
			return
		}
		_, _ = w.Write([]byte(`{"n":9007199254740993}`))
	}))
	defer server.Close()
	client := newHTTPGitHub(server.URL, "t")
	var out map[string]any
	_, err := restjson(context.Background(), client, http.MethodGet, "/ok", nil, &out, "X-Extra", "v")
	require.NoError(t, err)
	assert.Equal(t, json.Number("9007199254740993"), out["n"])
	_, err = restjson(context.Background(), client, http.MethodGet, "/bad", nil, &out, "X-Extra", "v")
	require.ErrorContains(t, err, "invalid GitHub API response for GET /bad")
}

func TestGithubGraphQL(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/graphql", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&request)) {
			return
		}
		if request.Query == "fail" {
			_, _ = w.Write([]byte(`{"data":{"partial":1},"errors":[{"type":"NOT_FOUND","message":"missing","path":["repository"]}]}`))
			return
		}
		assert.NotNil(t, request.Variables)
		_, _ = w.Write([]byte(`{"data":{"viewer":{"login":"octo"}}}`))
	}))
	defer server.Close()
	client := newHTTPGitHub(server.URL, "t")

	var out struct {
		Viewer struct{ Login string } `json:"viewer"`
	}
	require.NoError(t, graphQL(context.Background(), client, "ok", nil, &out))
	assert.Equal(t, "octo", out.Viewer.Login)

	err := graphQL(context.Background(), client, "fail", map[string]any{"a": 1}, nil)
	var gqlErr *graphQLError
	require.ErrorAs(t, err, &gqlErr)
	assert.Equal(t, "GraphQL request failed: missing", err.Error())
	require.Len(t, gqlErr.Errors, 1)
	assert.Equal(t, "NOT_FOUND", gqlErr.Errors[0].Type)
	assert.JSONEq(t, `{"partial":1}`, string(gqlErr.Data))
	assert.Equal(t, "GraphQL request failed", (&graphQLError{}).Error())
}

func TestGithubPaginate(t *testing.T) {
	t.Parallel()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "":
			w.Header().Set("Link", fmt.Sprintf(`<%s/api/v3/runs?page=2>; rel="next", <%s/runs?page=3>; rel="last"`, server.URL, server.URL))
			_, _ = w.Write([]byte(`{"workflow_runs":[1,2]}`))
		case "2":
			w.Header().Set("Link", fmt.Sprintf(`<%s/runs?page=3>; rel="next"`, server.URL))
			_, _ = w.Write([]byte(`{"workflow_runs":[3]}`))
		case "3":
			_, _ = w.Write([]byte(`{"workflow_runs":[4,5]}`))
		}
	}))
	defer server.Close()
	client := newHTTPGitHub(server.URL, "t")

	items, err := paginate(context.Background(), client, "/runs", "workflow_runs", 0)
	require.NoError(t, err)
	var got []string
	for _, item := range items {
		got = append(got, string(item))
	}
	assert.Equal(t, []string{"1", "2", "3", "4", "5"}, got)

	items, err = paginate(context.Background(), client, "/runs", "workflow_runs", 3)
	require.NoError(t, err)
	assert.Len(t, items, 3)
}

func TestGithubPaginateArrayAndErrors(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/array":
			_, _ = w.Write([]byte(`["a"]`))
		case "/object":
			_, _ = w.Write([]byte(`{"x":1}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	client := newHTTPGitHub(server.URL, "t")
	items, err := paginate(context.Background(), client, "/array", "", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	_, err = paginate(context.Background(), client, "/object", "", 0)
	require.ErrorContains(t, err, "invalid GitHub API page for /object")
	_, err = paginate(context.Background(), client, "/fail", "", 0)
	assert.Equal(t, http.StatusInternalServerError, httpStatus(err))
}

func TestGithubAPIPath(t *testing.T) {
	t.Parallel()
	for link, want := range map[string]string{
		"https://api.github.com/repos/o/r?page=2":  "/repos/o/r?page=2",
		"https://ghes.example/api/v3/repos?page=2": "/repos?page=2",
		"https://host":     "/",
		"/relative?page=2": "/relative?page=2",
	} {
		assert.Equal(t, want, apiPath(link), link)
	}
}
