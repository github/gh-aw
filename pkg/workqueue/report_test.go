package workqueue

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReportRenderEscapesText(t *testing.T) {
	document := report{Title: "Title", Children: []*reportNode{
		issueParagraph(issueLiteral("a_b *c* [d](e) <f> & | # ~ ! @user #aw_abc123 `x`"), issueLiteralCode("y`z")),
		{Type: "paragraph", Tainted: reportProvenance(false), Children: []*reportNode{issueLiteral("- item")}},
		{Type: "paragraph", Tainted: reportProvenance(false), Children: []*reportNode{issueLiteral("12. step")}},
		{Type: "details", Summary: "Sum <b> @me", Tainted: reportProvenance(false), Children: []*reportNode{{Type: "code_block", Language: "text", Value: "has ``` fence", Tainted: reportProvenance(true)}}},
	}}
	_, body, err := reportText{}.render(document)
	require.NoError(t, err)
	assert.Equal(t, strings.Join([]string{
		"a\\_b \\*c\\* \\[d\\](e) &lt;f&gt; &amp; \\| \\# \\~ \\! `@user` #aw_abc123 \\`x\\` ``y`z``",
		"\\- item",
		"12\\. step",
		"<details>\n<summary>Sum &lt;b&gt; <code>@me</code></summary>\n\n````text\nhas ``` fence\n````\n\n</details>",
	}, "\n\n"), body)
}

func TestReportRenderSizedReplacesAgentText(t *testing.T) {
	agent := strings.Repeat("agent text ", 7000)
	document := report{Title: "Sized", Children: []*reportNode{
		issueParagraph(issueLiteral("Framework line.")),
		issueParagraph(&reportNode{Type: "text", Value: agent, Tainted: reportProvenance(true)}),
		issueMarkerNode("gh-aw-work-queue-issue", "abc"),
	}}
	_, body, err := reportText{}.renderSized(document, reportMaxBody)
	require.NoError(t, err)
	assert.Equal(t, "Framework line.\n\nContent redacted to fit size limit.\n\n<!-- gh-aw-work-queue-issue:abc -->", body)
}

func TestReportRenderSizedRejectsProtectedOverflow(t *testing.T) {
	document := report{Title: "Sized", Children: []*reportNode{issueParagraph(issueLiteral(strings.Repeat("framework ", 7000)))}}
	_, _, err := reportText{}.renderSized(document, reportMaxBody)
	require.EqualError(t, err, "ERR_VALIDATION: Report body exceeds maximum length of 65536 characters; protected markers, footers, and framework content cannot be reduced")
}

func TestReportNormalizationRejectsInvalidNodes(t *testing.T) {
	for name, node := range map[string]*reportNode{
		"insecure link":   issueParagraph(issueLink("http://github.com/x", issueLiteral("x"))),
		"issue reference": issueParagraph(issueRef("0")),
		"marker name":     issueMarkerNode("1bad", "x"),
	} {
		_, _, err := reportText{}.render(report{Title: "T", Children: []*reportNode{node}})
		require.Error(t, err, name)
	}
	_, _, err := reportText{}.render(report{Title: " \u200b ", Children: nil})
	assert.EqualError(t, err, "Report title must not be empty")
}

func TestStripExecutionProvenance(t *testing.T) {
	assert.Equal(t, "keep <!-- note -->", stripExecutionProvenance("keep <!-- note --><!-- gh-aw-execution: {} -->  ", false))
	assert.Equal(t, "a <!-- gh-aw-tracker-id: x --> b", stripExecutionProvenance("a <!-- gh-aw-tracker-id: x --> b", false))
	assert.Equal(t, "a  b", stripExecutionProvenance("a <!-- gh-aw-tracker-id: x --> b", true))
	assert.Equal(t, "x <!-- gh-aw&#45;agentic-workflow: open", stripExecutionProvenance("x <!-- gh-aw-agentic-workflow: open", false))
}
