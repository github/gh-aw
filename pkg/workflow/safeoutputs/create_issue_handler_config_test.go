//go:build !integration

package safeoutputs

import (
	"testing"
)

func TestParseIssueArtifactSize(t *testing.T) {
	for _, tc := range []struct {
		size string
		want int
	}{
		{"1mb", 1048576},
		{"512kb", 524288},
		{"1.5mb", 1572864},
		{"0.5KB", 512},
		{"2 MiB", 2097152},
		{" 1m ", 1048576},
		{"1GB", 1073741824},
		{"1GiB", 1073741824},
		{"1tb", 1099511627776},
		{"1B", 1},
		{"1024", 1024},
		{"1.0b", 1},
	} {
		t.Run(tc.size, func(t *testing.T) {
			got, err := ParseIssueArtifactSize(tc.size)
			if err != nil || got != tc.want {
				t.Fatalf("parseIssueArtifactSize(%q) = %d, %v; want %d", tc.size, got, err, tc.want)
			}
		})
	}
}
