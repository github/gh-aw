//go:build !integration

package actioncache

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCollectAdvisoryActionReferencesCoversAuthoredExtraUses(t *testing.T) {
	content := `---
on:
  issues:
  steps:
    - uses: owner/on-steps@v1.0.0
secret-masking:
  steps:
    - uses: owner/masking@v1.0.0
jobs:
  build:
    uses: owner/reusable/.github/workflows/build.yml@v1.0.0
safe-outputs:
  threat-detection:
    steps:
      - uses: owner/detection@v1.0.0
    post-steps:
      - uses: owner/detection-post@v1.0.0
  actions:
    label-it:
      uses: owner/wrapper@v1.0.0
---
Body
`
	var actions []string
	for _, reference := range collectAdvisoryActionReferences([]string{content}) {
		actions = append(actions, reference.action+"@"+reference.ref)
	}
	assert.ElementsMatch(t, []string{
		"owner/on-steps@v1.0.0", "owner/masking@v1.0.0", "owner/reusable/.github/workflows/build.yml@v1.0.0",
		"owner/detection@v1.0.0", "owner/detection-post@v1.0.0", "owner/wrapper@v1.0.0",
	}, actions)
}
