package workqueue

import (
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/envutil"
)

var resourceHostPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

// httpsAuthority parses an https URL with no credentials, port, query or
// fragment and returns it with its lowercase host, or ok=false.
func httpsAuthority(raw string) (*url.URL, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.User != nil || parsed.Port() != "" ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || strings.ContainsAny(raw, "?#") {
		return nil, false
	}
	authority := raw[len("https://"):]
	if index := strings.IndexAny(authority, "/?#"); index >= 0 {
		authority = authority[:index]
	}
	host := strings.ToLower(parsed.Hostname())
	if authority == "" || strings.ToLower(authority) != host || !resourceHostPattern.MatchString(host) {
		return nil, false
	}
	return parsed, true
}

// expectedGitHubHost is the host of serverURL (default https://github.com),
// which must be a bare https origin.
func expectedGitHubHost(serverURL string) (string, error) {
	if serverURL == "" {
		serverURL = "https://github.com"
	}
	server, ok := httpsAuthority(serverURL)
	if !ok || (server.Path != "" && server.Path != "/") {
		//nolint:staticcheck // ST1005: message is byte-identical to the former JavaScript error, pinned by goldens.
		return "", errors.New("Work queue requires a valid GITHUB_SERVER_URL")
	}
	return strings.ToLower(server.Hostname()), nil
}

// trustedGitHubAPIURL reports whether apiURL is served by the GitHub host of
// serverURL (the host itself or api.<host>).
func trustedGitHubAPIURL(serverURL, apiURL string) (bool, error) {
	host, err := expectedGitHubHost(serverURL)
	if err != nil {
		return false, err
	}
	api, ok := httpsAuthority(apiURL)
	if !ok {
		//nolint:staticcheck // ST1005: message is byte-identical to the former JavaScript error, pinned by goldens.
		return false, errors.New("Work queue requires a valid GITHUB_API_URL")
	}
	apiHost := strings.ToLower(api.Hostname())
	return apiHost == host || apiHost == "api."+host, nil
}

// expectedResourceHost is the GitHub host of this process's GITHUB_SERVER_URL.
func expectedResourceHost() (string, error) {
	host, err := expectedGitHubHost(envutil.GetStringFromEnv("GITHUB_SERVER_URL", "", nil))
	if err != nil {
		return "", queueError("resource_invalid", "invalid GITHUB_SERVER_URL")
	}
	return host, nil
}
