package workqueue

import (
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// SanitizeOptions bounds and shapes SanitizeText.
type SanitizeOptions struct {
	// MaxLength bounds the result in runes (0 is DefaultSanitizeMaxLength).
	MaxLength int
	// WrapMentions code-wraps @login and @org/team mentions.
	WrapMentions bool
	// AllowedDomains are the URL hosts kept (with their subdomains); nil is
	// DefaultAllowedDomains of this process.
	AllowedDomains []string
}

// DefaultSanitizeMaxLength bounds sanitized text.
const DefaultSanitizeMaxLength = 524288

const sanitizeTruncationNotice = "\n[Content truncated due to length]"

var (
	sanitizeANSI        = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	sanitizeInvisible   = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f\x7f\u00ad\u034f\u200b-\u200f\u2060-\u2064\ufeff\u202a-\u202e\u2066-\u2069\U000E0000-\U000E007F]")
	sanitizeURL         = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s)]+`)
	sanitizeScriptURL   = regexp.MustCompile(`(?i)(^|[\s(\[])(?:data|javascript|vbscript):[^\s)]*`)
	sanitizeClosingRefs = regexp.MustCompile(`(?i)\b(?:fix|fixes|fixed|close|closes|closed|resolve|resolves|resolved)\s+#\w+`)
	sanitizeMention     = regexp.MustCompile("(^|[^A-Za-z0-9`])@([A-Za-z0-9][A-Za-z0-9-]{0,38}(?:/[A-Za-z0-9._-]+)?)")
	sanitizeTemplates   = strings.NewReplacer("{{", `\{\{`, "${", `\$\{`, "<%=", `\<%=`, "{#", `\{\#`, "{%", `\{\%`)
)

// defaultAllowedDomains are the GitHub domains every sanitized text may link.
var defaultAllowedDomains = []string{"github.com", "github.io", "githubusercontent.com", "githubassets.com", "github.dev", "codespaces.new"}

// DefaultAllowedDomains is GH_AW_ALLOWED_DOMAINS (comma list), else the GitHub
// domains, plus the hosts of GITHUB_SERVER_URL and GITHUB_API_URL.
func DefaultAllowedDomains(getenv func(string) string) []string {
	domains := defaultAllowedDomains
	if configured := getenv("GH_AW_ALLOWED_DOMAINS"); strings.TrimSpace(configured) != "" {
		domains = nil
		for domain := range strings.SplitSeq(configured, ",") {
			if domain = strings.ToLower(strings.TrimSpace(domain)); domain != "" {
				domains = append(domains, domain)
			}
		}
	}
	for _, variable := range []string{"GITHUB_SERVER_URL", "GITHUB_API_URL"} {
		if parsed, err := url.Parse(getenv(variable)); err == nil && parsed.Hostname() != "" {
			domains = append(domains, strings.ToLower(parsed.Hostname()))
		}
	}
	return domains
}

// SanitizeText neutralizes untrusted text for Issue cards, boards and the MCP
// read view: normalization, invisible and control characters, HTML comments and
// tags, non-allowlisted URLs, closing references, template syntax and (optionally)
// mentions, then the length bound.
func SanitizeText(text string, options SanitizeOptions) string {
	text = norm.NFKC.String(strings.ToValidUTF8(text, "\uFFFD"))
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = sanitizeANSI.ReplaceAllString(text, "")
	text = sanitizeInvisible.ReplaceAllString(text, "")
	text = stripHTMLComments(text)
	text = strings.NewReplacer("<", "(", ">", ")").Replace(text)
	domains := options.AllowedDomains
	if domains == nil {
		domains = DefaultAllowedDomains(os.Getenv)
	}
	text = sanitizeURL.ReplaceAllStringFunc(text, func(raw string) string {
		if allowedURL(raw, domains) {
			return raw
		}
		return "(redacted)"
	})
	text = sanitizeScriptURL.ReplaceAllString(text, "${1}(redacted)")
	text = sanitizeClosingRefs.ReplaceAllString(text, "`$0`")
	text = sanitizeTemplates.Replace(text)
	if options.WrapMentions {
		text = sanitizeMention.ReplaceAllString(text, "${1}`@${2}`")
	}
	limit := options.MaxLength
	if limit <= 0 {
		limit = DefaultSanitizeMaxLength
	}
	if utf8.RuneCountInString(text) > limit {
		runes := []rune(text)
		text = string(runes[:limit]) + sanitizeTruncationNotice
	}
	return strings.TrimFunc(text, jsWhitespace)
}

// stripHTMLComments removes <!-- … --> comments; an unterminated one runs to the end.
func stripHTMLComments(text string) string {
	var out strings.Builder
	for {
		start := strings.Index(text, "<!--")
		if start < 0 {
			out.WriteString(text)
			return out.String()
		}
		out.WriteString(text[:start])
		end := strings.Index(text[start+4:], "-->")
		if end < 0 {
			return out.String()
		}
		text = text[start+4+end+3:]
	}
}

// allowedURL keeps only https URLs whose host is an allowed domain or its subdomain.
func allowedURL(raw string, domains []string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.User != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, domain := range domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}
