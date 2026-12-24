// Package shelltext interprets Bash scripts containing GitHub Actions expressions.
package shelltext

import (
	"bytes"
	"errors"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/gradershell"
	"mvdan.cc/sh/v3/syntax"
)

var log = logger.New("workflow:template_injection_validation")

// Expressions includes incomplete trailing wrappers so validation can reject them.
func Expressions(source string) []string {
	spans, err := actionslanguageservice.ExtractExpressions(source)
	var expressions []string
	last := 0
	for _, span := range spans {
		expressions = append(expressions, source[span.Start:span.End])
		last = span.End
	}
	if err != nil {
		if start := strings.Index(source[last:], "${{"); start >= 0 {
			expressions = append(expressions, source[last+start:])
		}
	}
	return expressions
}

// UsesCodeEvaluation conservatively includes scripts that fail to parse.
func UsesCodeEvaluation(run string) bool {
	masked := maskShellActionsExpressions(run)
	tree, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(bytes.NewReader(masked), "")
	if err != nil {
		return true
	}

	expressions := conditions.ExpressionPattern.FindAllStringSubmatchIndex(run, -1)
	return gradershell.HasShellCodeEvaluation(tree, func(word *syntax.Word) bool {
		if _, literal := gradershell.LiteralWord(word); !literal {
			return true
		}
		start, end := int(word.Pos().Offset()), int(word.End().Offset())
		for _, expression := range expressions {
			if len(expression) >= 2 && start < expression[1] && expression[0] < end { //nolint:uncheckedsliceindex // The guard requires the complete match offset pair.
				return true
			}
		}
		return false
	})
}

func identity(s string) string { return s }

// QuotedHeredocs returns literal bodies (including closing delimiters) in source order.
// Unproven boundaries grant no exemption.
func QuotedHeredocs(content string) ([]string, bool) {
	spans, ok := regions(content, false)
	if !ok {
		return nil, false
	}
	var bodies []string
	for _, span := range spans {
		bodies = append(bodies, content[span.start:span.end])
	}
	return bodies, true
}

// WithoutQuotedHeredocs retains comments because Actions expands them before Bash runs.
func WithoutQuotedHeredocs(content string) (string, bool) {
	spans, ok := regions(content, false)
	if !ok {
		return content, false
	}
	return transformShellRegions(content, spans, identity, true), true
}

// TransformOutsideQuoted leaves the original script intact on uncertain boundaries.
func TransformOutsideQuoted(content string, transform func(string) string) string {
	spans, ok := regions(content, false)
	if !ok {
		return content
	}
	return transformShellRegions(content, spans, transform, false)
}

// TransformOutsideQuotedAt is like TransformOutsideQuoted but also passes each
// segment's byte offset in content to transform.
func TransformOutsideQuotedAt(content string, transform func(segment string, offset int) string) string {
	spans, ok := regions(content, false)
	if !ok {
		return content
	}
	var result strings.Builder
	pos := 0
	for _, span := range spans {
		if span.start < pos {
			continue // A containing protected region already covered this span.
		}
		result.WriteString(transform(content[pos:span.start], pos))
		result.WriteString(content[span.start:span.end])
		pos = span.end
	}
	result.WriteString(transform(content[pos:], pos))
	return result.String()
}

