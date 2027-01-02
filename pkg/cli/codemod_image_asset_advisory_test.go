//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImageAssetAdvisoryCodemod(t *testing.T) {
	t.Parallel()

	codemod := getImageAssetAdvisoryCodemod()
	for _, tt := range []struct {
		name        string
		safeOutputs string
		wantAdvice  bool
	}{
		{"default image formats", "upload-asset: null", true},
		{"legacy key", "upload-assets: {}", true},
		{"empty allowlist uses defaults", "upload-asset: {allowed-exts: []}", true},
		{"mixed allowlist", "upload-asset: {allowed-exts: [.pdf, .SVG]}", true},
		{"jfif", "upload-asset: {allowed-exts: [.jfif]}", true},
		{"heic", "upload-asset: {allowed-exts: [.heic]}", true},
		{"heif", "upload-asset: {allowed-exts: [.heif]}", true},
		{"jxl", "upload-asset: {allowed-exts: [.jxl]}", true},
		{"non-image allowlist", "upload-asset: {allowed-exts: [.pdf, .json]}", false},
		{"disabled", "upload-asset: false", false},
		{"canonical takes precedence", "upload-assets: null, upload-asset: false", false},
		{"already uses artifacts", "create-pull-request-artifact: null", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			document, err := aw.Parse("---\nsafe-outputs: {" + tt.safeOutputs + "}\n---\n")
			require.NoError(t, err)
			advice := codemod.Advise(document.Frontmatter)
			if tt.wantAdvice {
				assert.Contains(t, advice, "safe-outputs.create-pull-request-artifact")
				assert.Contains(t, advice, "3 attachments and 512 KiB combined")
			} else {
				assert.Empty(t, advice)
			}
		})
	}
}

func TestFixImageAssetAdvisory(t *testing.T) {
	for _, tt := range []struct {
		name      string
		key       string
		write     bool
		disabled  []string
		wantCount int
		wantFix   bool
	}{
		{name: "dry run", key: "upload-asset", wantCount: 1},
		{name: "write mode", key: "upload-asset", write: true, wantCount: 1},
		{name: "legacy rename also applies", key: "upload-assets", write: true, wantCount: 1, wantFix: true},
		{name: "disabled advisory", key: "upload-asset", write: true, disabled: []string{"upload-asset-image-advisory"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "screenshots.md")
			content := "---\nsafe-outputs:\n  " + tt.key + ": null # Keep publishing screenshots\n---\n\n# Review screenshots\n"
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			codemods, err := GetCodemods(tt.disabled)
			require.NoError(t, err)

			_, stderr := captureOutput(t, func() error {
				fixed, _, err := processWorkflowFileWithInfo(path, codemods, tt.write, false)
				assert.Equal(t, tt.wantFix, fixed)
				return err
			})
			assert.Equal(t, tt.wantCount, strings.Count(stderr, "safe-outputs.create-pull-request-artifact"))
			if tt.wantCount > 0 {
				assert.Contains(t, stderr, "screenshots.md:")
				assert.Contains(t, stderr, "grow the repository")
			}

			got, err := os.ReadFile(path)
			require.NoError(t, err)
			if tt.wantFix {
				content = strings.Replace(content, "upload-assets:", "upload-asset:", 1)
			}
			assert.Equal(t, content, string(got))
		})
	}
}
