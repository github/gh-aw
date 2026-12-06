//go:build !integration

package parser

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDownloadFileViaRawURL_SizeLimit(t *testing.T) {
	tests := []struct {
		name    string
		size    int64
		wantErr bool
	}{
		{name: "small file", size: 16},
		{name: "exactly at limit", size: maxRawDownloadBytes},
		{name: "one byte over limit", size: maxRawDownloadBytes + 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withPublicAPIClient(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(strings.Repeat("x", int(tt.size)))),
					Header:     make(http.Header),
				}, nil
			}))

			content, err := downloadFileViaRawURL(context.Background(), "owner", "repo", "file.md", "main")
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected size limit error, got %d bytes", len(content))
				}
				if !strings.Contains(err.Error(), "exceeds") {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if int64(len(content)) != tt.size {
				t.Fatalf("content length = %d, want %d", len(content), tt.size)
			}
		})
	}
}