// BindLiteralHeredocs replaces a quoted heredoc with a Bash here-string.
// Both supply the final newline and leave shell syntax in the body literal.
func BindLiteralHeredocs(content string, bind func(string) string) string {
	if !strings.Contains(content, "<<") {
		return content
	}
	file, err := syntax.NewParser().Parse(bytes.NewReader(maskShellActionsExpressions(content)), "")
	if err != nil {
		return content
	}
	type edit struct {
		region
		text string
	}
	var edits []edit
	syntax.Walk(file, func(node syntax.Node) bool {
		r, ok := node.(*syntax.Redirect)
		if !ok || r.Hdoc == nil || len(r.Hdoc.Parts) == 0 {
			return true
		}
		quoted, valid := shellHeredocDelimiterQuoted(r.Word, content)
		if !valid || !quoted {
			return true
		}
		start, end := int(r.Hdoc.Pos().Offset()), int(r.Hdoc.End().Offset())
		if !quotedHeredocBoundaryMatches(content, start, end, r.Op == syntax.DashHdoc) {
			return false
		}
		closeLine := strings.LastIndex(content[:end], "\n")
		if closeLine < start {
			return false
		}
		body := content[start:closeLine]
		if !conditions.ContainsExpression(body) {
			return false
		}
		if r.Op == syntax.DashHdoc {
			lines := strings.Split(body, "\n")
			for i, line := range lines {
				lines[i] = strings.TrimLeft(line, "\t")
			}
			body = strings.Join(lines, "\n")
		}
		if end < len(content) {
			end++
		}
		edits = append(edits,
			edit{region{int(r.OpPos.Offset()), int(r.Word.End().Offset())}, `<<< "` + bind(body) + `"`},
			edit{region{start, end}, ""},
		)
		return false
	})
	slices.SortFunc(edits, func(a, b edit) int { return a.start - b.start })
	var out strings.Builder
	last := 0
	for _, e := range edits {
		out.WriteString(content[last:e.start])
		out.WriteString(e.text)
		last = e.end
	}
	out.WriteString(content[last:])
	return out.String()
}

// ExpressionQuotes identifies the surrounding shell quotes for generated
// arguments. Mask Actions syntax first so quotes in an expression are data.
func ExpressionQuotes(content string) map[int]byte {
	quotes := make(map[int]byte)
	file, err := syntax.NewParser().Parse(bytes.NewReader(maskShellActionsExpressions(content)), "")
	if err != nil {
		return quotes
	}
	expressions := conditions.ExpressionPattern.FindAllStringSubmatchIndex(content, -1)
	syntax.Walk(file, func(node syntax.Node) bool {
		var quote byte
		switch n := node.(type) {
		case *syntax.Redirect:
			if n.Hdoc == nil || len(n.Hdoc.Parts) == 0 {
				return true
			}
			// Expanding heredocs already prevent word splitting. Quotes would
			// become part of the input rather than delimit an argument.
			node = n.Hdoc
			quote = '"'
		case *syntax.SglQuoted:
			quote = '\''
		case *syntax.DblQuoted:
			quote = '"'
		case *syntax.CmdSubst:
			// A nested command starts a new quoting context.
		default:
			return true
		}
		for _, match := range expressions {
			if int(node.Pos().Offset()) <= match[0] && match[0] < int(node.End().Offset()) {
				quotes[match[0]] = quote
			}
		}
		return true
	})
	return quotes
}

// UnquotedExpressionStarts returns the byte offsets of Actions expressions that
// Bash would word-split and glob after expansion, because they appear in an
// unquoted word. Expressions in quotes, heredoc bodies, comments and arithmetic
// are excluded. An unparsable script returns no offsets.
func UnquotedExpressionStarts(content string) map[int]struct{} {
	starts := make(map[int]struct{})
	expressions := conditions.ExpressionPattern.FindAllStringSubmatchIndex(content, -1)
	if len(expressions) == 0 {
		return starts
	}
	masked := maskShellActionsExpressions(content)
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(bytes.NewReader(masked), "")
	if err != nil {
		return starts
	}
	skipped := make(map[*syntax.Word]struct{})
	skipDescendantWords := func(node syntax.Node) {
		syntax.Walk(node, func(child syntax.Node) bool {
			switch child.(type) {
			case *syntax.CmdSubst, *syntax.ProcSubst:
				return false
			}
			if word, ok := child.(*syntax.Word); ok {
				skipped[word] = struct{}{}
			}
			return true
		})
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch node := node.(type) {
		case *syntax.Redirect:
			if node.Op == syntax.Hdoc || node.Op == syntax.DashHdoc {
				skipped[node.Word] = struct{}{}
			}
			if node.Hdoc != nil {
				skipped[node.Hdoc] = struct{}{}
			}
		case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop:
			skipDescendantWords(node)
		case *syntax.CaseItem:
			for _, pattern := range node.Patterns {
				skipDescendantWords(pattern)
			}
		case *syntax.BinaryTest:
			switch node.Op {
			case syntax.TsMatchShort, syntax.TsMatch, syntax.TsNoMatch, syntax.TsReMatch:
				skipDescendantWords(node.Y)
			}
		case *syntax.ParamExp:
			if node.Repl != nil && node.Repl.Orig != nil {
				skipDescendantWords(node.Repl.Orig)
			}
			if node.Exp != nil && node.Exp.Word != nil {
				switch node.Exp.Op {
				case syntax.RemSmallPrefix, syntax.RemLargePrefix, syntax.RemSmallSuffix, syntax.RemLargeSuffix:
					skipDescendantWords(node.Exp.Word)
				}
			}
		case *syntax.Word:
			if _, skip := skipped[node]; skip {
				return true
			}
			for _, part := range node.Parts {
				var lit *syntax.Lit
				switch part := part.(type) {
				case *syntax.Lit:
					lit = part
				case *syntax.ParamExp:
					if part.Short {
						lit = part.Param
					}
				}
				if lit == nil {
					continue
				}
				litStart, litEnd := int(lit.Pos().Offset()), int(lit.End().Offset())
				for _, expression := range expressions {
					if len(expression) >= 2 && litStart < expression[1] && expression[0] < litEnd { //nolint:uncheckedsliceindex // The guard requires the complete match offset pair.
						start := expression[0] //nolint:uncheckedsliceindex // The guard requires the complete match offset pair.
						backslashes := 0
						for i := start - 1; i >= 0 && content[i] == '\\'; i-- {
							backslashes++
						}
						if backslashes%2 == 0 {
							starts[start] = struct{}{}
						}
					}
				}
			}
		}
		return true
	})
	return starts
}

