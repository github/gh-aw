package lint

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/taint"
	"github.com/rhysd/actionlint"
	"mvdan.cc/sh/v3/syntax"
)

// UnpinnedPackageExecRule reports run steps, MCP scripts and MCP servers that
// download and execute or install packages without an exact version, such as
// npx -y pkg, uvx pkg, go install pkg@latest or pip install pkg.
func UnpinnedPackageExecRule() Rule {
	return Rule{
		ID: "unpinned-package-exec", Description: "Pin packages that run steps and MCP servers download and execute",
		Severity: Warning, Targets: ActionsAST | AWAST, Check: checkUnpinnedPackageExec,
	}
}

const unpinnedPackageReason = "so each run can execute different, unreviewed code"

var (
	npmExactVersion   = regexp.MustCompile(`^[=v]?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
	goImmutableSuffix = regexp.MustCompile(`^(v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+incompatible)?|[0-9a-fA-F]{40})$`)
	uvExactVersion    = regexp.MustCompile(`^v?\d+\.\d+\.\d+[0-9A-Za-z.+!-]*$`)
	npmGitCommit      = regexp.MustCompile(`#([0-9a-fA-F]{40})$`)
	pythonGitCommit   = regexp.MustCompile(`@([0-9a-fA-F]{40})$`)
	pipCommand        = regexp.MustCompile(`^pip(3(\.\d+)?)?$`)
	pythonCommand     = regexp.MustCompile(`^python(3(\.\d+)?)?$`)
	dynamicShellRef   = regexp.MustCompile(`\$\{\{[^}]*\}\}|\$\{[^}]*\}|\$\([^)]*\)|\$[A-Za-z_][A-Za-z0-9_]*`)
)

const dynamicPackageValue = "$DYNAMIC"

// packageCommand is one simple command with runtime-known values represented
// by dynamicPackageValue.
type packageCommand struct {
	args []string
	line int
}

type packageScript struct {
	path             string
	commands         []packageCommand
	workingDirectory string
}

