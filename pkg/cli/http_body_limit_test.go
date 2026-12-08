//go:build !integration

package cli

import (
	"strings"
	"testing"
)

func TestReadLimitedBody(t *testing.T) {
	t.Run("within limit", func(t *testing.T) {
		body, err := readLimitedBody(strings.NewReader("hello"), 5)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(body) != "hello" {
			t.Errorf("body = %q, want %q", body, "hello")
		}
	})

	t.Run("exceeds limit", func(t *testing.T) {
		_, err := readLimitedBody(strings.NewReader("hello!"), 5)
		if err == nil {
			t.Fatal("expected error for oversized body")
		}
		if !strings.Contains(err.Error(), "exceeds 5 bytes") {
			t.Errorf("error = %q, want it to mention the limit", err)
		}
	})
}