type region struct {
	start, end int
}

func maskShellActionsExpressions(content string) []byte {
	masked := []byte(content)
	for _, loc := range conditions.ExpressionPattern.FindAllStringSubmatchIndex(content, -1) {
		if len(loc) < 2 {
			continue
		}
		for i := loc[0]; i < loc[1]; i++ { //nolint:uncheckedsliceindex // Match index pairs are byte offsets into this same content.
			if masked[i] != '\n' && masked[i] != '\r' { //nolint:uncheckedsliceindex // The matching span bounds i within masked.
				masked[i] = 'a' //nolint:uncheckedsliceindex // The matching span bounds i within masked.
			}
		}
	}
	return masked
}

// regions uses Bash syntax rather than delimiter heuristics. Masking
// Actions expressions preserves byte offsets while avoiding shell parse errors.
// A parse failure grants no heredoc exemption.
func regions(content string, includeComments bool) ([]region, bool) {
	if !strings.Contains(content, "<<") {
		return nil, true
	}
	masked := maskShellActionsExpressions(content)
	file, err := syntax.NewParser(syntax.KeepComments(true)).Parse(bytes.NewReader(masked), "")
	if err != nil {
		log.Printf("Cannot identify safe heredoc regions; scanning entire script")
		return nil, false
	}
	var regions []region
	valid := true
	syntax.Walk(file, func(node syntax.Node) bool {
		if comment, ok := node.(*syntax.Comment); ok && includeComments {
			regions = append(regions, region{
				start: int(comment.Pos().Offset()), end: int(comment.End().Offset()),
			})
		}
		redirect, ok := node.(*syntax.Redirect)
		if !ok || redirect.Hdoc == nil || len(redirect.Hdoc.Parts) == 0 {
			return true
		}
		start, end := int(redirect.Hdoc.Pos().Offset()), int(redirect.Hdoc.End().Offset())
		delimiter := content[redirect.Word.Pos().Offset():redirect.Word.End().Offset()]
		quoted, delimiterValid := shellHeredocDelimiterQuoted(redirect.Word, content)
		valid = valid && delimiterValid
		if quoted && !conditions.HasExpressionMarker(delimiter) {
			// mvdan can treat prefix-quoted delimiters as expanding, joining
			// body lines across continuations. Bash instead stops at the
			// first literal delimiter line. Never exempt an overlong body.
			if !quotedHeredocBoundaryMatches(content, start, end, redirect.Op == syntax.DashHdoc) {
				valid = false
			}
			regions = append(regions, region{start: start, end: end})
		}
		// Walk expanding bodies too: they may contain quoted inner heredocs.
		return true
	})
	slices.SortFunc(regions, func(a, b region) int {
		if a.start == b.start {
			return b.end - a.end
		}
		return a.start - b.start
	})
	return regions, valid
}