func checkUnpinnedPackageExec(ctx context.Context, input Input) ([]Diagnostic, error) {
	if err := integrityInput(ctx, input); err != nil {
		return nil, err
	}
	// Compiled workflows include generated steps that gh-aw pins or owns, so
	// when the authored document is available only authored content is linted.
	var blocks []aw.ExecutionBlock
	var err error
	source, shellInput := ActionsAST, input
	if input.Document != nil {
		blocks, err = aw.ExecutionBlocks(ctx, input.Document)
		if block, ok := activationStepsBlock(input.Document); ok {
			blocks = append(blocks, block)
		}
		source, shellInput.Workflow = AWAST, nil
	} else {
		blocks, err = executionPolicyBlocks(ctx, input)
	}
	failures := []error{err}
	var diagnostics []Diagnostic
	report := func(messages []string, path string, line int, source ASTTargets) {
		for _, message := range messages {
			diagnostics = append(diagnostics, Diagnostic{Source: source, Path: path, Line: line, Message: message})
		}
	}
	checkScript := func(script packageScript, source ASTTargets, installed map[string]struct{}) {
		directory := script.workingDirectory
		for _, command := range script.commands {
			if nextDirectory, isChange := packageCommandDirectory(command.args, directory); isChange {
				directory = nextDirectory
				continue
			}
			_, isInstalled := installed[directory]
			report(unpinnedPackageMessages(command.args, directory != "" && isInstalled), script.path, command.line, source)
			if directory != "" && projectInstallCommand(command.args) {
				installed[directory] = struct{}{}
			}
		}
	}
	for _, block := range blocks {
		installed := make(map[string]struct{})
		for _, step := range block.Steps {
			if err := ctx.Err(); err != nil {
				return diagnostics, errors.Join(append(failures, err)...)
			}
			script, ok := step.Fields["run"].(string)
			if !ok {
				continue
			}
			shell, known := packageExecRunShell(shellInput, block, step)
			if !known || !posixRunShell(shell) {
				continue
			}
			commands, err := packageCommands(ctx, script, step.Path+".run")
			failures = append(failures, err)
			checkScript(packageScript{
				path: step.Path + ".run", commands: commands,
				workingDirectory: packageWorkingDirectory(input, block, step),
			}, source, installed)
		}
	}

	resolved := input.ResolvedMCPScripts
	if resolved == nil && input.Document != nil {
		resolved = make(map[string]string)
		tools, _ := input.Document.Frontmatter["mcp-scripts"].(map[string]any)
		for name, value := range tools {
			if fields, ok := value.(map[string]any); ok {
				if script, ok := fields["run"].(string); ok {
					resolved[name] = script
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(resolved)) {
		path := "mcp-scripts." + name + ".run"
		commands, err := packageCommands(ctx, resolved[name], path)
		failures = append(failures, err)
		checkScript(packageScript{path: path, commands: commands, workingDirectory: "."}, AWAST, make(map[string]struct{}))
	}

	if input.Document == nil {
		return diagnostics, errors.Join(failures...)
	}

	servers, err := authoredPolicyMapping(ctx, input, "mcp-servers")
	failures = append(failures, err)
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		if err := ctx.Err(); err != nil {
			return diagnostics, errors.Join(append(failures, err)...)
		}
		server, err := policyMapping(servers[name], "mcp-servers."+name)
		failures = append(failures, err)
		args, path, ok := mcpServerCommand(server, "mcp-servers."+name)
		if ok {
			// An MCP server has no install step, so npx always downloads.
			report(unpinnedPackageMessages(args, false), path, 0, AWAST)
		}
	}
	return diagnostics, errors.Join(failures...)
}

// activationStepsBlock returns authored on.steps, which compile into the
// pre-activation job and are not visited by aw.ExecutionBlocks.
func activationStepsBlock(document *aw.Document) (aw.ExecutionBlock, bool) {
	on, _ := document.Frontmatter["on"].(map[string]any)
	steps, _ := on["steps"].([]any)
	if len(steps) == 0 {
		return aw.ExecutionBlock{}, false
	}
	runner := frameworkPackageRunner(document)
	block := aw.ExecutionBlock{Path: "on", Fields: map[string]any{"runs-on": runner}}
	for index, raw := range steps {
		if fields, ok := raw.(map[string]any); ok {
			block.Steps = append(block.Steps, aw.ExecutionStep{Path: fmt.Sprintf("on.steps[%d]", index), Section: "steps", Fields: fields})
		}
	}
	return block, true
}

func frameworkPackageRunner(document *aw.Document) any {
	if outputs, ok := document.Frontmatter["safe-outputs"].(map[string]any); ok && outputs["runs-on"] != nil {
		return outputs["runs-on"]
	}
	if runner := document.Frontmatter["runs-on-slim"]; runner != nil {
		return runner
	}
	return "ubuntu-latest"
}

func packageExecRunShell(input Input, block aw.ExecutionBlock, step aw.ExecutionStep) (string, bool) {
	if input.Document != nil {
		switch {
		case block.Path == "safe-outputs":
			if block.Fields["runs-on"] == nil {
				fields := maps.Clone(block.Fields)
				fields["runs-on"] = frameworkPackageRunner(input.Document)
				block.Fields = fields
			}
		case strings.HasPrefix(block.Path, "safe-outputs.jobs."):
			if block.Fields["runs-on"] == nil {
				fields := maps.Clone(block.Fields)
				fields["runs-on"] = frameworkPackageRunner(input.Document)
				block.Fields = fields
			}
		}
	}
	return policyRunShell(input, block, step)
}

// mcpServerCommand returns the literal command line of a stdio MCP server.
func mcpServerCommand(server map[string]any, serverPath string) ([]string, string, bool) {
	command, ok := server["command"].(string)
	if !ok || command == "" {
		return nil, "", false
	}
	args := strings.Fields(command)
	raw, hasArgs := server["args"]
	if !hasArgs {
		return mcpLiteralArgs(args), serverPath + ".command", true
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, "", false
	}
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			return nil, "", false
		}
		args = append(args, text)
	}
	return mcpLiteralArgs(args), serverPath + ".args", true
}

