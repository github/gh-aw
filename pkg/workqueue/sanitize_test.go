package workqueue

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSanitizeTextNeutralizesUntrustedMarkup(t *testing.T) {
	input := "ping @octocat <b>x</b> fixes #12 http://evil.example/a https://github.com/o/r {{x}}"
	want := "ping `@octocat` (b)x(/b) `fixes #12` (redacted) https://github.com/o/r \\{\\{x}}"
	assert.Equal(t, want, SanitizeText(input, SanitizeOptions{WrapMentions: true, AllowedDomains: defaultAllowedDomains}))
}
