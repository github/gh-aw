package workqueue

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Issue and comment Markdown (the subset of report_ast.cjs queue Issues use).
// A markdown writer emits fixed-shape blocks. Trusted text is the projector's
// own and is only escaped; ledger text is hardened, redacted, escaped and its
// mentions neutralized before it reaches the body. Markers come last.

// reportMaxBody bounds a rendered Issue or comment body (UTF-16 code units).
const reportMaxBody = 65536

// reportSizeNotice replaces ledger sections cut to fit the size limit.
const reportSizeNotice = "Content redacted to fit size limit."

// reportError is a failure of the rendering pipeline (message only).
func reportError(message string) error { return errors.New(message) }

// reportText normalizes report strings with the secrets of one publication.
type reportText struct{ secrets []string }

// markdown is one body being written: rendered blocks joined by blank lines.
type markdown struct {
	text   reportText
	blocks []string
	// sections are the [start, end) block ranges of ledger-origin sections, cut
	// last first when the body exceeds reportMaxBody.
	sections [][2]int
	err      error
}

func (m *markdown) fail(err error) {
	if m.err == nil {
		m.err = err
	}
}

func (m *markdown) add(block string) {
	if block != "" {
		m.blocks = append(m.blocks, block)
	}
}

func (m *markdown) String() string { return strings.Join(m.blocks, "\n\n") }

// nested renders build into blocks of their own, for list items, quotes and details.
func (m *markdown) nested(build func(*markdown)) string {
	inner := &markdown{text: m.text}
	build(inner)
	m.fail(inner.err)
	return inner.String()
}

// line builds one run of inlines; consecutive text is escaped as one run.
type line struct {
	text    reportText
	out     strings.Builder
	pending strings.Builder
	err     error
}

func (l *line) fail(err error) {
	if l.err == nil {
		l.err = err
	}
}

// emit writes a rendered fragment; adjacent code spans are kept apart.
func (l *line) emit(fragment string) {
	if strings.HasSuffix(l.out.String(), "`") && strings.HasPrefix(fragment, "`") {
		l.out.WriteByte(' ')
	}
	l.out.WriteString(fragment)
}

func (l *line) flush() {
	if l.pending.Len() > 0 {
		l.emit(escapeReportText(reportCollapse(l.pending.String())))
		l.pending.Reset()
	}
}

// ledgerValue is value hardened and redacted, whitespace collapsed.
func (l *line) ledgerValue(value string) string {
	normalized, err := l.text.normalize(value, true)
	l.fail(err)
	return reportCollapse(normalized)
}

// trusted appends projector text.
func (l *line) trusted(value string) *line {
	l.pending.WriteString(value)
	return l
}

// ledger appends ledger-origin text.
func (l *line) ledger(value string) *line {
	l.pending.WriteString(l.ledgerValue(value))
	return l
}

func (l *line) strong(value string) *line {
	l.flush()
	l.emit("**" + escapeReportText(value) + "**")
	return l
}

func (l *line) code(value string) *line {
	if value = reportCollapse(value); value != "" {
		l.flush()
		fence := reportFence(value, 1)
		padding := ""
		if strings.Trim(value, " ") != "" && (strings.HasPrefix(value, "`") || strings.HasPrefix(value, " ") || strings.HasSuffix(value, "`") || strings.HasSuffix(value, " ")) {
			padding = " "
		}
		l.emit(fence + padding + value + padding + fence)
	}
	return l
}

// ledgerCode appends ledger-origin text as a code span.
func (l *line) ledgerCode(value string) *line { return l.code(l.ledgerValue(value)) }

// ref appends an Issue reference #number.
func (l *line) ref(number string) *line {
	if !reportIssueNumber.MatchString(number) {
		l.fail(reportError("Invalid report issue reference"))
		return l
	}
	l.flush()
	l.emit("#" + number)
	return l
}

// link appends [text](url); url is built by the projector.
func (l *line) link(url string, text func(*line)) *line {
	inner := &line{text: l.text}
	text(inner)
	l.fail(inner.err)
	if rendered := inner.String(); rendered != "" {
		l.flush()
		l.emit("[" + rendered + "](" + reportURLEscaper.Replace(url) + ")")
	}
	return l
}

func (l *line) String() string {
	l.flush()
	return l.out.String()
}

// inline renders build as one trimmed line.
func (m *markdown) inline(build func(*line)) string {
	l := &line{text: m.text}
	build(l)
	m.fail(l.err)
	return reportTrim(l.String())
}

func (m *markdown) paragraph(build func(*line)) { m.add(m.inline(build)) }

