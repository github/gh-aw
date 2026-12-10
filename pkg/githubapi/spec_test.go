//go:build !integration

package githubapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/githubapi"
)

// TestSpec_PublicAPI_ClientOptions validates the documented behavior of
// ClientOptions as described in the githubapi README.md specification.
func TestSpec_PublicAPI_ClientOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		host      string
		authToken string
	}{
		{name: "GitHub.com values", host: "github.com", authToken: "token"},
		{name: "GHES values", host: "github.example.com", authToken: "app-token"},
		{name: "empty values", host: "", authToken: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opts := githubapi.ClientOptions(tt.host, tt.authToken)
			assert.Equal(t, tt.host, opts.Host,
				"ClientOptions should preserve the provided host value")
			assert.Equal(t, tt.authToken, opts.AuthToken,
				"ClientOptions should preserve the provided auth token value")
			assert.Equal(t, constants.DefaultHTTPClientTimeout, opts.Timeout,
				"ClientOptions should set Timeout to constants.DefaultHTTPClientTimeout")
		})
	}
}

// specRoundTripper supplies deterministic responses without network access.
type specRoundTripper func(*http.Request) (*http.Response, error)

func (f specRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type specResponseBody struct {
	io.Reader
	closed bool
}

func (b *specResponseBody) Close() error {
	b.closed = true
	return nil
}

// TestSpec_PublicAPI_GetPublicResponses validates the GetPublic section:
// request headers and context, unchanged success bodies, typed status errors,
// the 10 MiB response limit, and response closure on success and errors.
func TestSpec_PublicAPI_GetPublicResponses(t *testing.T) {
	t.Parallel()
	const limit = 10 << 20
	for _, tt := range []struct {
		name      string
		status    int
		body      string
		wantLarge bool
	}{
		{name: "preserves the successful body", status: http.StatusOK, body: " \n{\"result\":\"ok\"}\n "},
		{name: "accepts an empty successful body", status: http.StatusOK},
		{name: "only 200 is successful", status: http.StatusCreated, body: " created \n"},
		{name: "trims a non-200 body", status: http.StatusNotFound, body: " \nmissing\t "},
		{name: "accepts exactly 10 MiB", status: http.StatusOK, body: strings.Repeat("x", limit)},
		{name: "rejects more than 10 MiB", status: http.StatusOK, body: strings.Repeat("x", limit+1), wantLarge: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			body := &specResponseBody{Reader: strings.NewReader(tt.body)}
			type contextKey struct{}
			ctx := context.WithValue(t.Context(), contextKey{}, "specification context")
			client := &http.Client{Transport: specRoundTripper(func(request *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodGet, request.Method, "GetPublic must send a GET request")
				assert.Equal(t, "application/vnd.github+json", request.Header.Get("Accept"),
					"GetPublic must request the documented GitHub JSON representation")
				assert.Empty(t, request.Header.Get("Authorization"),
					"GetPublic must not add authorization")
				assert.Equal(t, "specification context", request.Context().Value(contextKey{}),
					"GetPublic must propagate the supplied context")
				return &http.Response{StatusCode: tt.status, Body: body, Header: make(http.Header)}, nil
			})}

			got, err := githubapi.GetPublic(ctx, client, "https://api.example.invalid/specification")
			assert.True(t, body.closed, "the response body must close on success and all response errors")
			switch {
			case tt.wantLarge:
				var sizeError *githubapi.ResponseTooLargeError
				require.ErrorAs(t, err, &sizeError, "an oversized response must return ResponseTooLargeError")
				assert.Equal(t, int64(limit), sizeError.Limit, "the reported limit must be 10 MiB in bytes")
				assert.NotEmpty(t, sizeError.Error(), "the size error must report the exceeded response limit")
			case tt.status != http.StatusOK:
				var statusError *githubapi.HTTPStatusError
				require.ErrorAs(t, err, &statusError, "a non-200 response must return HTTPStatusError")
				assert.Equal(t, tt.status, statusError.StatusCode, "the error must expose the response status")
				assert.Equal(t, strings.TrimSpace(tt.body), statusError.Body,
					"the error must expose the whitespace-trimmed response body")
			default:
				require.NoError(t, err, "a 200 response within the limit must succeed")
				assert.Equal(t, []byte(tt.body), got, "successful response bytes must remain unmodified")
			}
		})
	}
}

type specReadError struct {
	err error
}

func (r specReadError) Read([]byte) (int, error) {
	return 0, r.err
}

// TestSpec_PublicAPI_GetPublicBodyReadError validates the documented body-read
// error propagation and closure guarantees with an in-memory failing reader.
func TestSpec_PublicAPI_GetPublicBodyReadError(t *testing.T) {
	t.Parallel()
	readError := errors.New("specification body-read failure")
	body := &specResponseBody{Reader: specReadError{err: readError}}
	client := &http.Client{Transport: specRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header)}, nil
	})}

	_, err := githubapi.GetPublic(t.Context(), client, "https://api.example.invalid/specification")
	require.ErrorIs(t, err, readError, "the response body-read error must pass through")
	assert.True(t, body.closed, "the response body must close after a read error")
}

// TestSpec_PublicAPI_GetPublicRequestErrors validates request-error propagation
// and cancellation through the context-aware GET documented in GetPublic.
func TestSpec_PublicAPI_GetPublicRequestErrors(t *testing.T) {
	t.Parallel()
	transportError := errors.New("specification transport failure")
	for _, tt := range []struct {
		name      string
		cancel    bool
		wantError error
	}{
		{name: "transport failure", wantError: transportError},
		{name: "context cancellation", cancel: true, wantError: context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.cancel {
				cancel()
			}
			client := &http.Client{Transport: specRoundTripper(func(request *http.Request) (*http.Response, error) {
				if tt.cancel {
					return nil, request.Context().Err()
				}
				return nil, transportError
			})}
			_, err := githubapi.GetPublic(ctx, client, "https://api.example.invalid/specification")
			assert.ErrorIs(t, err, tt.wantError, "the underlying request error must remain available")
		})
	}
}

// TestSpec_Types_HTTPStatusError validates the exact Error format documented in
// Public API / Methods using the exported StatusCode and Body fields.
func TestSpec_Types_HTTPStatusError(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		status   int
		body     string
		expected string
	}{
		{name: "response body", status: 404, body: "missing", expected: "GitHub API returned 404: missing"},
		{name: "empty body", status: 503, expected: "GitHub API returned 503: "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := &githubapi.HTTPStatusError{StatusCode: tt.status, Body: tt.body}
			assert.Equal(t, tt.expected, err.Error(), "HTTPStatusError must use the documented message format")
		})
	}
}
