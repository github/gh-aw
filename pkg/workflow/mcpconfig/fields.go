package mcpconfig

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var mcpConfigTypesLog = logger.New("workflow:mcp_config_types")

// WellKnownContainer represents a container configuration for a well-known command
type WellKnownContainer struct {
	Image      string // Container image (e.g., "node:lts-alpine")
	Entrypoint string // Entrypoint command (e.g., "npx")
}

// getWellKnownContainer returns the appropriate container configuration for well-known commands
// This enables automatic containerization of stdio MCP servers based on their command
func getWellKnownContainer(command string) *WellKnownContainer {
	wellKnownContainers := map[string]*WellKnownContainer{
		"npx": {
			Image:      constants.DefaultNodeAlpineLTSImage,
			Entrypoint: "npx",
		},
		"uvx": {
			Image:      constants.DefaultPythonAlpineLTSImage,
			Entrypoint: "uvx",
		},
	}

	container := wellKnownContainers[command]
	if container != nil {
		mcpConfigTypesLog.Printf("Found well-known container for command: command=%s, image=%s", command, container.Image)
	} else {
		mcpConfigTypesLog.Printf("No well-known container found for command: %s", command)
	}
	return container
}

// MapToolConfig reads typed fields from a server declaration.
type MapToolConfig map[string]any

func (m MapToolConfig) GetString(key string) (string, bool) {
	if value, exists := m[key]; exists {
		if str, ok := value.(string); ok {
			return str, true
		}
	}
	return "", false
}

func (m MapToolConfig) GetStringArray(key string) ([]string, bool) {
	if value, exists := m[key]; exists {
		if arr, ok := value.([]any); ok {
			result := make([]string, 0, len(arr))
			for _, item := range arr {
				if str, ok := item.(string); ok {
					result = append(result, str)
				}
			}
			return result, true
		}
		if arr, ok := value.([]string); ok {
			return arr, true
		}
	}
	return nil, false
}

func (m MapToolConfig) GetStringMap(key string) (map[string]string, bool) {
	if value, exists := m[key]; exists {
		if mapVal, ok := value.(map[string]any); ok {
			result := make(map[string]string)
			for k, v := range mapVal {
				if str, ok := v.(string); ok {
					result[k] = str
				}
			}
			return result, true
		}
		if mapVal, ok := value.(map[string]string); ok {
			return mapVal, true
		}
	}
	return nil, false
}

func (m MapToolConfig) GetAny(key string) (any, bool) {
	if value, exists := m[key]; exists {
		return value, true
	}
	return nil, false
}
