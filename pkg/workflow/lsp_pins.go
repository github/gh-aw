package workflow

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/github/gh-aw/pkg/sliceutil"
)

// LSPInstallPins overrides trusted built-in assets, independently of native server commands.
type LSPInstallPins struct {
	Image      *lspReleasePin  `json:"image,omitempty" yaml:"image,omitempty"`
	Java       *lspReleasePin  `json:"java,omitempty" yaml:"java,omitempty"`
	TypeScript *lspReleasePin  `json:"typescript,omitempty" yaml:"typescript,omitempty"`
	Markdown   *lspMarksmanPin `json:"markdown,omitempty" yaml:"markdown,omitempty"`
}

type lspReleasePin struct {
	Version string `json:"version" yaml:"version"`
	SHA256  string `json:"sha256" yaml:"sha256"`
}

type lspMarksmanPin struct {
	Version string            `json:"version" yaml:"version"`
	SHA256  map[string]string `json:"sha256" yaml:"sha256"`
}

var (
	lspSHA256Pattern          = regexp.MustCompile(`^[0-9a-f]{64}$`)
	lspNodeTagPattern         = regexp.MustCompile(`^[0-9][0-9A-Za-z._-]{0,127}$`)
	lspJDTVersionPattern      = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+-[0-9]{12}$`)
	lspNpmVersionPattern      = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$`)
	lspMarksmanVersionPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
)

func (pins LSPInstallPins) validate(builtins map[string]LSPServerConfig, agent, mcp, analysis bool) error {
	for _, entry := range []struct {
		name           string
		pin            *lspReleasePin
		versionPattern *regexp.Regexp
		selected       bool
	}{
		{"image", pins.Image, lspNodeTagPattern, mcp || analysis},
		{"java", pins.Java, lspJDTVersionPattern, agent && builtins["java"].Command != ""},
		{"typescript", pins.TypeScript, lspNpmVersionPattern, (agent || mcp || analysis) && builtins["typescript"].Command != ""},
	} {
		if entry.pin == nil {
			continue
		}
		field := "tools.lsp.pins." + entry.name
		if !entry.selected {
			return fmt.Errorf("%s requires the corresponding built-in LSP consumer", field)
		}
		if !entry.versionPattern.MatchString(entry.pin.Version) || !lspSHA256Pattern.MatchString(entry.pin.SHA256) {
			return fmt.Errorf("%s requires a literal release version and a 64-character lowercase hex SHA-256", field)
		}
	}
	if pin := pins.Markdown; pin != nil {
		if builtins["markdown"].Command == "" || (!agent && !mcp && !analysis) {
			return errors.New("tools.lsp.pins.markdown requires the built-in Markdown LSP")
		}
		if !lspMarksmanVersionPattern.MatchString(pin.Version) || len(pin.SHA256) == 0 {
			return errors.New("tools.lsp.pins.markdown requires a literal YYYY-MM-DD release and platform SHA-256 pins")
		}
		for _, platform := range sliceutil.SortedKeys(pin.SHA256) {
			switch platform {
			case "linux-x64", "linux-arm64", "macos":
			default:
				return fmt.Errorf("tools.lsp.pins.markdown.sha256: unsupported platform %q", platform)
			}
			if !lspSHA256Pattern.MatchString(pin.SHA256[platform]) {
				return fmt.Errorf("tools.lsp.pins.markdown.sha256.%s requires a 64-character lowercase hex SHA-256", platform)
			}
		}
	}
	return nil
}

func (data *WorkflowData) isolatedLSPImage() string {
	if pin := data.lspPins.Image; pin != nil {
		return "node:" + pin.Version + "@sha256:" + pin.SHA256
	}
	return isolatedLSPImage
}