func shellHeredocDelimiterQuoted(word *syntax.Word, content string) (bool, bool) {
	quoted := false
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			// The parser removes unquoted backslash-newline continuations.
			quoted = quoted || strings.Contains(part.Value, "\\")
		case *syntax.SglQuoted:
			quoted = true
			// Bash decodes ANSI-C escapes that mvdan may retain.
			if part.Dollar && strings.Contains(part.Value, "\\") {
				return true, false
			}
		case *syntax.DblQuoted:
			quoted = true
			// Double-quoted escapes can likewise disagree with Bash.
			if strings.Contains(content[part.Pos().Offset():part.End().Offset()], "\\") {
				return true, false
			}
		default:
			return false, false
		}
	}
	return quoted, true
}

func quotedHeredocBoundaryMatches(content string, start, end int, stripTabs bool) bool {
	if start < 0 || end < start || end > len(content) {
		return false
	}
	if end < len(content) && !strings.HasPrefix(content[end:], "\n") {
		return false
	}
	// Hdoc.End includes the closing delimiter, but not its newline.
	closeStart := strings.LastIndex(content[:end], "\n") + 1
	if closeStart < start {
		return false
	}
	stop := content[closeStart:end]
	if stripTabs {
		stop = strings.TrimLeft(stop, "\t")
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(content[start:closeStart], "\n"), "\n") {
		if stripTabs {
			line = strings.TrimLeft(line, "\t")
		}
		if line == stop {
			return false
		}
	}
	return true
}

func transformShellRegions(content string, regions []region, transform func(string) string, skipQuoted bool) string {
	var result strings.Builder
	pos := 0
	for _, region := range regions {
		if region.start < pos {
			continue // A containing protected region already covered this span.
		}
		result.WriteString(transform(content[pos:region.start]))
		if skipQuoted {
			result.WriteByte('\n')
		} else {
			result.WriteString(content[region.start:region.end])
		}
		pos = region.end
	}
	result.WriteString(transform(content[pos:]))
	return result.String()
}

// TransformExecutable shares the compiler's Bash heredoc and comment
// boundaries with source migrations. Unproven boundaries return the original
// script and an actionable, value-free error before invoking transform.
func TransformExecutable(content string, transform func(string) string) (string, error) {
	regions, parsed := regions(content, true)
	if !parsed {
		return content, errors.New("cannot prove Bash heredoc boundaries; manually use a literal, simply quoted delimiter with an exact closing line, or move dynamic data into env bindings")
	}
	if !strings.Contains(content, "<<") {
		return transformOutsideShellLineComments(content, transform), nil
	}
	return transformShellRegions(content, regions, transform, false), nil
}

func isShellCommentStart(content string, index int) bool {
	if index == 0 {
		return true
	}
	if index < 0 || index >= len(content) {
		return false
	}
	prev := content[index-1] //nolint:uncheckedsliceindex // index is checked above.
	return prev == ' ' || prev == '\t' || prev == '\n' || prev == '\r' || prev == ';'
}

func transformOutsideShellLineComments(content string, transform func(string) string) string {
	var result strings.Builder
	result.Grow(len(content))

	inSingleQuote := false
	inDoubleQuote := false
	escaped := false
	segmentStart := 0

	for i := 0; i < len(content); {
		ch := content[i] //nolint:uncheckedsliceindex // i is bounded by the loop condition.

		if ch == '\n' {
			escaped = false
			i++
			continue
		}

		if escaped {
			escaped = false
			i++
			continue
		}

		if ch == '\\' && !inSingleQuote {
			escaped = true
			i++
			continue
		}

		if ch == '\'' && !inDoubleQuote {
			inSingleQuote = !inSingleQuote
			i++
			continue
		}

		if ch == '"' && !inSingleQuote {
			inDoubleQuote = !inDoubleQuote
			i++
			continue
		}

		if ch == '#' && !inSingleQuote && !inDoubleQuote && isShellCommentStart(content, i) {
			result.WriteString(transform(content[segmentStart:i]))

			commentEnd := i
			for commentEnd < len(content) && content[commentEnd] != '\n' { //nolint:uncheckedsliceindex // commentEnd is bounded by the loop condition.
				commentEnd++
			}
			result.WriteString(content[i:commentEnd])
			segmentStart = commentEnd
			i = commentEnd
			continue
		}

		i++
	}

	result.WriteString(transform(content[segmentStart:]))
	return result.String()
}
