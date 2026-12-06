//go:build !integration

package parser

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestDownloadFileViaRawURL_SizeLimit(t *testing.T) {
	tests := []struct {
		name      string
		envLimit  string
		size      int
		wantLimit int
	}{
		{name: "small file", size: 16},
		{name: "exactly at default limit", size: defaultMaxRawDownloadBytes},
		{name: "one byte over default limit", size: defaultMaxRawDownloadBytes + 1, wantLimit: defaultMaxRawDownloadBytes},
		{name: "exactly at configured limit", envLimit: "16", size: 16},
		{name: "one byte over configured limit", envLimit: "16", size: 17, wantLimit: 16},
		{name: "raised limit", envLimit: "10485761", size: defaultMaxRawDownloadBytes + 1},
		{name: "invalid limit uses default", envLimit: "invalid", size: defaultMaxRawDownloadBytes + 1, wantLimit: defaultMaxRawDownloadBytes},
		{name: "zero limit uses default", envLimit: "0", size: 16},
		{name: "overflowing limit uses default", envLimit: strconv.Itoa(math.MaxInt), size: 16},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(maxRawDownloadBytesEnv, tt.envLimit)
			withPublicAPIClient(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(strings.Repeat("x", tt.size))),
					Header:     make(http.Header),
				}, nil
			}))

			content, err := downloadFileViaRawURL(context.Background(), "owner", "repo", "file.md", "main")
			if tt.wantLimit != 0 {
				if err == nil {
					t.Fatalf("expected size limit error, got %d bytes", len(content))
				}
				if !strings.Contains(err.Error(), fmt.Sprintf("exceeds %d bytes", tt.wantLimit)) {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(content) != tt.size {
				t.Fatalf("content length = %d, want %d", len(content), tt.size)
			}
		})
	}
}
