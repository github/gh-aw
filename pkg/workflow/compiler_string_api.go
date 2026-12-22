package workflow

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
)

var compilerStringAPILog = logger.New("workflow:compiler_string_api")

// CompileToYAML compiles workflow data and returns the YAML as a string
// without writing to disk. This is useful for Wasm builds and programmatic usage.
func (c *Compiler) CompileToYAML(workflowData *WorkflowData, markdownPath string) (string, error) {
	compilerStringAPILog.Printf("CompileToYAML: markdownPath=%s", markdownPath)
	startTime := time.Now()
	defer func() {
		workflowLog.Printf("CompileToYAML completed in %v", time.Since(startTime))
	}()

	workflowData = workflowForCompile(workflowData)
	build, err := c.beginCompilation(workflowData, c.inputsFor(markdownPath))
	if err != nil {
		return "", err
	}
	defer c.finishOperation(&build.settings)
	return build.compileToYAML(workflowData)
}

func (c *compilation) compileToYAML(workflowData *WorkflowData) (string, error) {
	markdownPath, engines := c.settings.markdownPath, c.engines
	if workflowData.EngineDefinitions.ByID == nil {
		workflowData.EngineDefinitions.ByID = engines.engineCatalog.definitions
	}

	c.settings.skipHeader = true

	lockFile := stringutil.MarkdownToLockFile(markdownPath)

	if err := c.validateWorkflowData(engines, workflowData, markdownPath); err != nil {
		return "", err
	}

	if err := c.populateWorkflowHashes(workflowData, markdownPath); err != nil {
		return "", formatCompilerError(markdownPath, "error", fmt.Sprintf("failed to generate YAML: %v", err), err)
	}

	var output memoryWorkflowOutput
	yamlContent, _, _, err := c.generateAndValidateYAML(workflowData, jobInputs{engineBinding: engines, markdownPath: markdownPath}, lockFile, &output)
	if err != nil {
		return "", err
	}
	c.settings.reportAutoModelRouting(workflowData.ModelPolicy.AutoRouting, markdownPath)

	if _, err := output.writeLock(lockFile, yamlContent, markdownPath); err != nil {
		return "", err
	}
	return output.yaml, nil
}

// ParseWorkflowString parses workflow markdown content from a string rather than a file.
// This is the primary entry point for Wasm/browser usage where filesystem access is unavailable.
// The virtualPath is used for error messages and lock file naming (e.g., "workflow.md").
func (c *Compiler) ParseWorkflowString(content string, virtualPath string) (*WorkflowData, error) {
	workflowLog.Printf("ParseWorkflowString: parsing %d bytes with virtual path %s", len(content), virtualPath)

	cleanPath := filepath.Clean(virtualPath)
	resolver := c.workflowResolver(c.inputsFor(cleanPath))
	defer c.acceptResolution(resolver)
	resolver.stringInput = true
	parseResult, err := resolver.parseStringFrontmatter(content, cleanPath)
	if err != nil {
		return nil, err
	}
	ctx := newWorkflowBuildContext(parseResult)
	if err := resolver.setupWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
	resolver.actionCache, resolver.actionResolver = c.ensureSharedActionCacheAndResolver()
	if err := resolver.validateStringWorkflowData(ctx.workflowData, cleanPath); err != nil {
		return nil, err
	}
	if err := resolver.populateWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
	if err := resolver.applyDefaults(ctx.workflowData, cleanPath); err != nil {
		return nil, err
	}
	return ctx.workflowData, nil
}

