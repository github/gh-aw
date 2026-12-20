package toolconfig

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

// Playwright converts raw playwright tool configuration to model.PlaywrightToolConfig
func Playwright(val any) *model.PlaywrightToolConfig {
	if val == nil {
		toolsParserLog.Print("Playwright tool enabled with default configuration")
		return &model.PlaywrightToolConfig{}
	}
	toolsParserLog.Print("Parsing playwright tool configuration")

	if configMap, ok := val.(map[string]any); ok {
		// A custom mcp-servers.playwright entry (command, url, container, or type) is
		// merged into the same tools map under the "playwright" key. Don't misclassify
		// it as the built-in CLI tool: leave tools.Playwright nil so it is handled as a
		// regular custom MCP server instead.
		if hasMcp, _ := model.HasMCPConfig(configMap); hasMcp {
			toolsParserLog.Print("Playwright configuration has custom MCP fields; not treating as built-in CLI tool")
			return nil
		}

		config := &model.PlaywrightToolConfig{}

		// Handle version field - can be string or number
		switch versionNum := configMap["version"].(type) {
		case string:
			config.Version = versionNum
		case int:
			config.Version = strconv.Itoa(versionNum)
		case int64:
			config.Version = strconv.FormatInt(versionNum, 10)
		case uint:
			config.Version = strconv.FormatUint(uint64(versionNum), 10)
		case uint64:
			config.Version = strconv.FormatUint(versionNum, 10)
		case float64:
			config.Version = fmt.Sprintf("%g", versionNum)
		}

		// Handle mode field
		if mode, ok := configMap["mode"].(string); ok {
			config.Mode = mode
		}
		config.Args = slicedecode.ParseStringSliceAny(configMap["args"], toolsParserLog)
		browsers := configMap["browsers"]
		if entries, ok := browsers.([]any); ok {
			for _, entry := range entries {
				name, ok := entry.(string)
				if !ok || NormalizePlaywrightBrowser(name) == "" {
					config.BrowserListError = InvalidPlaywrightBrowser(fmt.Sprint(entry))
					break
				}
			}
		}
		config.Browsers = slicedecode.ParseStringSliceAny(browsers, toolsParserLog)

		return config
	}

	return &model.PlaywrightToolConfig{}
}

// NormalizePlaywrightBrowser returns the installation name, or empty for an unsupported browser.
func NormalizePlaywrightBrowser(browser string) string {
	switch strings.ToLower(strings.TrimSpace(browser)) {
	case "chrome", "chrome-for-testing", "chromium":
		return "chromium"
	case "firefox":
		return "firefox"
	case "webkit":
		return "webkit"
	default:
		return ""
	}
}

type browserError struct{ validationerror.Payload }

func (e *browserError) Error() string { return validationerror.FormatFieldError(e.Payload, true) }

// InvalidPlaywrightBrowser describes the first unsupported browser entry.
func InvalidPlaywrightBrowser(value string) error {
	return &browserError{validationerror.NewPayload(
		"tools.playwright.browsers",
		value,
		"unsupported browser; choose chrome, chrome-for-testing, chromium, firefox, or webkit",
		"Set browsers to a list containing supported Playwright browser names",
	)}
}