func mcpLiteralArgs(args []string) []string {
	for index, arg := range args {
		args[index] = dynamicShellRef.ReplaceAllStringFunc(arg, func(string) string { return dynamicPackageValue })
	}
	return args
}

func packageWorkingDirectory(input Input, block aw.ExecutionBlock, step aw.ExecutionStep) string {
	if value, present := step.Fields["working-directory"]; present {
		directory, known := staticWorkingDirectory(value)
		if known {
			return directory
		}
		return ""
	}
	if directory, known := defaultRunWorkingDirectory(block.Fields); known {
		return directory
	}
	if defaultRunWorkingDirectorySet(block.Fields) {
		return ""
	}
	if input.Workflow != nil {
		if directory, known := defaultRunWorkingDirectory(map[string]any{"defaults": input.Workflow.Defaults}); known {
			return directory
		}
		if defaultRunWorkingDirectorySet(map[string]any{"defaults": input.Workflow.Defaults}) {
			return ""
		}
	}
	if input.Document != nil {
		if directory, known := defaultRunWorkingDirectory(input.Document.Frontmatter); known {
			return directory
		}
		if defaultRunWorkingDirectorySet(input.Document.Frontmatter) {
			return ""
		}
	}
	return "."
}

func defaultRunWorkingDirectory(fields map[string]any) (string, bool) {
	value, present := defaultRunWorkingDirectoryValue(fields)
	if !present {
		return "", false
	}
	return staticWorkingDirectory(value)
}

func defaultRunWorkingDirectoryValue(fields map[string]any) (any, bool) {
	defaults, _ := fields["defaults"].(map[string]any)
	run, _ := defaults["run"].(map[string]any)
	value, present := run["working-directory"]
	return value, present
}

func defaultRunWorkingDirectorySet(fields map[string]any) bool {
	_, present := defaultRunWorkingDirectoryValue(fields)
	return present
}

func staticWorkingDirectory(value any) (string, bool) {
	directory, ok := value.(string)
	if !ok || directory == "" || strings.ContainsAny(directory, "$`") {
		return "", false
	}
	if path.IsAbs(directory) {
		return path.Clean(directory), true
	}
	return path.Clean(path.Join(".", directory)), true
}

func packageCommandDirectory(args []string, current string) (string, bool) {
	if len(args) == 0 || path.Base(args[0]) != "cd" {
		return current, false
	}
	if len(args) != 2 || args[1] == "" || strings.ContainsAny(args[1], "$`") || args[1] == "-" {
		return "", true
	}
	if current == "" && !path.IsAbs(args[1]) {
		return "", true
	}
	if path.IsAbs(args[1]) {
		return path.Clean(args[1]), true
	}
	return path.Clean(path.Join(current, args[1])), true
}

func packageShellLiteral(word *syntax.Word, script string, masked [][2]uint) string {
	var text strings.Builder
	var parts func([]syntax.WordPart)
	parts = func(values []syntax.WordPart) {
		for _, value := range values {
			switch value := value.(type) {
			case *syntax.Lit:
				start, end := value.Pos().Offset(), value.End().Offset()
				cursor := start
				for _, span := range masked {
					if span[0] >= end || span[1] <= start {
						continue
					}
					spanStart, spanEnd := max(span[0], start), min(span[1], end)
					if spanStart > cursor {
						text.WriteString(script[cursor:spanStart])
					}
					text.WriteString(dynamicPackageValue)
					cursor = spanEnd
				}
				if cursor == start {
					text.WriteString(value.Value)
				} else if cursor < end {
					text.WriteString(script[cursor:end])
				}
			case *syntax.SglQuoted:
				text.WriteString(value.Value)
			case *syntax.DblQuoted:
				parts(value.Parts)
			default:
				text.WriteString(dynamicPackageValue)
			}
		}
	}
	parts(word.Parts)
	return text.String()
}

