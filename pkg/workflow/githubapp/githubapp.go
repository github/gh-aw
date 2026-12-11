// Package githubapp defines GitHub App token-minting configuration and parsing.
package githubapp

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("workflow:githubapp")

// Config holds configuration for GitHub App-based token minting.
type Config struct {
	// AppID holds the canonical "client-id" value. The deprecated "app-id" key is
	// accepted on input and normalized to "client-id" on output.
	AppID           string            `json:"client-id,omitempty" yaml:"client-id,omitempty"`                 // GitHub App client ID (or legacy app ID) (e.g., "${{ vars.APP_ID }}")
	PrivateKey      string            `json:"private-key,omitempty" yaml:"private-key,omitempty"`             // GitHub App private key (e.g., "${{ secrets.APP_PRIVATE_KEY }}")
	IgnoreIfMissing bool              `json:"ignore-if-missing,omitempty" yaml:"ignore-if-missing,omitempty"` // If true, skip token minting when client-id/private-key resolve empty
	Owner           string            `json:"owner,omitempty" yaml:"owner,omitempty"`                         // Optional: owner of the GitHub App installation (defaults to checkout.repository owner when derivable, otherwise current repository owner)
	Repositories    []string          `json:"repositories,omitempty" yaml:"repositories,omitempty"`           // Optional: comma or newline-separated list of repositories to grant access to
	Permissions     map[string]string `json:"permissions,omitempty" yaml:"permissions,omitempty"`             // Optional: extra permission-* fields to merge into the minted token (nested wins over job-level)
}

// Parse parses a GitHub App configuration block from a frontmatter map.
func Parse(appMap map[string]any) *Config {
	log.Print("Parsing GitHub App configuration")
	appConfig := &Config{}

	// Parse client-id/app-id (required)
	// Prefer client-id when both are provided; app-id is accepted for backward compatibility.
	if clientID, exists := appMap["client-id"]; exists {
		if clientIDStr, ok := clientID.(string); ok {
			appConfig.AppID = clientIDStr
		}
	} else if appID, exists := appMap["app-id"]; exists {
		if appIDStr, ok := appID.(string); ok {
			appConfig.AppID = appIDStr
		}
	}

	// Parse private-key (required)
	if privateKey, exists := appMap["private-key"]; exists {
		if privateKeyStr, ok := privateKey.(string); ok {
			appConfig.PrivateKey = privateKeyStr
		}
	}

	// Parse ignore-if-missing behavior (optional): true to skip minting when key inputs are empty
	if ignoreIfMissing, exists := appMap["ignore-if-missing"]; exists {
		if ignore, ok := ignoreIfMissing.(bool); ok {
			appConfig.IgnoreIfMissing = ignore
		} else {
			log.Printf("Ignoring github-app.ignore-if-missing: expected boolean, got %T", ignoreIfMissing)
		}
	}

	// Parse owner (optional)
	if owner, exists := appMap["owner"]; exists {
		if ownerStr, ok := owner.(string); ok {
			appConfig.Owner = ownerStr
		}
	}

	// Parse repositories (optional)
	if repos, exists := appMap["repositories"]; exists {
		switch reposArray := repos.(type) {
		case []any:
			var repoStrings []string
			for _, repo := range reposArray {
				if repoStr, ok := repo.(string); ok {
					repoStrings = append(repoStrings, repoStr)
				}
			}
			appConfig.Repositories = repoStrings
		case []string:
			appConfig.Repositories = append([]string(nil), reposArray...)
		}
	}

	// Parse permissions (optional) - extra permission-* fields to merge into the minted token
	if perms, exists := appMap["permissions"]; exists {
		switch permsMap := perms.(type) {
		case map[string]any:
			appConfig.Permissions = make(map[string]string, len(permsMap))
			for key, val := range permsMap {
				if valStr, ok := val.(string); ok {
					appConfig.Permissions[key] = valStr
				} else {
					log.Printf("Ignoring github-app.permissions[%q]: expected string value, got %T", key, val)
				}
			}
		case map[string]string:
			appConfig.Permissions = maps.Clone(permsMap)
		default:
			log.Printf("Ignoring github-app.permissions: expected object, got %T", perms)
		}
	}

	return appConfig
}

// ShouldIgnoreMissingKey reports whether token minting should be skipped when
// credentials resolve empty.
func (app *Config) ShouldIgnoreMissingKey() bool {
	if app == nil {
		return false
	}
	return app.IgnoreIfMissing
}

// HasRequiredCredentials reports whether both AppID and PrivateKey are non-empty
// after trimming whitespace.
func (app *Config) HasRequiredCredentials() bool {
	if app == nil {
		return false
	}
	return strings.TrimSpace(app.AppID) != "" && strings.TrimSpace(app.PrivateKey) != ""
}
