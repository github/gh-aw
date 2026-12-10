package cli

import (
	"fmt"
	"io"
)

// maxHTTPAPIResponseBytes caps JSON API responses read fully into memory from
// trusted hosts (GitHub API, Go module proxy). Legitimate responses are far
// smaller; the cap prevents a misbehaving or compromised endpoint from
// exhausting memory.
const maxHTTPAPIResponseBytes int64 = 32 << 20

// readLimitedBody reads all of r but fails when it holds more than limit bytes.
func readLimitedBody(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return body, nil
}
