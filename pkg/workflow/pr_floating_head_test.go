//go:build !integration

package workflow

import (
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckoutPullRequestFloatingHead(t *testing.T) {
	for _, value := range []bool{false, true} {
		t.Run(strconv.FormatBool(value), func(t *testing.T) {
			configs, err := ParseCheckoutConfigs(map[string]any{"pull-request-floating-head": value})
			require.NoError(t, err)
			require.Len(t, configs, 1)
			assert.Equal(t, value, configs[0].PullRequestFloatingHead)
		})
	}
	for _, value := range []any{"true", "${{ inputs.floating }}", 1, nil} {
		_, err := ParseCheckoutConfigs(map[string]any{"pull-request-floating-head": value})
		require.ErrorContains(t, err, "checkout.pull-request-floating-head must be a literal boolean")
	}
}

func TestPRCheckoutFloatingHeadEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name    string
		configs []*CheckoutConfig
		enabled bool
	}{
		{"default", nil, false},
		{"disabled", []*CheckoutConfig{{PullRequestFloatingHead: false}}, false},
		{"enabled", []*CheckoutConfig{{PullRequestFloatingHead: true}}, true},
		{"list", []*CheckoutConfig{nil, {}, {PullRequestFloatingHead: true}, {PullRequestFloatingHead: true}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, useRequire := range []bool{false, true} {
				var output strings.Builder
				writePRReadyForReviewCheckoutAction(&output, &WorkflowData{Slices: FeatureSlices{Checkout: checkout.Resolved{Entries: tc.configs}}}, useRequire)
				assert.Equal(t, tc.enabled, strings.Contains(output.String(), `GH_AW_PULL_REQUEST_FLOATING_HEAD: "true"`))
				assert.LessOrEqual(t, strings.Count(output.String(), "GH_AW_PULL_REQUEST_FLOATING_HEAD"), 1)
			}
		})
	}
}

func TestFloatingHeadDoesNotEnableDisabledPRCheckout(t *testing.T) {
	disabled := false
	data := &WorkflowData{
		Permissions: NewPermissionsContentsRead(),
		Slices:      FeatureSlices{Checkout: checkout.Resolved{Entries: []*CheckoutConfig{{PullRequestFloatingHead: true, PullRequest: &disabled}}}},
	}
	assert.False(t, ShouldGeneratePRCheckoutStep(data))
	data.Slices.Checkout.Entries[0].PullRequest = nil
	data.Triggers.hasPullRequestTarget = true
	assert.False(t, ShouldGeneratePRCheckoutStep(data))
}
