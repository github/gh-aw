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
	uvExactVersion    = regexp.MustCompile(`^v?\d[0-9A-Za-z.+!-]*$`)
	gitCommitSuffix   = regexp.MustCompile(`[#@][0-9a-fA-F]{40}$`)
	pipCommand        = regexp.MustCompile(`^pip(3(\.\d+)?)?$`)
	pythonCommand     = regexp.MustCompile(`^python(3(\.\d+)?)?$`)
)

// packageCommand is one simple command with literal arguments. Empty strings
// mark arguments whose value is only known at run time.
type packageCommand struct {
	args []string
	line int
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
	checkScripts := func(scripts map[string][]packageCommand, source ASTTargets) {
		installs := false
		for _, commands := range scripts {
			installs = installs || slices.ContainsFunc(commands, func(command packageCommand) bool {
				return projectInstallCommand(command.args)
			})
		}
		for _, path := range slices.Sorted(maps.Keys(scripts)) {
			for _, command := range scripts[path] {
				report(unpinnedPackageMessages(command.args, installs), path, command.line, source)
			}
		}
	}
	for _, block := range blocks {
		scripts := make(map[string][]packageCommand)
		for _, step := range block.Steps {
			if err := ctx.Err(); err != nil {
				return diagnostics, errors.Join(append(failures, err)...)
			}
			script, ok := step.Fields["run"].(string)
			if !ok {
				continue
			}
			shell, known := policyRunShell(shellInput, block, step)
			if !known || !posixRunShell(shell) {
				continue
			}
			commands, err := packageCommands(ctx, script, step.Path+".run")
			failures = append(failures, err)
			scripts[step.Path+".run"] = commands
		}
		// Unversioned npx can run a binary from a lockfile install in the same job.
		checkScripts(scripts, source)
	}

	if input.Document == nil {
		return diagnostics, errors.Join(failures...)
	}
	resolved := input.ResolvedMCPScripts
	if resolved == nil {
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
		checkScripts(map[string][]packageCommand{path: commands}, AWAST)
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
	runner := document.Frontmatter["runs-on-slim"]
	if runner == nil {
		runner = "ubuntu-latest"
	}
	block := aw.ExecutionBlock{Path: "on", Fields: map[string]any{"runs-on": runner}}
	for index, raw := range steps {
		if fields, ok := raw.(map[string]any); ok {
			block.Steps = append(block.Steps, aw.ExecutionStep{Path: fmt.Sprintf("on.steps[%d]", index), Section: "steps", Fields: fields})
		}
	}
	return block, true
}

// mcpServerCommand returns the literal command line of a stdio MCP server.
func mcpServerCommand(server map[string]any, serverPath string) ([]string, string, bool) {
	command, ok := server["command"].(string)
	if !ok || command == "" {
		return nil, "", false
	}
	raw, hasArgs := server["args"]
	if !hasArgs {
		return mcpLiteralArgs(strings.Fields(command)), serverPath + ".command", true
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, "", false
	}
	args := []string{command}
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
		if strings.Contains(arg, "${") || strings.Contains(arg, "$(") {
			args[index] = ""
		}
	}
	return args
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
			if !slices.ContainsFunc(masked, func(span [2]uint) bool {
				return word.Pos().Offset() < span[1] && span[0] < word.End().Offset()
			}) {
				args[index] = policyShellLiteral(word)
			}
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
func packageOperands(args []string, valueFlags map[string]bool, attachedShort, stopAtFirst bool) ([]string, map[string][]string) {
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
		case valueFlags[arg]:
			value := ""
			if index+1 < len(args) {
				index++
				value = args[index]
			}
			flags[arg] = append(flags[arg], value)
		case strings.Contains(arg, "="):
			name, value, _ := strings.Cut(arg, "=")
			flags[name] = append(flags[name], value)
		case attachedShort && arg[1] != '-' && valueFlags[arg[:2]]:
			flags[arg[:2]] = append(flags[arg[:2]], arg[2:])
		default:
			flags[arg] = append(flags[arg], "")
		}
	}
	return operands, flags
}

func packageFlagSet(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

func hasPackageFlag(flags map[string][]string, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return flags[name] != nil })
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
)

// projectInstallCommand reports lockfile-driven dependency installs such as
// npm ci, bare npm install, yarn install, pnpm install and bun install.
func projectInstallCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch path.Base(args[0]) {
	case "npm":
		if len(args) > 1 && args[1] == "ci" {
			return true
		}
		if len(args) > 1 && npmInstallVerb(args[1]) {
			operands, flags := packageOperands(args[2:], npmInstallValueFlags, false, false)
			return len(operands) == 0 && !hasPackageFlag(flags, "-g", "--global")
		}
	case "yarn":
		return len(args) == 1 || args[1] == "install" || strings.HasPrefix(args[1], "-")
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
		return npxMessages("npm exec", rest[1:], projectInstall)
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
	if hasPackageFlag(flags, "--no", "--no-install", "--offline") {
		return nil
	}
	specs := packageFlagValues(flags, "-p", "--package")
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
		if !check || version == "" && projectInstall && !explicit {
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
	if hasPackageFlag(flags, "-c", "--constraints", "--with-requirements") {
		return nil
	}
	var messages []string
	for _, spec := range specs {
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
	operands, flags := packageOperands(args, pipValueFlags, true, false)
	if hasPackageFlag(flags, "--require-hashes", "-c", "--constraint", "--no-index") {
		return nil
	}
	var messages []string
	for _, spec := range operands {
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
		if spec == "" || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") {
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
		strings.HasPrefix(spec, "http://"), strings.HasPrefix(spec, "https://"),
		strings.HasSuffix(spec, ".tgz"), strings.HasSuffix(spec, ".tar.gz"):
		return "", "", false
	case strings.HasPrefix(spec, "git"), strings.HasPrefix(spec, "bitbucket:"),
		!strings.HasPrefix(spec, "@") && strings.Contains(spec, "/"):
		return "", "", !gitCommitSuffix.MatchString(spec)
	}
	index := strings.LastIndexByte(spec, '@')
	if index <= 0 {
		return spec, "", true
	}
	return spec[:index], spec[index+1:], true
}

// pythonSpecMessage reports a requirement specifier without an exact == pin.
// Local paths, archives and URLs are not checked.
func pythonSpecMessage(action, spec, alternative string) (string, bool) {
	if spec == "" || strings.ContainsAny(spec, "$`") || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") ||
		strings.HasPrefix(spec, "~") || strings.HasSuffix(spec, ".whl") || strings.HasSuffix(spec, ".tar.gz") ||
		strings.HasSuffix(spec, ".zip") {
		return "", false
	}
	if strings.Contains(spec, "://") {
		if !strings.HasPrefix(spec, "git+") || gitCommitSuffix.MatchString(strings.SplitN(spec, "#", 2)[0]) {
			return "", false
		}
		return unpinnedPackageMessage(action, spec, "", false, "git+https://host/repo@<commit-sha>", ""), true
	}
	requirement, _, _ := strings.Cut(spec, ";")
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
	return fmt.Sprintf("%s %q %s %s; %s", action, spec, problem, unpinnedPackageReason, fix)
}
