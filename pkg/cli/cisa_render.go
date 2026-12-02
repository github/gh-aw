package cli

// cisa_render.go: renders the CISA evidence report as Markdown aligned to the
// Secure Software Development Attestation Form sections.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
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
	w("- **Form:** [%s](%s)\n", r.FormVersion, cisaFormURL)
	w("- **Workflow run:** %s\n", cisaLink(strconv.FormatInt(r.RunID, 10), r.RunURL))
	w("- **Generated:** %s by gh-aw %s\n\n", cisaTime(r.GeneratedAt), cisaValue(r.GhAwVersion))

	w("## Section I: Type of attestation\n\n")
	w("- **Attestation:** [ ] New [ ] Revised\n")
	w("- **Scope:** [ ] Company-wide [ ] Individual product [ ] Multiple products or specific product versions\n\n")
	w("| Product name | Version number | Release/publish date |\n|---|---|---|\n")
	w("| %s | %s | %s |\n\n", cisaCell(r.Product), cisaCell(r.ProductVersion), cisaPlaceholder)

	w("## Section II: Software producer information\n\n")
	w("- **Company name:** %s\n", cisaValue(r.Producer))
	w("- **Address, website:** %s\n", cisaPlaceholder)
	w("- **Primary contact:** %s\n\n", cisaValue(r.Contact))

	w("## Section III: Practice evidence\n\n")
	w("Status reflects only this run: `observed` (supporting evidence found), `not-observed` (data collected, no supporting signal), `unknown` (not observable from this run).\n\n")
	w("| Clause | Practice | Related SSDF tasks | Run evidence |\n|---|---|---|---|\n")
	for _, c := range r.Clauses {
		w("| %s | %s | %s | `%s` |\n", c.ID, cisaCell(c.Title), strings.Join(c.SSDF, ", "), c.Status)
	}
	w("\n")
	for _, c := range r.Clauses {
		w("<details>\n<summary>Clause %s: %s (%s)</summary>\n\n", c.ID, c.Title, c.Status)
		if len(c.Evidence) == 0 {
			w("- No supporting evidence in this run.\n")
		}
		for _, e := range c.Evidence {
			w("- %s\n", e)
		}
		for _, n := range c.Notes {
			w("- _Note:_ %s\n", n)
		}
		w("\n</details>\n\n")
	}

	w("## Run provenance\n\n")
	w("| Field | Value |\n|---|---|\n")
	w("| Workflow | %s |\n", cisaCell(r.Workflow))
	w("| Workflow reference | %s |\n", cisaCell(r.WorkflowRef))
	w("| Event | %s |\n", cisaCell(r.Event))
	w("| Branch | %s |\n", cisaCell(r.Branch))
	w("| Head SHA | %s |\n", cisaCell(r.HeadSHA))
	w("| Conclusion | %s |\n", cisaCell(r.Conclusion))
	w("| Run created | %s |\n\n", cisaTime(r.RunCreatedAt))

	if len(r.Limitations) > 0 {
		w("## Limitations\n\n")
		for _, l := range r.Limitations {
			w("- %s\n", l)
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
	return strings.ReplaceAll(cisaValue(v), "|", "&#124;")
}

func cisaLink(text, url string) string {
	if url == "" {
		return text
	}
	return fmt.Sprintf("[%s](%s)", text, url)
}

func cisaTime(t time.Time) string {
	if t.IsZero() {
		return cisaPlaceholder
	}
	return t.UTC().Format(time.RFC3339)
}