// packageCommands parses a POSIX shell script and returns its simple commands
// after removing wrappers such as sudo and env.
func packageCommands(ctx context.Context, script, diagnosticPath string) ([]packageCommand, error) {
	rendered := []byte(script)
	var masked [][2]uint
	err := taint.VisitInterpolations(ctx, script, diagnosticPath, func(start, end, _ int, _ actionlint.ExprNode) error {
		maskBashRange(rendered[start:end], 'x')
		masked = append(masked, [2]uint{uint(start), uint(end)})
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	tree, err := syntax.NewParser().Parse(bytes.NewReader(rendered), "")
	if err != nil {
		// Shell syntax errors belong to other checks.
		return nil, ctx.Err()
	}
	var commands []packageCommand
	syntax.Walk(tree, func(node syntax.Node) bool {
		if ctx.Err() != nil {
			return false
		}
		call, ok := node.(*syntax.CallExpr)
		if !ok {
			return true
		}
		words := remoteUnwrapCommand(call.Args)
		if len(words) == 0 {
			return true
		}
		args := make([]string, len(words))
		for index, word := range words {
			// GitHub expressions are runner-provided values, not literal versions.
			args[index] = packageShellLiteral(word, script, masked)
		}
		commands = append(commands, packageCommand{args: args, line: int(call.Pos().Line())})
		return true
	})
	return commands, ctx.Err()
}

// packageOperands separates positional operands from flags. Flags listed in
// valueFlags consume the next argument unless written as --flag=value. With
// stopAtFirst, parsing ends at the first operand, which is then followed by
// arguments of the executed program.
func packageOperands(args []string, valueFlags map[string]struct{}, attachedShort, stopAtFirst bool) ([]string, map[string][]string) {
	var operands []string
	flags := make(map[string][]string)
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--":
			operands = append(operands, args[index+1:]...)
			return operands, flags
		case len(arg) < 2 || arg[0] != '-':
			operands = append(operands, arg)
			if stopAtFirst {
				return operands, flags
			}
		case hasPackageValueFlag(valueFlags, arg):
			value := ""
			if index+1 < len(args) {
				index++
				value = args[index]
			}
			flags[arg] = append(flags[arg], value)
		case strings.Contains(arg, "="):
			name, value, _ := strings.Cut(arg, "=")
			flags[name] = append(flags[name], value)
		case attachedShort && arg[1] != '-' && len(arg) > 2:
			for offset := 1; offset < len(arg); offset++ {
				name := "-" + arg[offset:offset+1]
				if hasPackageValueFlag(valueFlags, name) {
					value := arg[offset+1:]
					if value == "" && index+1 < len(args) {
						index++
						value = args[index]
					}
					flags[name] = append(flags[name], value)
					break
				}
				flags[name] = append(flags[name], "")
			}
		default:
			flags[arg] = append(flags[arg], "")
		}
	}
	return operands, flags
}

func packageFlagSet(names ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set
}

func hasPackageValueFlag(flags map[string]struct{}, name string) bool {
	_, ok := flags[name]
	return ok
}

func hasPackageFlag(flags map[string][]string, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return flags[name] != nil })
}

func packageFlagEnabled(flags map[string][]string, names ...string) bool {
	for _, name := range names {
		values := flags[name]
		if len(values) == 0 {
			continue
		}
		switch strings.ToLower(values[len(values)-1]) {
		case "", "true", "1", "yes", "on":
			return true
		}
	}
	return false
}

func packageFlagValues(flags map[string][]string, names ...string) []string {
	var values []string
	for _, name := range names {
		values = append(values, flags[name]...)
	}
	return values
}

