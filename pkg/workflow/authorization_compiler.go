package workflow

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
)

var authorizationCompilerLog = logger.New("workflow:authorization_compiler")

// NewAuthorizationVerificationCompiler compiles candidate data without emitting
// files, fetching dependencies, or consulting candidate-owned resolution caches.
// The caller must provide an isolated snapshot and deny network/process execution
// outside the trusted compiler. Only local imports and embedded action pins resolve.
func NewAuthorizationVerificationCompiler(root string) *Compiler {
	authorizationCompilerLog.Printf("Creating authorization verification compiler: root=%s", root)
	c := NewFileCompiler(CompilerOptions{NoEmit: true, ReadOnly: true, Quiet: true, Approve: true, RefreshStopTime: true})
	c.gitRoot = root
	c.verifyAuthorization = true
	c.engineCatalog.offline = true
	c.importCache = parser.NewImportCache(root)
	c.importCache.SetLocalOnlyRoot(root)
	c.actionCache = actioncache.NewActionCache(root)
	c.actionResolver = actioncache.NewOfflineActionResolver(c.actionCache)
	return c
}

// CompileAuthorizationSnapshot uses the ordinary parse/compile pipeline and
// captures the complete generated lock and resolved local dependency paths
// without writing them to disk or mutating workflowData.
func (c *Compiler) CompileAuthorizationSnapshot(path string) (*WorkflowData, string, []string, error) {
	authorizationCompilerLog.Printf("Compiling authorization snapshot: path=%s", path)
	if !c.verifyAuthorization || !c.noEmit || !c.readOnly {
		authorizationCompilerLog.Printf("Rejecting snapshot compilation: verify_authorization=%t, no_emit=%t, read_only=%t", c.verifyAuthorization, c.noEmit, c.readOnly)
		return nil, "", nil, errors.New("authorization snapshot compilation requires the read-only verification compiler")
	}
	relative, err := filepath.Rel(c.gitRoot, path)
	if err != nil || !filepath.IsLocal(relative) {
		authorizationCompilerLog.Printf("Rejecting snapshot source outside candidate root: path=%s, root=%s", path, c.gitRoot)
		return nil, "", nil, errors.New("authorization source must be contained in the candidate snapshot")
	}
	file := c.inputsFor(c.split, path)
	file.identifier = filepath.ToSlash(relative)
	c.importCache.SetLocalOnlyRoot(c.gitRoot)
	data, err := c.parseFile(file)
	if err != nil {
		return nil, "", nil, err
	}
	if err := validateAuthorizationActionMetadata(data); err != nil {
		return nil, "", nil, err
	}
	if data.Triggers.RunGating.AuthoredRelativeStopAfter {
		return nil, "", nil, errors.New("protected verification requires an absolute or expression stop-after value")
	}
	var output memoryWorkflowOutput
	result, err := c.compileWorkflowData(data, file, &output)
	if err != nil {
		return nil, "", nil, err
	}
	if result != nil && len(result.ActionResolutionFailures) > 0 {
		authorizationCompilerLog.Printf("Rejecting snapshot: unpinned action references=%d", len(result.ActionResolutionFailures))
		return nil, "", nil, errors.New("protected verification requires all action references to be pinned")
	}
	for _, ref := range data.Skills.References {
		parsed := skills.ParseSpec(ref.Skill)
		if parsed.IsRemote && !parsed.IsFullSHA {
			return nil, "", nil, fmt.Errorf("protected verification requires a full commit SHA for remote skill %q", ref.Skill)
		}
	}
	dependencies := c.importCache.ResolvedLocalFiles()
	authorizationCompilerLog.Printf("Authorization snapshot compiled: path=%s, lock_bytes=%d, dependency_files=%d", path, len(output.yaml), len(dependencies))
	return data, output.yaml, dependencies, nil
}

// Reject missing metadata before job building can consult caches or fetch action.yml.
func validateAuthorizationActionMetadata(data *WorkflowData) error {
	if data.SafeOutputs == nil {
		return nil
	}
	for name, config := range data.SafeOutputs.Actions {
		ref, err := parseActionUsesField(config.Uses)
		if err != nil {
			return fmt.Errorf("protected verification requires a valid safe-output action reference: %w", err)
		}
		if !ref.IsLocal && config.Inputs == nil {
			authorizationCompilerLog.Printf("Rejecting remote safe-output action without inline inputs: name=%q", name)
			return fmt.Errorf("protected verification requires inline inputs for remote safe-output action %q; remote metadata fetching is disabled", name)
		}
	}
	return nil
}
