//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/logger"
)

var githubLog = logger.New("workqueue:github")

// GitHub sends one GitHub API request. Implementations return *HTTPError for a
// non-2xx response and *TransportError when no response arrived; they never retry.
type gitHub interface {
	Do(ctx context.Context, request apiRequest) (apiResponse, error)
}

// apiRequest is one REST or GraphQL request. Path is the API path with its
// query string (e.g. "/repos/o/r/issues?state=open"); GraphQL is POST /graphql.
type apiRequest struct {
	Method  string
	Path    string
	Body    any
	Headers map[string]string
}

// apiResponse is a successful (2xx) response.
type apiResponse struct {
	Status  int
	Headers http.Header
	Body    []byte
}

// httpError is a non-2xx GitHub response. Message is the body's "message".
type httpError struct {
	Method  string
	Path    string
	Status  int
	Message string
	Headers http.Header
	Body    []byte
}

func (e *httpError) Error() string {
	return fmt.Sprintf("GitHub API %s %s failed with HTTP %d: %s", e.Method, e.Path, e.Status, e.Message)
}

// transportError is a request that received no HTTP response.
type transportError struct {
	Method string
	Path   string
	Err    error
}

func (e *transportError) Error() string {
	return fmt.Sprintf("GitHub API %s %s failed before a response", e.Method, e.Path)
}

func (e *transportError) Unwrap() error { return e.Err }

// graphQLError is a GraphQL response carrying errors; Data holds any partial result.
type graphQLError struct {
	Errors []graphQLErrorItem
	Data   json.RawMessage
}

// graphQLErrorItem is one GraphQL error.
type graphQLErrorItem struct {
	Type    string `json:"type,omitempty"`
	Message string `json:"message"`
	Path    []any  `json:"path,omitempty"`
}

func (e *graphQLError) Error() string {
	if len(e.Errors) == 0 {
		return "GraphQL request failed"
	}
	return "GraphQL request failed: " + e.Errors[0].Message
}

// apiVersion is the REST API version requested where the JavaScript runtime pinned one.
const apiVersion = "2026-03-10"

// httpGitHub is the GitHub client of a token over net/http.
type httpGitHub struct {
	baseURL string
	token   string
	client  *http.Client
}

// newHTTPGitHub returns a client for apiURL (e.g. https://api.github.com) authenticated by token.
func newHTTPGitHub(apiURL, token string) gitHub {
	return &httpGitHub{baseURL: strings.TrimSuffix(apiURL, "/"), token: token, client: &http.Client{Timeout: 120 * time.Second}}
}

// graphQLURL maps the REST base to the GraphQL endpoint (GHES: /api/v3 → /api/graphql).
func (g *httpGitHub) url(path string) string {
	if path == "/graphql" && strings.HasSuffix(g.baseURL, "/api/v3") {
		return strings.TrimSuffix(g.baseURL, "/v3") + "/graphql"
	}
	return g.baseURL + path
}

func (g *httpGitHub) Do(ctx context.Context, request apiRequest) (apiResponse, error) {
	var body io.Reader
	if request.Body != nil {
		data, err := json.Marshal(request.Body)
		if err != nil {
			return apiResponse{}, err
		}
		body = bytes.NewReader(data)
	}
	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, g.url(request.Path), body)
	if err != nil {
		return apiResponse{}, err
	}
	httpRequest.Header.Set("Accept", "application/vnd.github+json")
	httpRequest.Header.Set("Authorization", "token "+g.token)
	httpRequest.Header.Set("User-Agent", "gh-aw-work-queue")
	if body != nil {
		httpRequest.Header.Set("Content-Type", "application/json")
	}
	for key, value := range request.Headers {
		httpRequest.Header.Set(key, value)
	}
	response, err := g.client.Do(httpRequest)
	if err != nil {
		githubLog.Printf("%s %s: no response", request.Method, request.Path)
		return apiResponse{}, &transportError{Method: request.Method, Path: request.Path, Err: err}
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxSnapshotParseBytes))
	if err != nil {
		return apiResponse{}, &transportError{Method: request.Method, Path: request.Path, Err: err}
	}
	githubLog.Printf("%s %s: HTTP %d", request.Method, request.Path, response.StatusCode)
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return apiResponse{}, newHTTPError(request, response.StatusCode, response.Header, data)
	}
	return apiResponse{Status: response.StatusCode, Headers: response.Header, Body: data}, nil
}

