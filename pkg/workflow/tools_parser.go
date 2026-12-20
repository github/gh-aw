package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
)

func toAnySlice(ss []string) []any { return model.ToAnySlice(ss) }

// NewTools decodes tool declarations without applying defaults.
func NewTools(toolsMap map[string]any) *Tools { return toolconfig.Decode(toolsMap) }
