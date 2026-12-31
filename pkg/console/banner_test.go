//go:build !integration

package console

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatBanner(t *testing.T) {
	t.Parallel()
	banner := FormatBanner()

	// The logo spells out "Agentic" and "Workflows" in ASCII art
	assert.Contains(t, banner, "___", "FormatBanner() should contain ASCII art '___'")
	assert.Contains(t, banner, "/ _ \\", "FormatBanner() should contain ASCII art '/ _ \\'")

	lines := strings.Split(banner, "\n")
	assert.GreaterOrEqual(t, len(lines), 10, "FormatBanner() should have at least 10 lines")
}

func TestBannerLogoEmbedded(t *testing.T) {
	t.Parallel()
	require.NotEmpty(t, bannerLogo, "bannerLogo should not be empty")

	assert.Contains(t, bannerLogo, "___", "bannerLogo should contain ASCII art pattern '___'")
	assert.Contains(t, bannerLogo, "|", "bannerLogo should contain ASCII art pipe characters")
}

func TestBannerStyleInitialized(t *testing.T) {
	t.Parallel()
	banner := FormatBanner()
	require.NotEmpty(t, banner, "FormatBanner() should produce non-empty output")

	// In non-TTY mode, FormatBanner should return plain logo text.
	if !strings.Contains(banner, "\x1b[") {
		assert.Equal(t, strings.TrimRight(bannerLogo, "\n"), banner,
			"FormatBanner() should return plain logo text in non-TTY mode")
	}
}