// newHTTPError builds the error of a non-2xx response.
func newHTTPError(request apiRequest, status int, headers http.Header, body []byte) *httpError {
	var message struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &message); err != nil {
		githubLog.Printf("HTTP %d response body is not a JSON error object: %v", status, err)
	}
	return &httpError{Method: request.Method, Path: request.Path, Status: status, Message: message.Message, Headers: headers, Body: body}
}

// httpStatus is the status of an *HTTPError, else 0.
func httpStatus(err error) int {
	var httpErr *httpError
	if errors.As(err, &httpErr) {
		return httpErr.Status
	}
	return 0
}

// restjson sends a REST request and decodes its JSON body into out (when non-nil).
func restjson(ctx context.Context, client gitHub, method, path string, body, out any, headers ...string) (apiResponse, error) {
	request := apiRequest{Method: method, Path: path, Body: body}
	if len(headers) > 0 {
		request.Headers = map[string]string{}
		for index := 0; index+1 < len(headers); index += 2 {
			request.Headers[headers[index]] = headers[index+1]
		}
	}
	response, err := client.Do(ctx, request)
	if err != nil {
		return response, err
	}
	if out != nil && len(bytes.TrimSpace(response.Body)) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(response.Body))
		decoder.UseNumber()
		if err := decoder.Decode(out); err != nil {
			return response, fmt.Errorf("invalid GitHub API response for %s %s: %w", method, path, err)
		}
	}
	return response, nil
}

// GraphQL runs a query and decodes its data into out; GraphQL errors return *GraphQLError.
func graphQL(ctx context.Context, client gitHub, query string, variables map[string]any, out any) error {
	if variables == nil {
		variables = map[string]any{}
	}
	var envelope struct {
		Data   json.RawMessage    `json:"data"`
		Errors []graphQLErrorItem `json:"errors"`
	}
	if _, err := restjson(ctx, client, http.MethodPost, "/graphql", map[string]any{"query": query, "variables": variables}, &envelope); err != nil {
		return err
	}
	if len(envelope.Errors) > 0 {
		return &graphQLError{Errors: envelope.Errors, Data: envelope.Data}
	}
	if out == nil || len(envelope.Data) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(envelope.Data))
	decoder.UseNumber()
	return decoder.Decode(out)
}

var nextLinkPattern = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// paginate collects every page of a list endpoint. itemsKey selects the array of
// an object response (e.g. "workflow_runs"); "" means the response is the array.
// maxItems bounds the result (0 is unbounded).
func paginate(ctx context.Context, client gitHub, path, itemsKey string, maxItems int) ([]json.RawMessage, error) {
	items := []json.RawMessage{}
	for path != "" {
		response, err := restjson(ctx, client, http.MethodGet, path, nil, nil)
		if err != nil {
			return nil, err
		}
		var page []json.RawMessage
		if itemsKey == "" {
			err = json.Unmarshal(response.Body, &page)
		} else {
			var object map[string]json.RawMessage
			if err = json.Unmarshal(response.Body, &object); err == nil {
				err = json.Unmarshal(object[itemsKey], &page)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("invalid GitHub API page for %s: %w", path, err)
		}
		items = append(items, page...)
		if maxItems > 0 && len(items) >= maxItems {
			return items[:maxItems], nil
		}
		path = ""
		if match := nextLinkPattern.FindStringSubmatch(response.Headers.Get("Link")); match != nil {
			path = apiPath(match[1])
		}
	}
	return items, nil
}

// apiPath strips the scheme and host (and a GHES /api/v3 prefix) of an absolute API URL.
func apiPath(link string) string {
	if index := strings.Index(link, "://"); index >= 0 {
		link = link[index+3:]
		if slash := strings.Index(link, "/"); slash >= 0 {
			link = link[slash:]
		} else {
			link = "/"
		}
	}
	return strings.TrimPrefix(link, "/api/v3")
}
