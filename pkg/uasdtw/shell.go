package uasdtw

import (
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/gradershell"
	"mvdan.cc/sh/v3/syntax"
)

type shellOp struct {
	label, resource, access string
	sequence                []string
}

var unknownShell = shellOp{label: "unknown", resource: "unknown", access: "unknown"}

func (s step) shellLabel(i int) string {
	if i >= len(s.shell) {
		return "shell.end"
	}
	return s.shell[i]
}

// Keep one DTW step per tool invocation. The private sequence contains only
// canonical operation labels and operators, never command text or arguments.
func shellOperation(command string) shellOp {
	if command == "" || len(command) > 8192 || strings.ContainsRune(command, 0) {
		return unknownShell
	}
	var p shellProjection
	if !p.parse(command, 0) || p.calls == 0 {
		return unknownShell
	}
	if p.calls == 1 {
		return p.first
	}
	op := shellOp{label: "shell.sequence", resource: "shell", access: "execute"}
	if p.unknown {
		op = unknownShell
	}
	op.sequence = p.sequence
	return op
}

type shellProjection struct {
	sequence []string
	first    shellOp
	calls    int
	unknown  bool
}

func (p *shellProjection) parse(command string, wrappers int) bool {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil || len(file.Stmts) == 0 {
		return false
	}
	for i, stmt := range file.Stmts {
		if i > 0 {
			p.sequence = append(p.sequence, "shell.next")
		}
		if !p.statement(stmt, wrappers, 0, len(file.Stmts) == 1) {
			return false
		}
	}
	return true
}

func (p *shellProjection) statement(stmt *syntax.Stmt, wrappers, depth int, standalone bool) bool {
	if depth >= 32 || p.calls >= 32 || stmt.Background || stmt.Negated || stmt.Coprocess || stmt.Disown {
		return false
	}
	for _, r := range stmt.Redirs {
		// Allow only literal diagnostic redirections (2>&1 or 2>/dev/null).
		target, ok := gradershell.LiteralWord(r.Word)
		diagnostic := r.Op == syntax.DplOut && target == "1" || r.Op == syntax.RdrOut && target == "/dev/null"
		if !ok || r.N == nil || r.N.Value != "2" || !diagnostic {
			return false
		}
	}
	switch cmd := stmt.Cmd.(type) {
	case *syntax.BinaryCmd:
		if !p.statement(cmd.X, wrappers, depth+1, false) {
			return false
		}
		var operator string
		switch cmd.Op {
		case syntax.AndStmt:
			operator = "shell.and"
		case syntax.OrStmt:
			operator = "shell.or"
		case syntax.Pipe:
			operator = "shell.pipe"
		case syntax.PipeAll:
			operator = "shell.pipe_all"
		default:
			return false
		}
		p.sequence = append(p.sequence, operator)
		return p.statement(cmd.Y, wrappers, depth+1, false)
	case *syntax.CallExpr:
		if len(cmd.Assigns) != 0 || len(cmd.Args) == 0 {
			return false
		}
		words := make([]string, len(cmd.Args))
		for i, arg := range cmd.Args {
			word, ok := gradershell.LiteralWord(arg)
			if !ok {
				return false
			}
			words[i] = word
		}
		switch words[0] {
		case "bash", "sh", "/bin/bash", "/bin/sh", "/usr/bin/bash", "/usr/bin/sh":
			if wrappers >= 2 || len(words) != 3 || (words[1] != "-c" && words[1] != "-lc" && words[1] != "-cl") {
				return false
			}
			if standalone {
				return p.parse(words[2], wrappers+1)
			}
			p.sequence = append(p.sequence, "shell.begin")
			ok := p.parse(words[2], wrappers+1)
			p.sequence = append(p.sequence, "shell.end")
			return ok
		}
		op := literalOperation(words)
		if p.calls == 0 {
			p.first = op
		}
		p.calls++
		p.unknown = p.unknown || op.label == "unknown"
		p.sequence = append(p.sequence, op.label)
		return true
	default:
		return false
	}
}

