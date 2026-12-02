package cli

// cisa_render.go: renders the CISA evidence report as Markdown aligned to the
// Secure Software Development Attestation Form sections.

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const cisaDisclaimer = "> [!IMPORTANT]\n" +
	"> This report is **evidence only**, generated from a single workflow run. It is **not** an attestation and does not\n" +
	"> state that any practice is met. The CISA form must be signed by the CEO or a designee with authority to bind the\n" +
	"> company, or be accompanied by an assessment from an approved third-party assessor organization (3PAO). Clauses\n" +
	"> marked `unknown` need evidence from outside this run."

const cisaPlaceholder = "_TBD_"

func renderCISAMarkdown(r CISAReport) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("# CISA Secure Software Development Attestation: Evidence Report\n\n")
	w("%s\n\n", cisaDisclaimer)
	w("- **Form:** [%s](%s)\n", cisaText(r.FormVersion), cisaFormURL)
	w("- **Workflow run:** %s\n", cisaLink(strconv.FormatInt(r.RunID, 10), r.RunURL))
	w("- **Generated:** %s by gh-aw %s\n\n", cisaTime(r.GeneratedAt), cisaValue(cisaText(r.GhAwVersion)))

	w("## Section I: Type of attestation\n\n")
	w("- **Attestation:** [ ] New [ ] Revised\n")
	w("- **Scope:** [ ] Company-wide [ ] Individual product [ ] Multiple products or specific product versions\n\n")
	w("| Product name | Version number | Release/publish date |\n|---|---|---|\n")
	w("| %s | %s | %s |\n\n", cisaCell(r.Product), cisaCell(r.ProductVersion), cisaPlaceholder)

	w("## Section II: Software producer information\n\n")
	w("- **Company name:** %s\n", cisaValue(cisaText(r.Producer)))
	w("- **Address, website:** %s\n", cisaPlaceholder)
	w("- **Primary contact:** %s\n\n", cisaValue(cisaText(r.Contact)))

	w("## Section III: Practice evidence\n\n")
	w("Status reflects only this run: `observed` (supporting evidence found), `not-observed` (data collected, no supporting signal), `unknown` (not observable from this run).\n\n")
	w("| Clause | Practice | Related SSDF tasks | Run evidence |\n|---|---|---|---|\n")
	for _, c := range r.Clauses {
		w("| %s | %s | %s | `%s` |\n", c.ID, cisaCell(c.Title), strings.Join(c.SSDF, ", "), c.Status)
	}
	w("\n")
	for _, c := range r.Clauses {
		w("<details>\n<summary>Clause %s: %s (%s)</summary>\n\n", c.ID, cisaText(c.Title), c.Status)
		if len(c.Evidence) == 0 {
			w("- No supporting evidence in this run.\n")
		}
		for _, e := range c.Evidence {
			w("- %s\n", cisaText(e))
		}
		for _, n := range c.Notes {
			w("- _Note:_ %s\n", cisaText(n))
		}
		w("\n</details>\n\n")
	}

	w("## Run provenance\n\n")
	w("| Field | Value |\n|---|---|\n")
	w("| Workflow | %s |\n", cisaCell(r.Workflow))
	w("| Workflow file | %s |\n", cisaCell(r.WorkflowRef))
	if r.CallerRef != "" {
		w("| Caller workflow reference | %s |\n", cisaCell(r.CallerRef))
	}
	w("| Event | %s |\n", cisaCell(r.Event))
	w("| Branch | %s |\n", cisaCell(r.Branch))
	w("| Head SHA | %s |\n", cisaCell(r.HeadSHA))
	w("| Conclusion | %s |\n", cisaCell(r.Conclusion))
	w("| Run created | %s |\n\n", cisaTime(r.RunCreatedAt))

	if len(r.Limitations) > 0 {
		w("## Limitations\n\n")
		for _, l := range r.Limitations {
			w("- %s\n", cisaText(l))
		}
		w("\n")
	}
	return b.String()
}

func cisaValue(v string) string {
	if strings.TrimSpace(v) == "" {
		return cisaPlaceholder
	}
	return v
}

func cisaCell(v string) string {
	return cisaValue(cisaText(v))
}

var (
	cisaMarkdownEscaper = strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;",
		"\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_",
		"[", "\\[", "]", "\\]", "|", "&#124;",
	)
	cisaOrderedListPrefix = regexp.MustCompile(`^(\d+)([.)])(\s|$)`)
)

// cisaText makes untrusted run or flag text safe to embed inline in the report:
// it collapses line breaks and control characters to single spaces, HTML-escapes
// tags and entities, and escapes Markdown that could start a link, code span,
// emphasis, table cell, heading or nested list.
func cisaText(v string) string {
	v = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(v, "\uFFFD"))), " ")
	v = cisaMarkdownEscaper.Replace(v)
	if v != "" && strings.ContainsRune("#-+=", rune(v[0])) {
		v = "\\" + v
	}
	return cisaOrderedListPrefix.ReplaceAllString(v, "$1\\$2$3")
}

// cisaLink renders a Markdown link only for http(s) URLs and otherwise falls
// back to escaped text.
func cisaLink(text, rawURL string) string {
	text = cisaText(text)
	if rawURL == "" {
		return text
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return text + " (" + cisaText(rawURL) + ")"
	}
	dest := strings.NewReplacer("(", "%28", ")", "%29", " ", "%20", "<", "%3C", ">", "%3E").Replace(u.String())
	return fmt.Sprintf("[%s](%s)", text, dest)
}

func cisaTime(t time.Time) string {
	if t.IsZero() {
		return cisaPlaceholder
	}
	return t.UTC().Format(time.RFC3339)
}
