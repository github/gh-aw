//go:build !js && !wasm

package workqueue

import (
	"encoding/json"
	"fmt"
	"net/http"
)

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
