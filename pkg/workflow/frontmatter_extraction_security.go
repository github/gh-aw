package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
)

var frontmatterExtractionSecurityLog = logger.New("workflow:frontmatter_extraction_security")

// extractNetworkPermissions extracts network permissions from frontmatter
func (c *Compiler) extractNetworkPermissions(frontmatter map[string]any) *NetworkPermissions {
	frontmatterExtractionSecurityLog.Print("Extracting network permissions from frontmatter")

	if network, exists := frontmatter["network"]; exists {
		if networkStr, ok := network.(string); ok {
			frontmatterExtractionSecurityLog.Printf("Network permissions string format: %s", networkStr)
			if networkStr == "defaults" {
				return &NetworkPermissions{
					Allowed:           []string{"defaults"},
					ExplicitlyDefined: true,
				}
			}
			frontmatterExtractionSecurityLog.Printf("Unknown network string format: %s", networkStr)
			return nil
		}

		if networkObj, ok := network.(map[string]any); ok {
			frontmatterExtractionSecurityLog.Printf("Network permissions object format with %d fields", len(networkObj))
			permissions := &NetworkPermissions{
				ExplicitlyDefined: true,
			}

			if allowed, hasAllowed := networkObj["allowed"]; hasAllowed {
				if allowedSlice, ok := allowed.([]any); ok {
					for _, domain := range allowedSlice {
						if domainStr, ok := domain.(string); ok {
							permissions.Allowed = append(permissions.Allowed, domainStr)
						}
					}
					frontmatterExtractionSecurityLog.Printf("Extracted %d allowed domains", len(permissions.Allowed))
				}
			}

			if allowedInput, hasAllowedInput := networkObj["allowed-input"]; hasAllowedInput {
				if allowedInputBool, ok := allowedInput.(bool); ok {
					permissions.AllowedInput = allowedInputBool
				}
			}

			if blocked, hasBlocked := networkObj["blocked"]; hasBlocked {
				if blockedSlice, ok := blocked.([]any); ok {
					for _, domain := range blockedSlice {
						if domainStr, ok := domain.(string); ok {
							permissions.Blocked = append(permissions.Blocked, domainStr)
						}
					}
					frontmatterExtractionSecurityLog.Printf("Extracted %d blocked domains", len(permissions.Blocked))
				}
			}

			if hostedWeb, hasHostedWeb := networkObj["hosted-web"]; hasHostedWeb {
				applyHostedWebPolicy(permissions, hostedWeb)
			}

			return permissions
		}
	}
	frontmatterExtractionSecurityLog.Print("No network permissions found in frontmatter")
	return nil
}

func applyHostedWebPolicy(permissions *NetworkPermissions, hostedWeb any) {
	if policy, ok := extractHostedWebPolicy(hostedWeb); ok {
		permissions.HostedWeb = policy
	} else {
		permissions.InvalidHostedWeb = true
		permissions.HostedWebRawValue = describeHostedWebValue(hostedWeb)
	}
}

func describeHostedWebValue(hostedWeb any) string {
	switch value := hostedWeb.(type) {
	case bool:
		return fmt.Sprintf("boolean %t", value)
	case string:
		return fmt.Sprintf("string %q", value)
	case []any:
		return "array"
	case nil:
		return "null"
	default:
		return fmt.Sprintf("%T", hostedWeb)
	}
}

// extractHostedWebPolicy accepts hosted-web: false for explicit disablement;
// enablement is represented by the object form, not by hosted-web: true.
func extractHostedWebPolicy(hostedWeb any) (*HostedWebPolicy, bool) {
	switch hostedWeb := hostedWeb.(type) {
	case bool:
		if !hostedWeb {
			return &HostedWebPolicy{}, true
		}
		return nil, false
	case map[string]any:
		policy := &HostedWebPolicy{Enabled: true}
		policy.Allowed = extractStringSlice(hostedWeb["allowed"])
		policy.Blocked = extractStringSlice(hostedWeb["blocked"])
		switch maxUses := hostedWeb["max-uses"].(type) {
		case int:
			policy.MaxUses = maxUses
		case uint64:
			policy.MaxUses = int(maxUses)
		case float64:
			policy.MaxUses = int(maxUses)
		}
		return policy, true
	}
	return nil, false
}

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
