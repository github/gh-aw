package toolconfig

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

// Bash distinguishes unrestricted (nil commands), disabled (empty commands) and invalid (nil config).
func Bash(val any) *model.BashToolConfig {
	switch v := val.(type) {
	case bool:
		if v {
			return &model.BashToolConfig{}
		}
		return &model.BashToolConfig{AllowedCommands: []string{}}
	case []any:
		return &model.BashToolConfig{AllowedCommands: slicedecode.ParseStringSliceAny(v, toolsParserLog)}
	default:
		return nil
	}
}
