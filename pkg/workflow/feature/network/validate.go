package network

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/validationerror"
)

// ValidationError is a structured validation error produced by the network slice.
type ValidationError struct {
	validationerror.Payload
}

// Error renders the structured validation message.
func (e *ValidationError) Error() string {
	return validationerror.Format(fmt.Sprintf("Validation failed for field '%s'", e.Field), e.Payload, true)
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{
		Payload: validationerror.Payload{
			Field:      field,
			Value:      value,
			Reason:     reason,
			Suggestion: suggestion,
		},
	}
}

// ValidateStrict rejects standalone wildcard "*" in allowed domains when strict
// mode is enabled.
func ValidateStrict(cfg *Config) error {
	if cfg == nil {
		return errors.New("internal error: network permissions not initialized (this should not happen in normal operation)")
	}
	return cfg.ValidateStrict()
}

// ValidateStrict rejects standalone wildcard "*" in allowed domains when strict
// mode is enabled.
func (c Config) ValidateStrict() error {
	if slices.Contains(c.Allowed, "*") {
		return newValidationError(
			"network.allowed",
			"*",
			"strict mode: wildcard '*' is not allowed in network.allowed domains to prevent unrestricted internet access; expected explicit domains or ecosystem identifiers",
			"Use specific domains or supported ecosystem identifiers:\n\nnetwork:\n  allowed:\n    - github.com\n    - api.github.com\n    - python",
		)
	}
	return nil
}

// ValidateFirewall validates network firewall configuration dependencies.
func ValidateFirewall(cfg *Config) error {
	if cfg == nil {
		return nil
	}
	return cfg.ValidateFirewall()
}

// ValidateFirewall validates network firewall configuration dependencies.
func (c Config) ValidateFirewall() error {
	if c.Firewall == nil {
		return nil
	}
	if len(c.Firewall.AllowURLs) > 0 && !c.Firewall.SSLBump {
		return newValidationError(
			"network.firewall.allow-urls",
			"requires ssl-bump: true",
			"allow-urls requires ssl-bump: true to function. SSL Bump enables HTTPS content inspection, which is necessary for URL path filtering",
			"Enable SSL Bump in your firewall configuration:\n\nnetwork:\n  firewall:\n    ssl-bump: true\n    allow-urls:\n      - \"https://github.com/githubnext/*\"\n\nSee: "+string(constants.DocsNetworkURL),
		)
	}
	return nil
}

// ValidateAllowedDomains validates ecosystem identifiers and domain patterns in
// cfg.Allowed.
func ValidateAllowedDomains(
	cfg *Config,
	isKnownEcosystem func(string) bool,
	validEcosystems func() []string,
	failFast bool,
) error {
	if cfg == nil {
		return nil
	}
	return cfg.ValidateAllowedDomains(isKnownEcosystem, validEcosystems, failFast)
}

// ValidateAllowedDomains validates ecosystem identifiers and domain patterns in
// c.Allowed.
func (c Config) ValidateAllowedDomains(
	isKnownEcosystem func(string) bool,
	validEcosystems func() []string,
	failFast bool,
) error {
	if len(c.Allowed) == 0 {
		return nil
	}

	var errs []error
	for i, domain := range c.Allowed {
		if domain == "*" {
			continue
		}

		if IsEcosystemIdentifier(domain) {
			if isKnownEcosystem != nil && isKnownEcosystem(domain) {
				continue
			}
			suggestion := "Use a valid ecosystem identifier or a domain name containing a dot (e.g., 'example.com')."
			if validEcosystems != nil {
				suggestion += "\n\nValid ecosystem identifiers: " + strings.Join(validEcosystems(), ", ")
			}
			wrapped := fmt.Errorf("network.allowed[%d]: %w", i, newValidationError(
				"network.allowed",
				domain,
				fmt.Sprintf("'%s' is not a valid ecosystem identifier", domain),
				suggestion,
			))
			if failFast {
				return wrapped
			}
			errs = append(errs, wrapped)
			continue
		}

		if err := ValidateDomainPattern(domain); err != nil {
			wrapped := fmt.Errorf("network.allowed[%d]: %w", i, err)
			if failFast {
				return wrapped
			}
			errs = append(errs, wrapped)
		}
	}

	return errors.Join(errs...)
}

var isEcosystemIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// IsEcosystemIdentifier reports whether domain looks like a single-word
// ecosystem identifier (for example "defaults", "node", "dev-tools").
func IsEcosystemIdentifier(domain string) bool {
	return isEcosystemIdentifierPattern.MatchString(domain)
}

