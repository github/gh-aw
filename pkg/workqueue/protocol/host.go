package protocol

import (
	"cmp"
	"net/url"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/envutil"
)

var ResourceHostPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

// HttpsAuthority parses an https URL with no credentials, port, query or
// fragment whose lowercased host is a valid DNS name, or returns ok=false.
// The host keeps its original case; callers lowercase it.
func HttpsAuthority(raw string) (*url.URL, bool) {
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
	if authority == "" || strings.ToLower(authority) != host || !ResourceHostPattern.MatchString(host) {
		return nil, false
	}
	return parsed, true
}

// ExpectedGitHubHost is the host of serverURL (default https://github.com),
// which must be a bare https origin.
func ExpectedGitHubHost(serverURL string) (string, error) {
	serverURL = cmp.Or(serverURL, "https://github.com")
	server, ok := HttpsAuthority(serverURL)
	if !ok || (server.Path != "" && server.Path != "/") {
		return "", PlainError("Work queue requires a valid GITHUB_SERVER_URL")
	}
	return strings.ToLower(server.Hostname()), nil
}

// TrustedGitHubAPIURL reports whether apiURL is served by the GitHub host of
// serverURL (the host itself or api.<host>).
func TrustedGitHubAPIURL(serverURL, apiURL string) (bool, error) {
	host, err := ExpectedGitHubHost(serverURL)
	if err != nil {
		return false, err
	}
	api, ok := HttpsAuthority(apiURL)
	if !ok {
		return false, PlainError("Work queue requires a valid GITHUB_API_URL")
	}
	apiHost := strings.ToLower(api.Hostname())
	return apiHost == host || apiHost == "api."+host, nil
}

// ExpectedResourceHost is the GitHub host of this process's GITHUB_SERVER_URL.
func ExpectedResourceHost() (string, error) {
	host, err := ExpectedGitHubHost(envutil.GetStringFromEnv("GITHUB_SERVER_URL", "", nil))
	if err != nil {
		return "", QueueError("resource_invalid", "invalid GITHUB_SERVER_URL")
	}
	return host, nil
}