func (m *markdown) heading(text string) {
	m.add("### " + reportTrim(escapeReportText(text)))
}

// list writes one bullet per item; an item may hold several blocks.
func (m *markdown) list(items ...func(*markdown)) {
	rendered := []string{}
	for _, item := range items {
		if value := m.nested(item); value != "" {
			rendered = append(rendered, "- "+strings.ReplaceAll(value, "\n", "\n  "))
		}
	}
	m.add(strings.Join(rendered, "\n"))
}

func (m *markdown) quote(build func(*markdown)) {
	value := m.nested(build)
	if value == "" {
		return
	}
	lines := strings.Split(value, "\n")
	for index, text := range lines {
		if text == "" {
			lines[index] = ">"
		} else {
			lines[index] = "> " + text
		}
	}
	m.add(strings.Join(lines, "\n"))
}

// details writes a collapsed section titled by a trusted summary.
func (m *markdown) details(summary string, build func(*markdown)) {
	if value := m.nested(build); value != "" {
		m.add("<details>\n<summary>" + escapeSummaryText(summary, true) + "</summary>\n\n" + value + "\n\n</details>")
	}
}

// ledgerCodeBlock writes ledger-origin text as a fenced block.
func (m *markdown) ledgerCodeBlock(language, value string) {
	value, err := m.text.normalize(value, true)
	m.fail(err)
	if reportTrim(value) == "" {
		return
	}
	newline := "\n"
	if strings.HasSuffix(value, "\n") {
		newline = ""
	}
	fence := reportFence(value, 3)
	m.add(fence + language + "\n" + value + newline + fence)
}

// table writes rows of cells, the first row being the header.
func (m *markdown) table(rows [][]func(*line)) {
	rendered := make([]string, 0, len(rows)+1)
	for index, row := range rows {
		cells := make([]string, len(row))
		for cell, build := range row {
			cells[cell] = escapeTableCell(m.inline(build))
		}
		rendered = append(rendered, "| "+strings.Join(cells, " | ")+" |")
		if index == 0 {
			rendered = append(rendered, "|"+strings.Repeat(" --- |", len(row)))
		}
	}
	m.add(strings.Join(rendered, "\n"))
}

// escapeTableCell escapes every unescaped | of a rendered cell.
func escapeTableCell(rendered string) string {
	var out strings.Builder
	for index := range len(rendered) {
		if rendered[index] == '|' && (index == 0 || rendered[index-1] != '\\') {
			out.WriteByte('\\')
		}
		out.WriteByte(rendered[index])
	}
	return out.String()
}

// marker writes a compact <!-- name:value --> marker of trusted identifiers.
func (m *markdown) marker(name, value string) {
	normalized, err := m.text.normalize(value, true)
	m.fail(err)
	m.add("<!-- " + name + ":" + strings.NewReplacer(",", "%2C", "<", "%3C", ">", "%3E").Replace(reportTrim(normalized)) + " -->")
}

// section writes ledger-origin blocks the size guard may cut.
func (m *markdown) section(build func(*markdown)) {
	start := len(m.blocks)
	build(m)
	if len(m.blocks) > start {
		m.sections = append(m.sections, [2]int{start, len(m.blocks)})
	}
}

// fit is the body, its ledger sections replaced last first by a notice until
// it fits reportMaxBody.
func (m *markdown) fit() (string, error) {
	if m.err != nil {
		return "", m.err
	}
	body := m.String()
	for section := len(m.sections) - 1; section >= 0 && utf16Length(body) > reportMaxBody; section-- {
		cut := m.sections[section]
		m.blocks = append(append(m.blocks[:cut[0]:cut[0]], reportSizeNotice), m.blocks[cut[1]:]...)
		body = m.String()
	}
	if utf16Length(body) > reportMaxBody {
		return "", fmt.Errorf("ERR_VALIDATION: Report body exceeds maximum length of %d characters; protected markers, footers, and framework content cannot be reduced", reportMaxBody)
	}
	return body, nil
}

var (
	reportANSI          = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	reportControls      = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]")
	reportInvisible     = regexp.MustCompile("[\u00ad\u034f\u200b-\u200f\u2060-\u2064\ufeff]")
	reportTagCharacters = regexp.MustCompile("[\U000E0000-\U000E007F]")
	reportBidi          = regexp.MustCompile("[\u202a-\u202e\u2066-\u2069]")
	reportFullwidth     = regexp.MustCompile("[\uff01-\uff5e]")
	reportIssueNumber   = regexp.MustCompile(`^[1-9]\d*$`)
	reportBackticks     = regexp.MustCompile("`+")
	reportUnescapeParen = regexp.MustCompile(`\\([()])`)
	reportEscapeSymbols = regexp.MustCompile(`[|#~!]`)
)