var (
	npxValueFlags = packageFlagSet("-p", "--package", "-c", "--call", "--prefix", "--registry", "--cache", "--userconfig",
		"-w", "--workspace", "--node-options", "--loglevel", "--shell", "--script-shell")
	npmExecValueFlags = packageFlagSet("--package", "--call", "--prefix", "--registry", "--cache", "--userconfig", "-w",
		"--workspace", "--node-options", "--loglevel", "--shell", "--script-shell")
	npmInstallValueFlags = packageFlagSet("--prefix", "--registry", "--cache", "--userconfig", "-w", "--workspace",
		"--tag", "--omit", "--include", "--install-strategy", "--loglevel", "--script-shell")
	uvxValueFlags = packageFlagSet("--from", "--with", "--with-editable", "-p", "--python", "--index", "--index-url",
		"--extra-index-url", "--default-index", "-c", "--constraints", "--overrides", "--with-requirements", "--directory",
		"--project", "--config-file", "--cache-dir", "--color", "--resolution", "--prerelease", "--exclude-newer")
	pipxValueFlags = packageFlagSet("--spec", "--python", "--index-url", "--pip-args", "--suffix")
	goValueFlags   = packageFlagSet("-tags", "-ldflags", "-mod", "-o", "-modfile", "-gcflags", "-asmflags", "-p",
		"-buildmode", "-pkgdir", "-toolexec", "-overlay", "-pgo", "-C", "-exec", "-coverpkg", "-covermode")
	pipValueFlags = packageFlagSet("-r", "--requirement", "-c", "--constraint", "-e", "--editable", "-t", "--target",
		"-i", "--index-url", "--extra-index-url", "-f", "--find-links", "--prefix", "--root", "--python", "--platform",
		"--python-version", "--implementation", "--abi", "--src", "--upgrade-strategy", "--progress-bar", "--log",
		"--cache-dir", "--cert", "--client-cert", "--proxy", "--retries", "--timeout", "--exists-action",
		"--trusted-host", "--global-option", "--config-settings", "-C", "--report", "--only-binary", "--no-binary",
		"--use-feature", "--use-deprecated", "--root-user-action", "--keyring-provider")
	uvPipValueFlags = packageFlagSet("-r", "--requirement", "-c", "--constraint", "-e", "--editable", "-t", "--target",
		"-i", "--index-url", "--extra-index-url", "-f", "--find-links", "--prefix", "--root", "--python", "--platform",
		"--python-version", "--implementation", "--abi", "--src", "--upgrade-strategy", "--progress-bar", "--log",
		"--cache-dir", "--cert", "--client-cert", "--proxy", "--retries", "--timeout", "--exists-action",
		"--trusted-host", "--global-option", "--config-settings", "-C", "--report", "--only-binary", "--no-binary",
		"--use-feature", "--use-deprecated", "--root-user-action", "--keyring-provider", "-p", "--prerelease",
		"--project", "--directory", "--config-file", "--resolution")
)

// projectInstallCommand reports lockfile-driven dependency installs such as
// npm ci, bare npm install, yarn install, pnpm install and bun install.
func projectInstallCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch path.Base(args[0]) {
	case "npm":
		if len(args) > 1 && (args[1] == "ci" || npmInstallVerb(args[1])) {
			operands, flags := packageOperands(args[2:], npmInstallValueFlags, false, false)
			if hasPackageFlag(flags, "--package-lock-only") {
				return false
			}
			if args[1] == "ci" {
				return true
			}
			return len(operands) == 0 && !hasPackageFlag(flags, "-g", "--global", "--package-lock-only")
		}
	case "yarn":
		return len(args) == 1 || len(args) > 1 && (args[1] == "install" || args[1] == "i")
	case "pnpm", "bun":
		return len(args) > 1 && (args[1] == "install" || args[1] == "i")
	}
	return false
}

func npmInstallVerb(verb string) bool {
	switch verb {
	case "install", "i", "add", "in", "ins", "inst", "insta", "instal", "isnt", "isnta", "isntal", "isntall":
		return true
	}
	return false
}

// unpinnedPackageMessages returns one message per package that the command
// executes or installs without an exact or immutable version.
func unpinnedPackageMessages(args []string, projectInstall bool) []string {
	return slices.DeleteFunc(unpinnedPackageFindings(args, projectInstall), func(message string) bool { return message == "" })
}

