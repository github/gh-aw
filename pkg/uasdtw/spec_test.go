//go:build !integration

package uasdtw_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/github/gh-aw/pkg/uasdtw"
)

// TestSpec_PublicAPI_CompareExample exercises both documented options for a full comparison.
func TestSpec_PublicAPI_CompareExample(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options uasdtw.Options
	}{
		{name: "full with path", options: uasdtw.Options{IncludePath: true}},
		{name: "full with shared path", options: uasdtw.Options{IncludePath: true, Shared: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := uasdtw.Compare(context.Background(), nil, nil, "full", tt.options)
			assert.NoError(t, err)
		})
	}
}