// reportHomoglyphs maps Cyrillic and Greek letters that look Latin to Latin.
var reportHomoglyphs = strings.NewReplacer(
	"\u0410", "A", "\u0412", "B", "\u0415", "E", "\u041A", "K", "\u041C", "M", "\u041D", "H", "\u041E", "O", "\u0420", "P", "\u0421", "C", "\u0422", "T", "\u0425", "X", "\u0405", "S", "\u0406", "I",
	"\u0430", "a", "\u0435", "e", "\u043E", "o", "\u0440", "p", "\u0441", "c", "\u0445", "x", "\u0443", "y", "\u0456", "i", "\u0455", "s", "\u0458", "j",
	"\u0391", "A", "\u0392", "B", "\u0395", "E", "\u0396", "Z", "\u0397", "H", "\u0399", "I", "\u039A", "K", "\u039C", "M", "\u039D", "N", "\u039F", "O", "\u03A1", "P", "\u03A4", "T", "\u03A5", "Y", "\u03A7", "X",
	"\u03BF", "o", "\u03BD", "v", "\u03B9", "i",
)

// reportASCIIEntities are the HTML5 named entities that decode to ASCII (case-sensitive).
var reportASCIIEntities = map[string]string{
	"ast": "*", "bne": "=\u20E5", "bsol": "\\", "colon": ":", "comma": ",", "DiacriticalGrave": "`", "dollar": "$", "equals": "=", "excl": "!", "fjlig": "fj",
	"grave": "`", "Hat": "^", "lbrace": "{", "lbrack": "[", "lcub": "{", "lowbar": "_", "lpar": "(", "lsqb": "[", "midast": "*", "NewLine": "\n", "num": "#",
	"nvgt": ">\u20D2", "nvlt": "<\u20D2", "percnt": "%", "period": ".", "plus": "+", "quest": "?", "rbrace": "}", "rbrack": "]", "rcub": "}", "rpar": ")", "rsqb": "]",
	"semi": ";", "sol": "/", "Tab": "\t", "UnderBar": "_", "verbar": "|", "vert": "|", "VerticalLine": "|",
}

// reportASCIIEntityPattern lists the reportASCIIEntities names in sorted order.
const reportASCIIEntityPattern = `&(?:amp;)?(DiacriticalGrave|Hat|NewLine|Tab|UnderBar|VerticalLine|ast|bne|bsol|colon|comma|dollar|equals|excl|fjlig|grave|lbrace|lbrack|lcub|lowbar|lpar|lsqb|midast|num|nvgt|nvlt|percnt|period|plus|quest|rbrace|rbrack|rcub|rpar|rsqb|semi|sol|verbar|vert);`

var reportASCIIEntity = regexp.MustCompile(reportASCIIEntityPattern)

// reportEntities are the case-insensitive entity decodings, applied in order.
var reportEntities = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)&(?:amp;)?commat;`), "@"},
	{regexp.MustCompile(`(?i)&(?:amp;)?gt;`), ">"},
	{regexp.MustCompile(`(?i)&(?:amp;)?lt;`), "<"},
	{regexp.MustCompile(`(?i)&(?:amp;)?amp;`), "&"},
}

var reportInvisibleEntities = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)&(?:amp;)?shy;`), "\u00AD"},
	{regexp.MustCompile(`(?i)&(?:amp;)?zwnj;`), "\u200C"},
	{regexp.MustCompile(`(?i)&(?:amp;)?zwj;`), "\u200D"},
	{regexp.MustCompile(`(?i)&(?:amp;)?lrm;`), "\u200E"},
	{regexp.MustCompile(`(?i)&(?:amp;)?rlm;`), "\u200F"},
	{regexp.MustCompile(`(?i)&(?:amp;)?ZeroWidthSpace;`), "\u200B"},
	{regexp.MustCompile(`(?i)&(?:amp;)?NoBreak;`), "\u2060"},
	{regexp.MustCompile(`(?i)&(?:amp;)?(?:af|ApplyFunction);`), "\u2061"},
	{regexp.MustCompile(`(?i)&(?:amp;)?(?:it|InvisibleTimes);`), "\u2062"},
	{regexp.MustCompile(`(?i)&(?:amp;)?(?:ic|InvisibleComma);`), "\u2063"},
	{regexp.MustCompile(`(?i)&(?:amp;)?(?:ip|InvisiblePlus);`), "\u2064"},
}

