package cli

import (
	"encoding/json"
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

// decodeLimitedJSON reads a JSON document from r with the readLimitedBody size
// cap, then unmarshals it into v. Use it for trusted-host responses that are
// decoded in full rather than streamed.
func decodeLimitedJSON(r io.Reader, v any) error {
	body, err := readLimitedBody(r, maxHTTPAPIResponseBytes)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}