func unpinnedPackageFindings(args []string, projectInstall bool) []string {
	if len(args) == 0 || args[0] == "" {
		return nil
	}
	name := path.Base(args[0])
	rest := args[1:]
	sub := func(index int) string {
		if index < len(rest) {
			return rest[index]
		}
		return ""
	}
	switch {
	case name == "npx":
		return npxMessages("npx", rest, projectInstall)
	case name == "npm" && (sub(0) == "exec" || sub(0) == "x"):
		return npmExecMessages("npm exec", rest[1:], projectInstall)
	case name == "npm" && npmInstallVerb(sub(0)):
		return npmInstallMessages(rest[1:])
	case name == "uvx":
		return uvxMessages("uvx", rest)
	case name == "uv" && sub(0) == "tool" && (sub(1) == "run" || sub(1) == "install"):
		return uvxMessages("uv tool "+sub(1), rest[2:])
	case name == "uv" && sub(0) == "pip" && sub(1) == "install":
		return pipMessages("uv pip install", rest[2:])
	case name == "pipx" && (sub(0) == "run" || sub(0) == "install"):
		return pipxMessages(sub(0), rest[1:])
	case name == "go" && (sub(0) == "install" || sub(0) == "run"):
		return goMessages(sub(0), rest[1:])
	case pipCommand.MatchString(name) && sub(0) == "install":
		return pipMessages(name+" install", rest[1:])
	case pythonCommand.MatchString(name):
		for index := 0; index+2 < len(rest); index++ {
			if rest[index] == "-m" {
				if rest[index+1] == "pip" && rest[index+2] == "install" {
					return pipMessages(name+" -m pip install", rest[index+3:])
				}
				break
			}
		}
	}
	return nil
}

func npxMessages(tool string, args []string, projectInstall bool) []string {
	operands, flags := packageOperands(args, npxValueFlags, false, true)
	if packageFlagEnabled(flags, "--no", "--no-install", "--offline") {
		return nil
	}
	specs := packageFlagValues(flags, "-p", "--package")
	return npmExecPackageMessages(tool, specs, operands, projectInstall)
}

func npmExecMessages(tool string, args []string, projectInstall bool) []string {
	operands, flags := packageOperands(args, npmExecValueFlags, false, false)
	if packageFlagEnabled(flags, "--no", "--no-install", "--offline") {
		return nil
	}
	specs := packageFlagValues(flags, "--package")
	return npmExecPackageMessages(tool, specs, operands, projectInstall)
}

func npmExecPackageMessages(tool string, specs, operands []string, projectInstall bool) []string {
	explicit := len(specs) > 0
	if !explicit {
		if len(operands) == 0 {
			return nil
		}
		specs = operands[:1]
	}
	var messages []string
	for _, spec := range specs {
		name, version, check := npmPackageSpec(spec)
		if !check || version == "" && projectInstall && !explicit && name != "" {
			continue
		}
		messages = append(messages, unpinnedPackageMessage(tool+" runs", spec, version, npmExactVersion.MatchString(version),
			npmPinExample(name), "or install it from a committed lockfile with npm ci"))
	}
	return messages
}

func npmInstallMessages(args []string) []string {
	operands, flags := packageOperands(args, npmInstallValueFlags, false, false)
	if len(operands) == 0 {
		if hasPackageFlag(flags, "-g", "--global", "--package-lock-only") {
			return nil
		}
		return []string{"npm install without package arguments resolves dependencies at run time and can rewrite package-lock.json " +
			unpinnedPackageReason + "; use npm ci with a committed package-lock.json so the install matches the reviewed lockfile"}
	}
	var messages []string
	for _, spec := range operands {
		if name, version, check := npmPackageSpec(spec); check {
			messages = append(messages, unpinnedPackageMessage("npm install installs", spec, version,
				npmExactVersion.MatchString(version), npmPinExample(name), ""))
		}
	}
	return messages
}