var domainPattern = regexp.MustCompile(`^(\*\.)?[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

// ValidateDomainPattern validates a single domain or wildcard domain pattern.
func ValidateDomainPattern(domain string) error { //nolint:largefunc // Domain validation preserves detailed diagnostics.
	if domain == "" {
		return newValidationError(
			"domain",
			"",
			"domain cannot be empty",
			"Provide a valid domain name. Examples:\n  - Plain domain: 'github.com'\n  - Wildcard: '*.github.com'\n  - With protocol: 'https://api.github.com'",
		)
	}

	if strings.Contains(domain, "://") {
		if !strings.HasPrefix(domain, "https://") && !strings.HasPrefix(domain, "http://") {
			return newValidationError(
				"domain",
				domain,
				"domain pattern has invalid protocol, only 'http://' and 'https://' are allowed",
				"Remove the invalid protocol or use 'http://' or 'https://'. Examples:\n  - 'https://api.github.com'\n  - 'http://example.com'\n  - 'github.com' (no protocol)",
			)
		}
	}

	domainWithoutProtocol := domain
	if after, ok := strings.CutPrefix(domain, "https://"); ok {
		domainWithoutProtocol = after
	} else if after, ok := strings.CutPrefix(domain, "http://"); ok {
		domainWithoutProtocol = after
	}

	if domainWithoutProtocol == "*" {
		return newValidationError(
			"domain",
			domain,
			"wildcard-only domain '*' is not allowed",
			"Use a specific wildcard pattern with a base domain. Examples:\n  - '*.example.com'\n  - '*.github.com'\n  - 'https://*.api.example.com'",
		)
	}

	if domainWithoutProtocol == "*." {
		return newValidationError(
			"domain",
			domain,
			"wildcard pattern must have a domain after '*.'",
			"Add a base domain after the wildcard. Examples:\n  - '*.example.com'\n  - '*.github.com'\n  - 'https://*.api.example.com'",
		)
	}

	if strings.Count(domainWithoutProtocol, "*") > 1 {
		return newValidationError(
			"domain",
			domain,
			"domain pattern contains multiple wildcards, only one wildcard at the start is allowed",
			"Use a single wildcard at the start of the domain. Examples:\n  - '*.example.com' ✓\n  - '*.*.example.com' ✗ (multiple wildcards)\n  - 'https://*.github.com' ✓",
		)
	}

	if strings.Contains(domainWithoutProtocol, "*") && !strings.HasPrefix(domainWithoutProtocol, "*.") {
		return newValidationError(
			"domain",
			domain,
			"wildcard must be at the start followed by a dot",
			"Move the wildcard to the beginning of the domain. Examples:\n  - '*.example.com' ✓\n  - 'example.*.com' ✗ (wildcard in middle)\n  - 'https://*.github.com' ✓",
		)
	}

	if strings.HasPrefix(domainWithoutProtocol, "*.") {
		baseDomain := domainWithoutProtocol[2:]
		if baseDomain == "" {
			return newValidationError(
				"domain",
				domain,
				"wildcard pattern must have a domain after '*.'",
				"Add a base domain after the wildcard. Examples:\n  - '*.example.com'\n  - '*.github.com'\n  - 'https://*.api.example.com'",
			)
		}
		if strings.HasPrefix(baseDomain, ".") {
			return newValidationError(
				"domain",
				domain,
				"wildcard pattern has invalid format (extra dot after wildcard)",
				"Use correct wildcard format. Examples:\n  - '*.example.com' ✓\n  - '*.*.example.com' ✗ (extra dot)\n  - 'https://*.github.com' ✓",
			)
		}
	}

	if !domainPattern.MatchString(domainWithoutProtocol) {
		if strings.HasSuffix(domainWithoutProtocol, ".") {
			return newValidationError(
				"domain",
				domain,
				"domain pattern cannot end with a dot",
				"Remove the trailing dot from the domain. Examples:\n  - 'example.com' ✓\n  - 'example.com.' ✗\n  - '*.github.com' ✓",
			)
		}
		if strings.Contains(domainWithoutProtocol, "..") {
			return newValidationError(
				"domain",
				domain,
				"domain pattern cannot contain consecutive dots",
				"Remove extra dots from the domain. Examples:\n  - 'api.example.com' ✓\n  - 'api..example.com' ✗\n  - 'sub.api.example.com' ✓",
			)
		}
		if strings.HasPrefix(domainWithoutProtocol, ".") && !strings.HasPrefix(domainWithoutProtocol, "*.") {
			return newValidationError(
				"domain",
				domain,
				"domain pattern cannot start with a dot (except for wildcard patterns)",
				"Remove the leading dot or use a wildcard. Examples:\n  - 'example.com' ✓\n  - '.example.com' ✗\n  - '*.example.com' ✓",
			)
		}
		for _, char := range domainWithoutProtocol {
			if (char < 'a' || char > 'z') &&
				(char < 'A' || char > 'Z') &&
				(char < '0' || char > '9') &&
				char != '-' && char != '.' && char != '*' {
				return newValidationError(
					"domain",
					domain,
					fmt.Sprintf("domain pattern contains invalid character '%c'", char),
					"Use only alphanumeric characters, hyphens, dots, and wildcards. Examples:\n  - 'api-v2.example.com' ✓\n  - 'api_v2.example.com' ✗ (underscore not allowed)\n  - '*.github.com' ✓",
				)
			}
		}
		return newValidationError(
			"domain",
			domain,
			"domain pattern is not a valid domain format",
			"Use a valid domain format. Examples:\n  - Plain: 'github.com', 'api.example.com'\n  - Wildcard: '*.github.com', '*.example.com'\n  - With protocol: 'https://api.github.com'",
		)
	}

	return nil
}

var hostedWebDomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

// ValidateHostedWebDomains validates a hosted-web allowed or blocked domain list.
func ValidateHostedWebDomains(field string, domains []string) error {
	seen := make(map[string]struct{}, len(domains))
	for _, domain := range domains {
		if _, ok := seen[domain]; ok {
			return fmt.Errorf("network.hosted-web.%s contains duplicate domain %q", field, domain)
		}
		seen[domain] = struct{}{}
		if err := ValidateHostedWebDomain(domain); err != nil {
			return err
		}
	}
	return nil
}

// ValidateHostedWebDomain validates a single hosted-web hostname.
func ValidateHostedWebDomain(domain string) error {
	if len(domain) > 253 {
		return fmt.Errorf("network.hosted-web domain %q must be 253 characters or fewer", domain)
	}
	if !hostedWebDomainPattern.MatchString(domain) || net.ParseIP(domain) != nil || domain == "localhost" {
		return fmt.Errorf("network.hosted-web domain %q must be a lowercase DNS hostname with at least two labels", domain)
	}
	return nil
}
