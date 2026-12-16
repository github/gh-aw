package workqueue

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Report documents (report_ast.cjs / report_size.cjs, the subset queue Issues
// use): a typed block tree normalized (Unicode hardening and secret redaction of
// every string), rendered to GitHub Markdown with every text escaped, and fitted
// to a size limit by replacing the largest agent-origin subtrees.

// reportMaxBody bounds a rendered Issue or comment body (UTF-16 code units).
const reportMaxBody = 65536

// reportSizeNotice replaces content removed to fit the size limit.
const reportSizeNotice = "Content redacted to fit size limit."

// reportMaxDepth bounds block and inline nesting.
const reportMaxDepth = 16

// reportNode is one report block or inline. Tainted is the node's agent-origin
// provenance (nil: unset, which counts as agent-tainted).
type reportNode struct {
	Type     string
	Value    string
	hasValue bool
	Children []*reportNode
	Items    [][]*reportNode
	Ordered  bool
	Level    int
	URL      string
	Number   string
	Name     string
	Fields   []reportField
	Compact  bool
	Language string
	Summary  string
	Headers  [][]*reportNode
	Rows     [][][]*reportNode
	Data     reportData
	Tainted  *bool
	// Protected is sizeProtected: never replaced to fit the size limit.
	Protected bool
}

// reportField is one key: value of a metadata marker.
type reportField struct{ Key, Value string }

// reportData is an ordered JSON object of a json_marker (string, int or nested values).
type reportData []reportDatum

type reportDatum struct {
	Key   string
	Value any
}

// report is a document: its title and blocks.
type report struct {
	Title    string
	Children []*reportNode
}

var (
	reportTrue  = true
	reportFalse = false
)

// reportProvenance is a provenance pointer for tainted.
func reportProvenance(tainted bool) *bool {
	if tainted {
		return &reportTrue
	}
	return &reportFalse
}

// reportError is a JavaScript TypeError/Error of the report pipeline (message only).
func reportError(message string) error { return errors.New(message) }

// reportText normalizes report strings with the secrets of one publication.
type reportText struct{ secrets []string }

var (
	reportANSI          = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	reportControls      = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]")
	reportInvisible     = regexp.MustCompile("[\u00ad\u034f\u200b-\u200f\u2060-\u2064\ufeff]")
	reportTagCharacters = regexp.MustCompile("[\U000E0000-\U000E007F]")
	reportBidi          = regexp.MustCompile("[\u202a-\u202e\u2066-\u2069]")
	reportFullwidth     = regexp.MustCompile("[\uff01-\uff5e]")
	reportCodeLanguage  = regexp.MustCompile(`^[a-zA-Z0-9_+:-]*$`)
	reportMarkerName    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*$`)
	reportFieldKey      = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	reportIssueNumber   = regexp.MustCompile(`^[1-9]\d*$`)
	reportTemporaryLink = regexp.MustCompile(`(?i)^#aw_[A-Za-z0-9_]{3,12}$`)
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
		if jsWhitespace(char) {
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

func reportTrim(value string) string { return strings.TrimFunc(value, jsWhitespace) }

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

// reportURL is normalizeReportURL: a canonical HTTPS URL without credentials.
func (r reportText) url(value string) (string, error) {
	normalized, err := r.normalize(value, true)
	if err != nil {
		return "", err
	}
	if normalized != value || strings.ContainsFunc(value, func(char rune) bool { return char == '\\' || jsWhitespace(char) }) {
		return "", reportError("Report links must contain a canonical HTTPS URL")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", reportError("Report link is not a valid HTTPS URL")
	}
	if !strings.EqualFold(parsed.Scheme, "https") || parsed.User != nil {
		return "", reportError("Report links must use HTTPS without credentials")
	}
	href := "https://" + strings.ToLower(parsed.Host) + value[len(parsed.Scheme)+3+len(parsed.Host):]
	if parsed.Path == "" && parsed.RawQuery == "" && parsed.Fragment == "" {
		href += "/"
	}
	return href, nil
}

// markerValue is normalizeMarkerValue.
func (r reportText) markerValue(value string) (string, error) {
	normalized, err := r.normalize(value, true)
	if err != nil {
		return "", err
	}
	return strings.NewReplacer("<", "%3C", ">", "%3E", ",", "%2C").Replace(reportTrim(reportCollapse(normalized))), nil
}

func reportCheckDepth(depth int) error {
	if depth > reportMaxDepth {
		return reportError("Report nesting exceeds the maximum depth")
	}
	return nil
}

func reportTextual(node *reportNode) bool {
	return node != nil && (node.Type == "text" || node.Type == "code")
}

// reportHasText is hasInlineTextContent.
func reportHasText(node *reportNode) bool {
	return reportTextual(node) || node != nil && slices.ContainsFunc(node.Children, reportHasText)
}

func reportSameTaint(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func reportAt(nodes []*reportNode, index int) *reportNode {
	if index < 0 || index >= len(nodes) {
		return nil
	}
	return nodes[index]
}

// withProvenance copies the provenance of source onto node.
func withProvenance(node, source *reportNode) *reportNode {
	if source.Tainted != nil {
		node.Tainted = source.Tainted
	}
	if source.Protected {
		node.Protected = true
	}
	return node
}

// inlines is normalizeInlines.
func (r reportText) inlines(nodes []*reportNode, depth int, inLink, deferRedaction bool) ([]*reportNode, error) {
	if err := reportCheckDepth(depth); err != nil {
		return nil, err
	}
	result := []*reportNode{}
	for index, node := range nodes {
		start := len(result)
		switch node.Type {
		case "issue_reference":
			if !reportIssueNumber.MatchString(node.Number) {
				return nil, reportError("Invalid report issue reference")
			}
			result = append(result, &reportNode{Type: node.Type, Number: node.Number})
		case "text", "code":
			adjacent := deferRedaction || reportHasText(reportAt(nodes, index-1)) || reportHasText(reportAt(nodes, index+1))
			value, err := r.normalize(node.Value, !adjacent)
			if err != nil {
				return nil, err
			}
			if value = reportCollapse(value); value == "" {
				break
			}
			if previous := reportAt(result, len(result)-1); previous != nil && previous.Type == node.Type && reportSameTaint(previous.Tainted, node.Tainted) && previous.Protected == node.Protected {
				previous.Value = reportCollapse(previous.Value + value)
			} else {
				result = append(result, &reportNode{Type: node.Type, Value: value})
			}
		case "strong", "link":
			if node.Type == "link" && inLink {
				return nil, reportError("Report links cannot contain other links")
			}
			children, err := r.inlines(node.Children, depth+1, inLink || node.Type == "link", true)
			if err != nil {
				return nil, err
			}
			if len(children) == 0 {
				break
			}
			normalized := &reportNode{Type: node.Type, Children: children}
			if node.Type == "link" {
				if reportTemporaryLink.MatchString(node.URL) {
					normalized.URL = node.URL
				} else if normalized.URL, err = r.url(node.URL); err != nil {
					return nil, err
				}
			}
			result = append(result, normalized)
		default:
			return nil, reportError("Unsupported report inline node")
		}
		for _, created := range result[start:] {
			withProvenance(created, node)
		}
	}
	normalized := []*reportNode{}
	for index := 0; index < len(result); {
		node := result[index]
		if !reportTextual(node) {
			normalized = append(normalized, node)
			index++
			continue
		}
		end := index + 1
		for end < len(result) && result[end].Type == node.Type {
			end++
		}
		run := result[index:end]
		sameOrigin := !slices.ContainsFunc(run, func(item *reportNode) bool {
			return !reportSameTaint(item.Tainted, node.Tainted) || item.Protected != node.Protected
		})
		adjacent := deferRedaction || reportHasText(reportAt(result, index-1)) || reportHasText(reportAt(result, end))
		if sameOrigin && !adjacent {
			var joined strings.Builder
			for _, item := range run {
				joined.WriteString(item.Value)
			}
			value, err := r.normalize(joined.String(), true)
			if err != nil {
				return nil, err
			}
			if value = reportCollapse(value); value != "" {
				normalized = append(normalized, withProvenance(&reportNode{Type: node.Type, Value: value}, node))
			}
		} else {
			normalized = append(normalized, run...)
		}
		index = end
	}
	return normalized, nil
}

// xmlMarker is normalizeXMLMarker.
func (r reportText) xmlMarker(node *reportNode) (*reportNode, error) {
	if !reportMarkerName.MatchString(node.Name) {
		return nil, reportError("Invalid report metadata name")
	}
	if len(node.Fields) > 0 && !node.hasValue {
		return nil, reportError("Report metadata fields require a marker value")
	}
	normalized := &reportNode{Type: "xml_marker", Name: node.Name, Compact: node.Compact, hasValue: node.hasValue}
	keys := []string{node.Name}
	for _, field := range node.Fields {
		if !reportFieldKey.MatchString(field.Key) || slices.Contains(keys, field.Key) {
			return nil, reportError("Invalid or duplicate report metadata field")
		}
		keys = append(keys, field.Key)
		value, err := r.markerValue(field.Value)
		if err != nil {
			return nil, err
		}
		normalized.Fields = append(normalized.Fields, reportField{Key: field.Key, Value: value})
	}
	if node.hasValue {
		var err error
		if node.Fields != nil {
			normalized.Value, err = r.markerValue(node.Value)
		} else {
			normalized.Value, err = r.normalize(node.Value, true)
			normalized.Value = strings.ReplaceAll(reportTrim(normalized.Value), ",", "%2C")
		}
		if err != nil {
			return nil, err
		}
		if strings.Contains(normalized.Value, "\n") {
			return nil, reportError("Report metadata must fit on one line")
		}
	}
	return normalized, nil
}

// data is normalizeReportData: every string redacted.
func (r reportText) data(value any) any {
	switch value := value.(type) {
	case string:
		return redactDiagnosticText(value, r.secrets)
	case reportData:
		normalized := make(reportData, len(value))
		for index, datum := range value {
			normalized[index] = reportDatum{Key: redactDiagnosticText(datum.Key, r.secrets), Value: r.data(datum.Value)}
		}
		return normalized
	}
	return value
}

// blocks is normalizeBlocks.
func (r reportText) blocks(nodes []*reportNode, depth int) ([]*reportNode, error) {
	if err := reportCheckDepth(depth); err != nil {
		return nil, err
	}
	result := []*reportNode{}
	for _, node := range nodes {
		start := len(result)
		switch node.Type {
		case "paragraph", "heading":
			children, err := r.inlines(node.Children, depth+1, false, false)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(children, func(child *reportNode) bool { return child.Type != "text" || reportTrim(child.Value) != "" }) {
				break
			}
			normalized := &reportNode{Type: node.Type, Children: children}
			if node.Type == "heading" {
				minimum := 2
				if depth > 0 {
					minimum = 3
				}
				normalized.Level = max(minimum, min(6, node.Level))
			}
			result = append(result, normalized)
		case "code_block":
			if !reportCodeLanguage.MatchString(node.Language) {
				return nil, reportError("Invalid report code language")
			}
			value, err := r.normalize(node.Value, true)
			if err != nil {
				return nil, err
			}
			if reportTrim(value) != "" || node.Protected {
				result = append(result, &reportNode{Type: "code_block", Language: node.Language, Value: value})
			}
		case "list":
			items := [][]*reportNode{}
			for _, item := range node.Items {
				normalized, err := r.blocks(item, depth+1)
				if err != nil {
					return nil, err
				}
				if len(normalized) > 0 {
					items = append(items, normalized)
				}
			}
			if len(items) > 0 {
				result = append(result, &reportNode{Type: "list", Ordered: node.Ordered, Items: items})
			}
		case "details", "quote":
			children, err := r.blocks(node.Children, depth+1)
			if err != nil {
				return nil, err
			}
			if len(children) == 0 {
				break
			}
			normalized := &reportNode{Type: node.Type, Children: children}
			if node.Type == "details" {
				summary, err := r.normalize(node.Summary, true)
				if err != nil {
					return nil, err
				}
				if normalized.Summary = reportTrim(reportCollapse(summary)); normalized.Summary == "" {
					return nil, reportError("Report details must have a summary")
				}
			}
			result = append(result, normalized)
		case "table":
			if len(node.Headers) == 0 || slices.ContainsFunc(node.Rows, func(row [][]*reportNode) bool { return len(row) != len(node.Headers) }) {
				return nil, reportError("Report table rows must match the header width")
			}
			normalized := &reportNode{Type: "table"}
			for _, cell := range node.Headers {
				inlines, err := r.inlines(cell, depth+1, false, false)
				if err != nil {
					return nil, err
				}
				normalized.Headers = append(normalized.Headers, inlines)
			}
			for _, row := range node.Rows {
				cells := [][]*reportNode{}
				for _, cell := range row {
					inlines, err := r.inlines(cell, depth+1, false, false)
					if err != nil {
						return nil, err
					}
					cells = append(cells, inlines)
				}
				normalized.Rows = append(normalized.Rows, cells)
			}
			result = append(result, normalized)
		case "xml_marker":
			marker, err := r.xmlMarker(node)
			if err != nil {
				return nil, err
			}
			result = append(result, marker)
		case "json_marker":
			if !reportMarkerName.MatchString(node.Name) {
				return nil, reportError("Invalid report metadata name")
			}
			data, _ := r.data(node.Data).(reportData)
			result = append(result, &reportNode{Type: "json_marker", Name: node.Name, Data: data})
		default:
			return nil, reportError("Unsupported report block node")
		}
		for _, created := range result[start:] {
			withProvenance(created, node)
		}
	}
	return result, nil
}

// collectText is collectInlineText.
func (r reportText) collectText(nodes []*reportNode, redactEach bool) (string, error) {
	var out strings.Builder
	for _, node := range nodes {
		switch {
		case reportTextual(node):
			value := node.Value
			if redactEach {
				var err error
				if value, err = r.normalize(value, true); err != nil {
					return "", err
				}
			}
			out.WriteString(value)
		case node.Children != nil:
			text, err := r.collectText(node.Children, redactEach)
			if err != nil {
				return "", err
			}
			out.WriteString(text)
		}
	}
	return out.String(), nil
}

// replaceInlineRange replaces code points [start, end) of the visible text of
// nodes by one untainted text node.
func replaceInlineRange(nodes []*reportNode, start, end int, replacement string) []*reportNode {
	offset := 0
	inserted := false
	var visit func(current []*reportNode) ([]*reportNode, bool)
	visit = func(current []*reportNode) ([]*reportNode, bool) {
		changed := false
		result := []*reportNode{}
		for _, node := range current {
			if reportTextual(node) {
				value := []rune(node.Value)
				nodeStart := offset
				offset += len(value)
				if nodeStart >= end || offset <= start {
					result = append(result, node)
					continue
				}
				changed = true
				prefixEnd := max(0, min(len(value), start-nodeStart))
				suffixStart := max(0, min(len(value), end-nodeStart))
				if prefixEnd > 0 {
					copied := *node
					copied.Value = string(value[:prefixEnd])
					result = append(result, &copied)
				}
				if !inserted && replacement != "" {
					result = append(result, &reportNode{Type: "text", Value: replacement, Tainted: reportProvenance(false)})
					inserted = true
				}
				if suffixStart < len(value) {
					copied := *node
					copied.Value = string(value[suffixStart:])
					result = append(result, &copied)
				}
				continue
			}
			if node.Children != nil {
				children, childChanged := visit(node.Children)
				changed = changed || childChanged
				if childChanged && node.Type == "link" {
					result = append(result, children...)
				} else if len(children) > 0 {
					copied := *node
					copied.Children = children
					result = append(result, &copied)
				}
				continue
			}
			result = append(result, node)
		}
		return result, changed
	}
	result, _ := visit(nodes)
	return result
}

// redactInlines completes redaction across inline boundaries.
func (r reportText) redactInlines(nodes []*reportNode) ([]*reportNode, error) {
	source, err := r.collectText(nodes, false)
	if err != nil {
		return nil, err
	}
	complete, err := r.normalize(source, true)
	if err != nil {
		return nil, err
	}
	complete = reportCollapse(complete)
	independent, err := r.collectText(nodes, true)
	if err != nil {
		return nil, err
	}
	if complete != reportCollapse(independent) {
		sourceRunes, completeRunes := []rune(source), []rune(complete)
		prefix := 0
		for prefix < len(sourceRunes) && prefix < len(completeRunes) && sourceRunes[prefix] == completeRunes[prefix] {
			prefix++
		}
		suffix := 0
		for suffix < len(sourceRunes)-prefix && suffix < len(completeRunes)-prefix && sourceRunes[len(sourceRunes)-suffix-1] == completeRunes[len(completeRunes)-suffix-1] {
			suffix++
		}
		return r.redactInlines(replaceInlineRange(nodes, prefix, len(sourceRunes)-suffix, string(completeRunes[prefix:len(completeRunes)-suffix])))
	}
	result := make([]*reportNode, len(nodes))
	for index, node := range nodes {
		copied := *node
		switch {
		case reportTextual(node):
			value, err := r.normalize(node.Value, true)
			if err != nil {
				return nil, err
			}
			copied.Value = reportCollapse(value)
		case node.Children != nil:
			if copied.Children, err = r.redactInlines(node.Children); err != nil {
				return nil, err
			}
		}
		result[index] = &copied
	}
	return result, nil
}

// redactBlocks applies redactInlines to every inline run of normalized blocks.
func (r reportText) redactBlocks(nodes []*reportNode) ([]*reportNode, error) {
	result := make([]*reportNode, len(nodes))
	for index, node := range nodes {
		copied := *node
		var err error
		switch node.Type {
		case "paragraph", "heading":
			copied.Children, err = r.redactInlines(node.Children)
		case "details", "quote":
			copied.Children, err = r.redactBlocks(node.Children)
		case "list":
			copied.Items = make([][]*reportNode, len(node.Items))
			for item, blocks := range node.Items {
				if copied.Items[item], err = r.redactBlocks(blocks); err != nil {
					break
				}
			}
		case "table":
			copied.Headers = make([][]*reportNode, len(node.Headers))
			for cell, inlines := range node.Headers {
				if copied.Headers[cell], err = r.redactInlines(inlines); err != nil {
					break
				}
			}
			copied.Rows = make([][][]*reportNode, len(node.Rows))
			for row, cells := range node.Rows {
				copied.Rows[row] = make([][]*reportNode, len(cells))
				for cell, inlines := range cells {
					if copied.Rows[row][cell], err = r.redactInlines(inlines); err != nil {
						break
					}
				}
			}
		}
		if err != nil {
			return nil, err
		}
		result[index] = &copied
	}
	return result, nil
}

// prepare is redactReportForRendering: the normalized, redacted document.
func (r reportText) prepare(document report) (report, error) {
	title, err := r.title(document.Title)
	if err != nil {
		return report{}, err
	}
	if title == "" {
		return report{}, reportError("Report title must not be empty")
	}
	children, err := r.blocks(document.Children, 0)
	if err != nil {
		return report{}, err
	}
	if children, err = r.redactBlocks(children); err != nil {
		return report{}, err
	}
	return report{Title: title, Children: children}, nil
}

// render is renderReport (trimmed at the end): the title and Markdown body.
func (r reportText) render(document report) (string, string, error) {
	prepared, err := r.prepare(document)
	if err != nil {
		return "", "", err
	}
	body := reportTrim(renderReportBlocks(prepared.Children)) + "\n"
	return prepared.Title, strings.TrimRightFunc(body, jsWhitespace), nil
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

// renderReportInlines is renderInlines (Markdown).
func renderReportInlines(nodes []*reportNode) string {
	runs := []*reportNode{}
	for _, node := range nodes {
		if previous := reportAt(runs, len(runs)-1); reportTextual(node) && reportTextual(previous) && previous.Type == node.Type {
			previous.Value = reportCollapse(previous.Value + node.Value)
			continue
		}
		copied := *node
		runs = append(runs, &copied)
	}
	var rendered strings.Builder
	for _, node := range runs {
		var fragment string
		switch node.Type {
		case "text":
			fragment = escapeReportText(node.Value)
		case "code":
			fence := reportFence(node.Value, 1)
			padding := ""
			if node.Value != "" && strings.Trim(node.Value, " ") != "" && (strings.HasPrefix(node.Value, "`") || strings.HasPrefix(node.Value, " ") || strings.HasSuffix(node.Value, "`") || strings.HasSuffix(node.Value, " ")) {
				padding = " "
			}
			fragment = fence + padding + node.Value + padding + fence
		case "issue_reference":
			fragment = "#" + node.Number
		case "strong":
			fragment = "**" + renderReportInlines(node.Children) + "**"
		case "link":
			fragment = "[" + renderReportInlines(node.Children) + "](" + reportURLEscaper.Replace(node.URL) + ")"
		}
		if strings.HasSuffix(rendered.String(), "`") && strings.HasPrefix(fragment, "`") {
			rendered.WriteByte(' ')
		}
		rendered.WriteString(fragment)
	}
	return rendered.String()
}

// renderReportXMLMarker renders <!-- name[: value][, key: value]* -->.
func renderReportXMLMarker(marker *reportNode) string {
	var out strings.Builder
	out.WriteString("<!-- " + marker.Name)
	if marker.hasValue {
		if marker.Compact {
			out.WriteString(":")
		} else {
			out.WriteString(": ")
		}
		out.WriteString(strings.NewReplacer("<", "%3C", ">", "%3E").Replace(marker.Value))
	}
	for _, field := range marker.Fields {
		out.WriteString(", " + field.Key + ": " + field.Value)
	}
	out.WriteString(" -->")
	return out.String()
}

// renderReportTableCell renders a table cell with every unescaped | escaped.
func renderReportTableCell(cell []*reportNode) string {
	rendered := renderReportInlines(cell)
	var out strings.Builder
	for index := range len(rendered) {
		if rendered[index] == '|' && (index == 0 || rendered[index-1] != '\\') {
			out.WriteByte('\\')
		}
		out.WriteByte(rendered[index])
	}
	return out.String()
}

// renderReportBlocks is renderBlocks: blocks joined by blank lines.
func renderReportBlocks(nodes []*reportNode) string {
	var out strings.Builder
	for index, node := range nodes {
		var value string
		switch node.Type {
		case "paragraph":
			value = reportTrim(renderReportInlines(node.Children))
		case "heading":
			value = strings.Repeat("#", node.Level) + " " + reportTrim(renderReportInlines(node.Children))
		case "xml_marker":
			value = renderReportXMLMarker(node)
		case "json_marker":
			var data strings.Builder
			writeReportData(&data, node.Data)
			value = "<!-- " + node.Name + ": " + strings.NewReplacer("<", `\u003c`, ">", `\u003e`, "&", `\u0026`).Replace(data.String()) + " -->"
		case "code_block":
			fence := reportFence(node.Value, 3)
			newline := "\n"
			if strings.HasSuffix(node.Value, "\n") {
				newline = ""
			}
			value = fence + node.Language + "\n" + node.Value + newline + fence
		case "list":
			items := make([]string, len(node.Items))
			for item, blocks := range node.Items {
				marker := "- "
				if node.Ordered {
					marker = strconv.Itoa(item+1) + ". "
				}
				items[item] = marker + strings.ReplaceAll(renderReportBlocks(blocks), "\n", "\n"+strings.Repeat(" ", len(marker)))
			}
			value = strings.Join(items, "\n")
		case "quote":
			lines := strings.Split(renderReportBlocks(node.Children), "\n")
			for line, text := range lines {
				if text == "" {
					lines[line] = ">"
				} else {
					lines[line] = "> " + text
				}
			}
			value = strings.Join(lines, "\n")
		case "details":
			value = "<details>\n<summary>" + escapeSummaryText(node.Summary, true) + "</summary>\n\n" + renderReportBlocks(node.Children) + "\n\n</details>"
		case "table":
			row := func(cells [][]*reportNode) string {
				rendered := make([]string, len(cells))
				for cell, inlines := range cells {
					rendered[cell] = renderReportTableCell(inlines)
				}
				return "| " + strings.Join(rendered, " | ") + " |"
			}
			separators := make([]string, len(node.Headers))
			for cell := range separators {
				separators[cell] = "---"
			}
			lines := []string{row(node.Headers), "| " + strings.Join(separators, " | ") + " |"}
			for _, cells := range node.Rows {
				lines = append(lines, row(cells))
			}
			value = strings.Join(lines, "\n")
		}
		if index > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(value)
	}
	return out.String()
}

// writeReportData writes JSON as JSON.stringify does (no HTML escaping).
func writeReportData(out *strings.Builder, value any) {
	switch value := value.(type) {
	case reportData:
		out.WriteByte('{')
		for index, datum := range value {
			if index > 0 {
				out.WriteByte(',')
			}
			writeJSString(out, datum.Key)
			out.WriteByte(':')
			writeReportData(out, datum.Value)
		}
		out.WriteByte('}')
	case string:
		writeJSString(out, value)
	case int:
		out.WriteString(strconv.Itoa(value))
	case bool:
		out.WriteString(strconv.FormatBool(value))
	case nil:
		out.WriteString("null")
	default:
		panic(fmt.Sprintf("BUG: unsupported report data %T", value))
	}
}

// jsStringWriter is a strings.Builder or bytes.Buffer.
type jsStringWriter interface {
	io.Writer
	WriteByte(byte) error
	WriteRune(rune) (int, error)
	WriteString(string) (int, error)
}

// writeJSString writes a JSON string literal as JSON.stringify does: quotes,
// backslashes and C0 controls only.
func writeJSString(out jsStringWriter, value string) {
	out.WriteByte('"')
	for _, char := range value {
		switch char {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if char < 0x20 {
				fmt.Fprintf(out, `\u%04x`, char)
			} else {
				out.WriteRune(char)
			}
		}
	}
	out.WriteByte('"')
}

// utf16Length is a string's JavaScript length.
func utf16Length(value string) int {
	length := 0
	for _, char := range value {
		length += utf16.RuneLen(char)
	}
	return length
}

func reportProtectedType(node *reportNode) bool {
	return node.Type == "xml_marker" || node.Type == "json_marker"
}

// reportSizeRedactable is isSizeRedactable: an agent-origin subtree without protected nodes.
func reportSizeRedactable(node *reportNode) bool {
	if node.Tainted != nil && !*node.Tainted || node.Protected || reportProtectedType(node) {
		return false
	}
	for _, child := range node.Children {
		if !reportSizeRedactable(child) {
			return false
		}
	}
	for _, item := range node.Items {
		for _, block := range item {
			if !reportSizeRedactable(block) {
				return false
			}
		}
	}
	for _, cell := range reportTableCells(node) {
		for _, inline := range cell {
			if !reportSizeRedactable(inline) {
				return false
			}
		}
	}
	return true
}

func reportTableCells(node *reportNode) [][]*reportNode {
	cells := slices.Clone(node.Headers)
	for _, row := range node.Rows {
		cells = append(cells, row...)
	}
	return cells
}

// reportTextSize is textSize: the JavaScript length of every string of a normalized node.
func reportTextSize(node *reportNode) int {
	size := utf16Length(node.Type)
	switch node.Type {
	case "text", "code":
		size += utf16Length(node.Value)
	case "issue_reference":
		size += utf16Length(node.Number)
	case "link":
		size += utf16Length(node.URL)
	case "code_block":
		size += utf16Length(node.Language) + utf16Length(node.Value)
	case "details":
		size += utf16Length(node.Summary)
	}
	for _, child := range node.Children {
		size += reportTextSize(child)
	}
	for _, item := range node.Items {
		for _, block := range item {
			size += reportTextSize(block)
		}
	}
	for _, cell := range reportTableCells(node) {
		for _, inline := range cell {
			size += reportTextSize(inline)
		}
	}
	return size
}

// reportReplaceSelected replaces the selected nodes by size notices; consecutive notices collapse.
func reportReplaceSelected(document report, selected map[*reportNode]bool) report {
	notices := map[*reportNode]bool{}
	compact := func(nodes []*reportNode) []*reportNode {
		result := []*reportNode{}
		for index, node := range nodes {
			if !notices[node] || index == 0 || !notices[nodes[index-1]] {
				result = append(result, node)
			}
		}
		return result
	}
	var inlines func(nodes []*reportNode) []*reportNode
	inlines = func(nodes []*reportNode) []*reportNode {
		mapped := make([]*reportNode, len(nodes))
		for index, node := range nodes {
			switch {
			case selected[node]:
				notice := &reportNode{Type: "text", Value: reportSizeNotice, Tainted: reportProvenance(false)}
				notices[notice] = true
				mapped[index] = notice
			case node.Children != nil:
				copied := *node
				copied.Children = inlines(node.Children)
				mapped[index] = &copied
			default:
				mapped[index] = node
			}
		}
		return compact(mapped)
	}
	var blocks func(nodes []*reportNode) []*reportNode
	blocks = func(nodes []*reportNode) []*reportNode {
		mapped := make([]*reportNode, len(nodes))
		for index, node := range nodes {
			if selected[node] {
				notice := &reportNode{Type: "paragraph", Tainted: reportProvenance(false), Children: []*reportNode{{Type: "text", Value: reportSizeNotice, Tainted: reportProvenance(false)}}}
				notices[notice] = true
				mapped[index] = notice
				continue
			}
			copied := *node
			switch {
			case node.Protected || reportProtectedType(node):
				mapped[index] = node
				continue
			case node.Type == "paragraph" || node.Type == "heading":
				copied.Children = inlines(node.Children)
			case node.Type == "details" || node.Type == "quote":
				copied.Children = blocks(node.Children)
			case node.Type == "list":
				copied.Items = make([][]*reportNode, len(node.Items))
				for item, children := range node.Items {
					copied.Items[item] = blocks(children)
				}
			case node.Type == "table":
				copied.Headers = make([][]*reportNode, len(node.Headers))
				for cell, children := range node.Headers {
					copied.Headers[cell] = inlines(children)
				}
				copied.Rows = make([][][]*reportNode, len(node.Rows))
				for row, cells := range node.Rows {
					copied.Rows[row] = make([][]*reportNode, len(cells))
					for cell, children := range cells {
						copied.Rows[row][cell] = inlines(children)
					}
				}
			}
			mapped[index] = &copied
		}
		return compact(mapped)
	}
	return report{Title: document.Title, Children: blocks(document.Children)}
}

// renderSized is renderSizedReport: the rendered title and body, replacing the
// largest agent-origin subtrees with a notice when the body exceeds maxLength.
func (r reportText) renderSized(document report, maxLength int) (string, string, error) {
	title, body, err := r.render(document)
	if err != nil || utf16Length(body) <= maxLength {
		return title, body, err
	}
	normalized, err := r.prepare(document)
	if err != nil {
		return "", "", err
	}
	type candidate struct {
		node *reportNode
		size int
	}
	candidates := []candidate{}
	var collect func(nodes []*reportNode)
	collect = func(nodes []*reportNode) {
		for _, node := range nodes {
			if node.Protected || reportProtectedType(node) {
				continue
			}
			if reportSizeRedactable(node) {
				candidates = append(candidates, candidate{node: node, size: reportTextSize(node)})
				continue
			}
			collect(node.Children)
			for _, item := range node.Items {
				collect(item)
			}
			for _, cell := range reportTableCells(node) {
				collect(cell)
			}
		}
	}
	collect(normalized.Children)
	slices.SortStableFunc(candidates, func(a, b candidate) int { return b.size - a.size })
	selected := map[*reportNode]bool{}
	remaining := utf16Length(body) - maxLength
	for _, item := range candidates {
		selected[item.node] = true
		remaining -= max(0, item.size-len(reportSizeNotice))
		if remaining <= 0 {
			break
		}
	}
	if title, body, err = r.render(reportReplaceSelected(normalized, selected)); err != nil || utf16Length(body) <= maxLength {
		return title, body, err
	}
	for _, item := range candidates {
		selected[item.node] = true
	}
	if title, body, err = r.render(reportReplaceSelected(normalized, selected)); err != nil || utf16Length(body) <= maxLength {
		return title, body, err
	}
	return "", "", fmt.Errorf("ERR_VALIDATION: Report body exceeds maximum length of %d characters; protected markers, footers, and framework content cannot be reduced", maxLength)
}

// renderIssue is renderIssueParameters: the sized title and body of an Issue.
func (r reportText) renderIssue(document report) (string, string, error) {
	title, body, err := r.renderSized(document, reportMaxBody)
	if err != nil {
		return "", "", err
	}
	if utf16Length(body) > reportMaxBody {
		return "", "", errors.New("ERR_VALIDATION: Issue body exceeds GitHub's maximum length of 65536 characters including attribution")
	}
	return title, body, nil
}