var (
	reportDecimalEntity = regexp.MustCompile(`&(?:amp;)?#(\d+);`)
	reportHexEntity     = regexp.MustCompile(`&(?:amp;)?#[xX]([0-9a-fA-F]+);`)
)

// reportDecodeEntities decodes the HTML entities renderers would decode.
func reportDecodeEntities(text string) string {
	for _, entity := range reportEntities {
		text = entity.pattern.ReplaceAllLiteralString(text, entity.replacement)
	}
	text = reportASCIIEntity.ReplaceAllStringFunc(text, func(match string) string {
		return reportASCIIEntities[reportASCIIEntity.FindStringSubmatch(match)[1]]
	})
	for _, entity := range reportInvisibleEntities {
		text = entity.pattern.ReplaceAllLiteralString(text, entity.replacement)
	}
	decode := func(pattern *regexp.Regexp, base int) {
		text = pattern.ReplaceAllStringFunc(text, func(match string) string {
			digits := pattern.FindStringSubmatch(match)[1]
			code, err := strconv.ParseInt(digits, base, 64)
			if err != nil || code > utf8.MaxRune {
				return match
			}
			return string(rune(code))
		})
	}
	decode(reportDecimalEntity, 10)
	decode(reportHexEntity, 16)
	return text
}

// reportHarden is hardenUnicodeText: canonical forms, entity decoding,
// invisible and bidi controls removed, full-width ASCII and homoglyphs folded.
func reportHarden(text string) string {
	if text == "" {
		return ""
	}
	text = norm.NFC.String(text)
	text = reportDecodeEntities(text)
	text = reportInvisible.ReplaceAllString(text, "")
	text = reportTagCharacters.ReplaceAllString(text, "")
	text = reportBidi.ReplaceAllString(text, "")
	text = reportFullwidth.ReplaceAllStringFunc(text, func(char string) string {
		r, _ := utf8.DecodeRuneInString(char)
		return string(r - 0xfee0)
	})
	text = norm.NFKC.String(text)
	return reportHomoglyphs.Replace(text)
}

// reportCanonicalize is canonicalizePublicationText: hardening and control
// stripping until stable.
func reportCanonicalize(text string) (string, error) {
	for range 16 {
		normalized := reportControls.ReplaceAllString(reportANSI.ReplaceAllString(reportHarden(text), ""), "")
		if normalized == text {
			return normalized, nil
		}
		text = normalized
	}
	return "", reportError("Publication text contains excessively nested encodings")
}

// normalize is normalizeReportText: canonical, LF-only and (when redact) secret-free, until stable.
func (r reportText) normalize(value string, redact bool) (string, error) {
	current := value
	if redact {
		current = redactDiagnosticText(value, r.secrets)
	}
	for range 16 {
		normalized, err := reportCanonicalize(current)
		if err != nil {
			return "", err
		}
		normalized = strings.ReplaceAll(strings.ReplaceAll(normalized, "\r\n", "\n"), "\r", "\n")
		if redact {
			normalized = redactDiagnosticText(normalized, r.secrets)
		}
		if normalized == current {
			return normalized, nil
		}
		current = normalized
	}
	return "", reportError("Report text contains excessively nested encodings")
}

