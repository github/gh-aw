//go:build !integration

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRenderCISAMarkdownSanitizesUntrustedText(t *testing.T) {
	const payload = "ok\n- forged bullet\r\n</details>\n<script>alert(1)</script>\n## Forged heading"
	report := CISAReport{
		Producer:       "- Evil Corp\n- injected",
		Product:        "Widget | </details>",
		ProductVersion: "1.0\n## v2",
		Contact:        "`code` [x](javascript:alert(1)) <img src=x>",
		Workflow:       "wf\n| injected | row |",
		RunID:          7,
		RunURL:         "javascript:alert(1)",
		Clauses: []CISAClause{{
			ID:       "1a",
			Title:    "Separate environments",
			Status:   CISAObserved,
			Evidence: []string{payload, "- leading dash", "1. ordered"},
			Notes:    []string{"note\n</details><script>x</script>"},
		}},
		Limitations: []string{"Missing data: " + payload},
	}
	md := renderCISAMarkdown(report)

	assert.Equal(t, 1, strings.Count(md, "<details>"), "only template details blocks should be present")
	assert.Equal(t, 1, strings.Count(md, "</details>"), "untrusted text must not close details blocks")
	for _, forbidden := range []string{"<script>", "<img", "[x](javascript:", "[7](", "\n- forged", "\n## Forged", "\n## v2", "\n- injected", "\n| injected", "- - leading", "- 1. ordered"} {
		assert.NotContains(t, md, forbidden)
	}
	for _, want := range []string{
		"- ok - forged bullet &lt;/details&gt; &lt;script&gt;alert(1)&lt;/script&gt; ## Forged heading\n",
		"- \\- leading dash\n",
		"- 1\\. ordered\n",
		"**Company name:** \\- Evil Corp - injected\n",
		"| Widget &#124; &lt;/details&gt; | 1.0 ## v2 |",
		"\\`code\\` \\[x\\](javascript:alert(1)) &lt;img src=x&gt;",
		"**Workflow run:** 7 (javascript:alert(1))",
	} {
		assert.Contains(t, md, want)
	}
}

func TestCISALinkAllowsHTTPSOnly(t *testing.T) {
	assert.Equal(t, "[42](https://github.com/o/r/actions/runs/42%29%28x)", cisaLink("42", "https://github.com/o/r/actions/runs/42)(x"))
	assert.Equal(t, "42 (data:text/html,&lt;b&gt;)", cisaLink("42", "data:text/html,<b>"))
	assert.Equal(t, "42", cisaLink("42", ""))
}
