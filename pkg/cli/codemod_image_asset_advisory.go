package cli

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var imageAssetAdvisoryLog = logger.New("cli:codemod_image_asset_advisory")

func getImageAssetAdvisoryCodemod() Codemod {
	return Codemod{
		ID:           "upload-asset-image-advisory",
		Name:         "Recommend pull request artifacts for images",
		Description:  "Recommends create-pull-request-artifact instead of committing PR screenshots to a Git branch with upload-asset",
		IntroducedIn: "1.5.0",
		Advise: func(frontmatter map[string]any) string {
			outputs, _ := frontmatter["safe-outputs"].(map[string]any)
			config, found := outputs["upload-asset"]
			if !found {
				config, found = outputs["upload-assets"]
			}
			if !found || !uploadAssetAllowsImages(config) {
				return ""
			}
			imageAssetAdvisoryLog.Print("upload-asset allows image files")
			return "safe-outputs.upload-asset can commit images to a Git branch and grow the repository. " +
				"For pull request screenshots, consider safe-outputs.create-pull-request-artifact with PNG attachments instead " +
				"(up to 3 attachments and 512 KiB combined per report); use Actions artifacts for larger files."
		},
	}
}

func uploadAssetAllowsImages(config any) bool {
	if config == nil {
		return true // The default allowlist is PNG and JPEG.
	}
	settings, ok := config.(map[string]any)
	if !ok {
		return false
	}
	rawExts, found := settings["allowed-exts"]
	if !found {
		return true
	}
	exts, ok := rawExts.([]any)
	if !ok {
		return false
	}
	hasExtension := false
	for _, ext := range exts {
		value, ok := ext.(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		hasExtension = true
		switch strings.ToLower(strings.TrimPrefix(trimmed, ".")) {
		case "apng", "avif", "bmp", "gif", "heic", "heif", "ico", "jfif", "jpeg", "jpg", "jxl", "png", "svg", "tif", "tiff", "webp":
			return true
		}
	}
	return !hasExtension // An empty allowlist falls back to the image defaults.
}
