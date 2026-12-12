package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
)

var frontmatterExtractionSecurityLog = logger.New("workflow:frontmatter_extraction_security")

func extractStringSlice(value any) []string {
	values, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value, ok := value.(string); ok {
			result = append(result, value)
		}
	}
	return result
}