func uvxMessages(tool string, args []string) []string {
	operands, flags := packageOperands(args, uvxValueFlags, false, tool != "uv tool install")
	specs := packageFlagValues(flags, "--from")
	if len(specs) == 0 {
		specs = operands
		if tool != "uv tool install" && len(specs) > 1 {
			specs = specs[:1]
		}
	}
	specs = append(specs, packageFlagValues(flags, "--with")...)
	if hasPackageFlag(flags, "-c", "--constraints") {
		return nil
	}
	var messages []string
	for _, spec := range specs {
		if strings.ContainsAny(spec, "$`") {
			continue
		}
		if base, version, ok := strings.Cut(spec, "@"); ok && !strings.Contains(spec, "://") && !strings.Contains(base, " ") {
			messages = append(messages, unpinnedPackageMessage(tool+" runs", spec, version,
				version != "latest" && uvExactVersion.MatchString(version), base+"==<version>", ""))
			continue
		}
		if message, ok := pythonSpecMessage(tool+" runs", spec, ""); ok {
			messages = append(messages, message)
		}
	}
	return messages
}

func pipxMessages(verb string, args []string) []string {
	operands, flags := packageOperands(args, pipxValueFlags, false, verb == "run")
	specs := packageFlagValues(flags, "--spec")
	if len(specs) == 0 {
		specs = operands
		if verb == "run" && len(specs) > 1 {
			specs = specs[:1]
		}
	}
	var messages []string
	for _, spec := range specs {
		if message, ok := pythonSpecMessage("pipx "+verb+" runs", spec, ""); ok {
			messages = append(messages, message)
		}
	}
	return messages
}

func pipMessages(tool string, args []string) []string {
	valueFlags := pipValueFlags
	if tool == "uv pip install" {
		valueFlags = uvPipValueFlags
	}
	operands, flags := packageOperands(args, valueFlags, true, false)
	if hasPackageFlag(flags, "--require-hashes", "-c", "--constraint") {
		return nil
	}
	specs := append(operands, packageFlagValues(flags, "-e", "--editable")...)
	var messages []string
	for _, spec := range specs {
		if message, ok := pythonSpecMessage(tool+" installs", spec, "or install from a requirements file with --require-hashes"); ok {
			messages = append(messages, message)
		}
	}
	return messages
}

func goMessages(verb string, args []string) []string {
	operands, _ := packageOperands(args, goValueFlags, false, verb == "run")
	var messages []string
	for _, spec := range operands {
		if spec == "" || strings.ContainsAny(spec, "$`") || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") {
			continue
		}
		// Without @version the package resolves through the committed go.mod.
		index := strings.LastIndexByte(spec, '@')
		if index < 0 {
			continue
		}
		module, version := spec[:index], spec[index+1:]
		messages = append(messages, unpinnedPackageMessage("go "+verb+" runs", spec, version,
			goImmutableSuffix.MatchString(version), module+"@v<major>.<minor>.<patch>", ""))
	}
	return messages
}

// npmPackageSpec splits an npm package spec into name and version. It reports
// false for dynamic, local, URL and alias specs that this rule does not check.
// Git specs return an empty name and are reported unless they pin a commit.
func npmPackageSpec(spec string) (string, string, bool) {
	switch {
	case spec == "", strings.ContainsAny(spec, "$`"),
		strings.HasPrefix(spec, "."), strings.HasPrefix(spec, "/"), strings.HasPrefix(spec, "~"),
		strings.HasPrefix(spec, "file:"), strings.HasPrefix(spec, "npm:"), strings.HasPrefix(spec, "link:"),
		strings.HasSuffix(spec, ".tgz"), strings.HasSuffix(spec, ".tar.gz"):
		return "", "", false
	case isNpmGitSpec(spec):
		return "", "", !npmGitCommit.MatchString(spec)
	case strings.HasPrefix(spec, "http://"), strings.HasPrefix(spec, "https://"):
		return "", "", false
	case !strings.HasPrefix(spec, "@") && strings.Contains(spec, "/"):
		return "", "", !npmGitCommit.MatchString(spec)
	}
	index := strings.LastIndexByte(spec, '@')
	if index <= 0 {
		return spec, "", true
	}
	return spec[:index], spec[index+1:], true
}

