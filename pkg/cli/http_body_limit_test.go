//go:build !integration

package cli

import (
	"io"
	"strings"
	"testing"
)

// zeroReader yields remaining zero bytes without allocating them up front, so
// oversized-body tests do not need to build a large string.
type zeroReader struct {
	remaining int64
}

func (z *zeroReader) Read(p []byte) (int, error) {
	if z.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > z.remaining {
		p = p[:z.remaining]
	}
	clear(p)
	z.remaining -= int64(len(p))
	return len(p), nil
}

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

func TestDecodeLimitedJSON(t *testing.T) {
	t.Run("decodes within limit", func(t *testing.T) {
		var files []string
		if err := decodeLimitedJSON(strings.NewReader(`["a.md","b.md"]`), &files); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(files) != 2 || files[0] != "a.md" || files[1] != "b.md" {
			t.Errorf("files = %v, want [a.md b.md]", files)
		}
	})

	t.Run("rejects malformed JSON", func(t *testing.T) {
		var files []string
		if err := decodeLimitedJSON(strings.NewReader(`["a.md"`), &files); err == nil {
			t.Fatal("expected error for malformed JSON")
		}
	})

	t.Run("rejects oversized body before decoding", func(t *testing.T) {
		var files []string
		err := decodeLimitedJSON(&zeroReader{remaining: maxHTTPAPIResponseBytes + 1}, &files)
		if err == nil {
			t.Fatal("expected error for oversized body")
		}
		if !strings.Contains(err.Error(), "exceeds") {
			t.Errorf("error = %q, want it to report the size limit", err)
		}
	})
}