func (c *resolver) parseStringFrontmatter(content, cleanPath string) (*frontmatterParseResult, error) {
	// Parse frontmatter directly from content string
	document, err := aw.Parse(content, parser.WithFrontmatterImports(filepath.Dir(cleanPath), c.getSharedImportCache()))
	if err != nil {
		return nil, c.createFrontmatterError(cleanPath, content, err, 2)
	}
	result := document.FrontmatterResult()

	if !hasMeaningfulFrontmatter(result) {
		return nil, errors.New("no frontmatter found")
	}

	compilerStringAPILog.Printf("ParseWorkflowString: extracted frontmatter with %d fields", len(result.Frontmatter))

	// Preprocess schedule fields
	schedules, err := c.preprocessScheduleFields(result.Frontmatter, cleanPath, content)
	if err != nil {
		return nil, err
	}
	// Normalize connector syntax on the cloned frontmatter before the native
	// schema sees it, without modifying the authored source.
	if err := c.normalizeWorkflowConnectors(result, cleanPath, content, isMainWorkflowFrontmatter(result.Frontmatter)); err != nil {
		return nil, err
	}

	frontmatterForValidation := c.copyFrontmatterWithoutInternalMarkers(result.Frontmatter)

	// Check if "on" field is missing or contains only import-safe shared fields.
	if !isMainWorkflowFrontmatter(frontmatterForValidation) {
		if redirectTarget := decodeFrontmatterRedirect(frontmatterForValidation); redirectTarget != "" {
			compilerStringAPILog.Printf("ParseWorkflowString: redirect-only workflow detected: redirect=%s", redirectTarget)
			return nil, &RedirectOnlyWorkflowError{Path: cleanPath, Target: redirectTarget}
		}
		compilerStringAPILog.Printf("ParseWorkflowString: no runnable 'on' trigger, treating as shared workflow: %s", cleanPath)
		return nil, &SharedWorkflowError{Path: cleanPath}
	}

	if err := c.validateEngineBeforeSchema(cleanPath, []byte(content), result, frontmatterForValidation); err != nil {
		compilerStringAPILog.Printf("ParseWorkflowString: string engine pre-validation failed for %s", cleanPath)
		return nil, err
	}

	// Validate frontmatter against schema
	if err := parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatterForValidation, cleanPath); err != nil {
		compilerStringAPILog.Printf("ParseWorkflowString: schema validation failed for %s", cleanPath)
		return nil, err
	}
	skillsCfg, err := decodeSection(frontmatterForValidation, skills.FieldName, skills.Decode)
	if err != nil {
		compilerStringAPILog.Printf("ParseWorkflowString: skills validation failed for %s: %v", cleanPath, err)
		return nil, err
	}

	compilerStringAPILog.Printf("ParseWorkflowString: frontmatter validated, frontmatter_fields=%d", len(frontmatterForValidation))

	// Build parse result to reuse the rest of the orchestrator pipeline
	parsed := createFrontmatterParseResult(cleanPath, []byte(content), result, frontmatterForValidation)
	document.Location.Virtual = true
	parsed.document = document
	parsed.skills = skillsCfg
	parsed.schedules = schedules
	return parsed, nil
}

func isMainWorkflowFrontmatter(frontmatter map[string]any) bool {
	if parser.HasConnectorTriggers(frontmatter) {
		return true
	}
	onValue, hasOnField := frontmatter["on"]
	return hasOnField && !parser.IsImportSafeSharedWorkflowOn(onValue)
}

func (c *resolver) validateStringWorkflowData(workflowData *WorkflowData, cleanPath string) error {
	if err := c.validateLSPSupport(workflowData); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}

	// Validate bash tool configuration
	if err := validateBashToolConfig(workflowData.Tools, workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}

	// Validate that cli-proxy is not enabled while shell execution is refused
	if err := validateCLIProxyBashCompatibility(workflowData.Tools, workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}

	// Validate optional engine.mcp.session-timeout configuration.
	if err := c.validateEngineMCPSessionTimeout(workflowData); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}

	// Validate optional engine.mcp.tool-timeout configuration.
	if err := c.validateEngineMCPToolTimeout(workflowData); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}

	// Validate GitHub tool configuration
	if err := validateGitHubToolConfig(workflowData.Tools, workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}

	// Validate GitHub tool read-only configuration
	if err := validateGitHubReadOnly(workflowData.Tools, workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}

	// Validate GitHub guard policy configuration
	if err := validateGitHubGuardPolicy(workflowData.Tools, workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}
	emitGitHubLockdownGuardPolicyWarning(c, workflowData.Tools, cleanPath)
	emitMinIntegrityNoneBashWarning(c, workflowData.Tools, cleanPath)

	// Validate integrity-reactions feature configuration
	if err := validateIntegrityReactions(workflowData.Tools, workflowData.DisplayName, workflowData, workflowData.Sandbox.MCP); err != nil {
		return fmt.Errorf("%s: %w", cleanPath, err)
	}
	return nil
}