// reportCollapse replaces JavaScript \s+ runs with one space.
func reportCollapse(value string) string {
	var out strings.Builder
	space := false
	for _, char := range value {
		if isSpace(char) {
			if !space {
				out.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		out.WriteRune(char)
	}
	return out.String()
}

func reportTrim(value string) string { return strings.TrimFunc(value, isSpace) }

// title is normalizeReportTitle: one line of at most 256 code points.
func (r reportText) title(value string) (string, error) {
	normalized, err := r.normalize(value, true)
	if err != nil {
		return "", err
	}
	runes := []rune(reportTrim(reportCollapse(normalized)))
	if len(runes) > 256 {
		runes = runes[:256]
	}
	return string(runes), nil
}

// markerValue is normalizeMarkerValue.
func (r reportText) markerValue(value string) (string, error) {
	normalized, err := r.normalize(value, true)
	if err != nil {
		return "", err
	}
	return strings.NewReplacer("<", "%3C", ">", "%3E", ",", "%2C").Replace(reportTrim(reportCollapse(normalized))), nil
}

// reportMentionEnd returns the end of a mention at index (an @ not preceded by
// an ASCII letter or digit, then [a-zA-Z0-9][a-zA-Z0-9_/-]*), or -1.
func reportMentionEnd(value string, index int) int {
	if value[index] != '@' || index > 0 && reportAlnum(value[index-1]) || index+1 >= len(value) || !reportAlnum(value[index+1]) {
		return -1
	}
	end := index + 2
	for end < len(value) && (reportAlnum(value[end]) || value[end] == '_' || value[end] == '/' || value[end] == '-') {
		end++
	}
	return end
}

func reportAlnum(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9'
}

// reportSplitMentions splits value into alternating text and mention parts.
func reportSplitMentions(value string) []string {
	parts := []string{}
	last := 0
	for index := 0; index < len(value); index++ {
		if end := reportMentionEnd(value, index); end > 0 {
			parts = append(parts, value[last:index], value[index:end])
			last = end
			index = end - 1
		}
	}
	return append(parts, value[last:])
}

var reportMarkdownEscaper = strings.NewReplacer("\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "(", "\\(", ")", "\\)", "<", "&lt;", ">", "&gt;")

// escapeReportText escapes text for Markdown; mentions become code spans.
func escapeReportText(value string) string {
	var out strings.Builder
	for index, part := range reportSplitMentions(value) {
		if index%2 == 1 {
			out.WriteString("`" + part + "`")
			continue
		}
		part = reportMarkdownEscaper.Replace(strings.ReplaceAll(part, "&", "&amp;"))
		part = reportUnescapeParen.ReplaceAllString(part, "$1")
		part = reportEscapeSymbols.ReplaceAllString(part, `\$0`)
		if strings.HasPrefix(part, "- ") || strings.HasPrefix(part, "+ ") {
			part = `\` + part
		} else if digits := len(part) - len(strings.TrimLeft(part, "0123456789")); digits > 0 && strings.HasPrefix(part[digits:], ". ") {
			part = part[:digits] + `\` + part[digits:]
		}
		out.WriteString(reportRestoreTemporaryIDs(part))
	}
	return out.String()
}

// reportRestoreTemporaryIDs unescapes #aw_… temporary IDs (TEMPORARY_ID_PATTERN).
func reportRestoreTemporaryIDs(value string) string {
	var out strings.Builder
	last := 0
	for index := 0; index < len(value); index++ {
		end := reportTemporaryIDEnd(value, index)
		if end < 0 {
			continue
		}
		out.WriteString(value[last:index])
		out.WriteString(strings.NewReplacer(`\#`, "#", `\_`, "_").Replace(value[index:end]))
		last = end
		index = end - 1
	}
	out.WriteString(value[last:])
	return out.String()
}

func reportTemporaryIDEnd(value string, index int) int {
	at := index
	if strings.HasPrefix(value[at:], `\`) {
		at++
	}
	if !strings.HasPrefix(value[at:], "#") || len(value) < at+3 || !strings.EqualFold(value[at+1:at+3], "aw") {
		return -1
	}
	at += 3
	if strings.HasPrefix(value[at:], `\`) {
		at++
	}
	if !strings.HasPrefix(value[at:], "_") {
		return -1
	}
	at++
	units := 0
	for units < 12 && at < len(value) {
		if reportAlnum(value[at]) || value[at] == '_' {
			at++
		} else if strings.HasPrefix(value[at:], `\_`) {
			at += 2
		} else {
			break
		}
		units++
	}
	if units < 3 || at < len(value) && (reportAlnum(value[at]) || value[at] == '_' || value[at] == '-' || strings.HasPrefix(value[at:], `\_`)) {
		return -1
	}
	return at
}

// escapeSummaryText escapes a <summary> text; mentions become <code>.
func escapeSummaryText(value string, mentions bool) string {
	escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(value)
	if !mentions {
		return escaped
	}
	parts := reportSplitMentions(escaped)
	var out strings.Builder
	for index, part := range parts {
		if index%2 == 1 {
			out.WriteString("<code>" + part + "</code>")
		} else {
			out.WriteString(part)
		}
	}
	return out.String()
}

// reportFence is a backtick fence longer than any backtick run of value.
func reportFence(value string, minimum int) string {
	length := minimum
	for _, run := range reportBackticks.FindAllString(value, -1) {
		length = max(length, len(run)+1)
	}
	return strings.Repeat("`", length)
}

var reportURLEscaper = strings.NewReplacer("(", "%28", ")", "%29", "<", "%3C", ">", "%3E", `"`, "%22", "'", "%27", "`", "%60")

// utf16Length is a string's JavaScript length.
func utf16Length(value string) int {
	length := 0
	for _, char := range value {
		length += utf16.RuneLen(char)
	}
	return length
}