// Only the line-print subset of sed is a read. Scripts can write files or
// execute commands even when all shell words are literal.
var sedPrint = regexp.MustCompile(`^[0-9]+(,[0-9]+)?p$`)

func literalOperation(words []string) shellOp {
	var prefix [3]string
	copy(prefix[:], words)
	name, verb, sub := prefix[0], prefix[1], prefix[2]
	switch name {
	case "git":
		for _, arg := range words[1:] {
			if strings.HasPrefix(arg, "--output") || arg == "--ext-diff" || arg == "--textconv" || strings.HasPrefix(arg, "--open-files-in-pager") || strings.HasPrefix(arg, "-O") {
				return unknownShell
			}
		}
		switch verb {
		case "diff", "status", "show", "log", "ls-files", "rev-parse":
			return shellOp{label: "vcs." + verb, resource: "repository", access: "read"}
		case "grep":
			return shellOp{label: "code.search", resource: "code", access: "read"}
		}
	case "rg", "grep":
		for _, arg := range words[1:] {
			if arg == "--pre" || strings.HasPrefix(arg, "--pre=") || strings.HasPrefix(arg, "--hostname-bin") {
				return unknownShell
			}
		}
		if name == "rg" && verb == "--files" {
			return shellOp{label: "file.list", resource: "file", access: "read"}
		}
		return shellOp{label: "code.search", resource: "code", access: "read"}
	case "cat", "nl":
		return shellOp{label: "file.read", resource: "file", access: "read"}
	case "head", "tail":
		return shellOp{label: "file." + name, resource: "file", access: "read"}
	case "wc":
		return shellOp{label: "file.count", resource: "file", access: "read"}
	case "jq":
		return shellOp{label: "data.query", resource: "data", access: "execute"}
	case "sed":
		if verb == "-n" && sedPrint.MatchString(sub) && (len(words) == 3 || len(words) == 4 && !strings.HasPrefix(words[3], "-")) {
			return shellOp{label: "file.range", resource: "file", access: "read"}
		}
	case "ls":
		return shellOp{label: "file.list", resource: "file", access: "read"}
	case "pwd", "stat":
		return shellOp{label: "file.inspect", resource: "file", access: "read"}
	case "cd":
		return shellOp{label: "directory.change", resource: "directory", access: "execute"}
	case "echo":
		return shellOp{label: "shell.echo", resource: "shell", access: "execute"}
	case "go", "npm":
		if verb == "test" {
			return shellOp{label: "test.execute", resource: "code", access: "execute"}
		}
	case "gh":
		if verb == "pr" && sub == "create" {
			return shellOp{label: "pull_request.create", resource: "pull_request", access: "write"}
		}
		if verb == "pr" && (sub == "view" || sub == "diff" || sub == "list") {
			return shellOp{label: "pull_request." + sub, resource: "pull_request", access: "read"}
		}
	case "work-queue":
		if verb == "--help" && len(words) == 2 || sub == "--help" && len(words) == 3 {
			return shellOp{label: "work_queue.help", resource: "work_queue", access: "read"}
		}
		switch verb {
		case "work_queue_read":
			return shellOp{label: "work_queue.read", resource: "work_queue", access: "read"}
		case "work_queue_submit", "work_queue_dispatch_next", "work_queue_idle", "work_queue_claim_finish":
			return shellOp{label: "work_queue." + strings.TrimPrefix(verb, "work_queue_"), resource: "work_queue", access: "execute"}
		}
	case "safeoutputs":
		if verb == "--help" && len(words) == 2 || sub == "--help" && len(words) == 3 {
			return shellOp{label: "safe_output.help", resource: "safe_output", access: "read"}
		}
		switch verb {
		case "noop", "report_incomplete", "report_missing_data", "add_comment", "create_issue", "create_pull_request", "submit_pull_request_review", "create_pull_request_review_comment":
			return shellOp{label: "safe_output." + verb, resource: "safe_output", access: "execute"}
		}
	}
	return unknownShell
}