func isNpmGitSpec(spec string) bool {
	return strings.HasPrefix(spec, "git+") ||
		strings.HasPrefix(spec, "git://") ||
		strings.HasPrefix(spec, "git@") ||
		strings.HasPrefix(spec, "github:") ||
		strings.HasPrefix(spec, "gitlab:") ||
		strings.HasPrefix(spec, "bitbucket:") ||
		strings.HasPrefix(spec, "gist:")
}

// pythonSpecMessage reports a requirement specifier without an exact == pin.
// Local paths, archives and URLs are not checked.
func pythonSpecMessage(action, spec, alternative string) (string, bool) {
	if spec == "" || strings.ContainsAny(spec, "$`") {
		return "", false
	}
	requirement, _, _ := strings.Cut(spec, ";")
	requirement = strings.TrimSpace(requirement)
	_, directURL, isDirectReference := strings.Cut(requirement, " @ ")
	if isDirectReference {
		if !strings.HasPrefix(strings.TrimSpace(directURL), "git+") {
			return "", false
		}
		return pythonGitURLMessage(action, strings.TrimSpace(directURL), alternative)
	}
	if strings.Contains(requirement, "://") {
		if !strings.HasPrefix(requirement, "git+") {
			return "", false
		}
		return pythonGitURLMessage(action, requirement, alternative)
	}
	if strings.HasPrefix(requirement, ".") || strings.HasPrefix(requirement, "/") ||
		strings.HasPrefix(requirement, "~") || strings.ContainsAny(requirement, `/\`) ||
		strings.HasSuffix(requirement, ".whl") || strings.HasSuffix(requirement, ".tar.gz") ||
		strings.HasSuffix(requirement, ".zip") {
		return "", false
	}
	name := requirement
	if index := strings.IndexAny(name, "[<>=!~ @"); index >= 0 {
		name = name[:index]
	}
	// pip upgrading itself is installer maintenance, not workflow code.
	if strings.EqualFold(name, "pip") || name == "" {
		return "", false
	}
	version := strings.TrimSpace(requirement[len(name):])
	if index := strings.IndexByte(version, ']'); strings.HasPrefix(version, "[") && index >= 0 {
		version = strings.TrimSpace(version[index+1:])
	}
	exact := slices.ContainsFunc(strings.Split(version, ","), func(part string) bool {
		part = strings.TrimSpace(part)
		return strings.HasPrefix(part, "==") && !strings.Contains(part, "*") && len(strings.TrimLeft(part, "=")) > 0
	})
	return unpinnedPackageMessage(action, spec, version, exact, name+"==<version>", alternative), !exact
}

func pythonGitURLMessage(action, gitURL, alternative string) (string, bool) {
	urlWithoutFragment, _, _ := strings.Cut(gitURL, "#")
	if pythonGitCommit.MatchString(urlWithoutFragment) {
		return "", false
	}
	return unpinnedPackageMessage(action, "a Git URL", "", false, "git+https://host/repo@<commit-sha>", alternative), true
}

func npmPinExample(name string) string {
	if name == "" {
		return "a commit SHA such as github:owner/repo#<commit-sha>"
	}
	return name + "@<version>"
}

// unpinnedPackageMessage formats the finding for spec, or "" when exact.
func unpinnedPackageMessage(action, spec, version string, exact bool, example, alternative string) string {
	if exact {
		return ""
	}
	problem := "without an exact version"
	if version != "" {
		problem = fmt.Sprintf("with mutable version %q", version)
	}
	fix := "pin an exact version such as " + example
	if alternative != "" {
		fix += " " + alternative
	}
	if strings.Contains(spec, "://") {
		spec = "a package URL"
	}
	return fmt.Sprintf("%s %q %s %s; %s", action, spec, problem, unpinnedPackageReason, fix)
}
