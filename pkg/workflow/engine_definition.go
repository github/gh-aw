// This file defines the engine definition layer: declarative metadata types for AI engines,
// a catalog of registered definitions, and a resolved target that combines definition,
// config, and runtime adapter.
//
// # Architecture
//
// The engine definition layer sits on top of the existing EngineRegistry runtime layer:
//
//	EngineDefinition  – declarative metadata for a single engine entry
//	EngineCatalog     – registry of EngineDefinition entries with a Resolve() method
//	ResolvedEngineTarget – result of resolving an engine ID: definition + config + runtime
//
// The existing EngineRegistry and CodingAgentEngine interfaces are unchanged; the catalog
// is an additional layer that maps logical engine IDs to runtime adapters.
//
// # Built-in Engines
//
// NewEngineCatalog registers the built-in engines: claude, codex, copilot, gemini, pi.
// Each EngineDefinition carries the engine's RuntimeID which maps to the corresponding
// CodingAgentEngine registered in the EngineRegistry.
//
// # Resolve()
//
// EngineCatalog.Resolve() performs:
//  1. Exact catalog ID lookup
//  2. Runtime-ID prefix fallback (for backward compat, e.g. "codex-experimental")
//  3. Formatted validation error when engine is unknown
package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/engine"
)

var engineCatalogLog = logger.New("workflow:engine_definition")

type AuthStrategy = engine.AuthStrategy

const (
	AuthStrategyAPIKey           = engine.AuthStrategyAPIKey
	AuthStrategyOAuthClientCreds = engine.AuthStrategyOAuthClientCreds
	AuthStrategyBearer           = engine.AuthStrategyBearer
)

type (
	AuthDefinition               = engine.AuthDefinition
	RequestShape                 = engine.RequestShape
	ProviderSelection            = model.ProviderSelection
	ModelSelection               = engine.ModelSelection
	EngineCapabilitiesDefinition = model.EngineCapabilitiesDefinition
	EnginePluginsDefinition      = model.EnginePluginsDefinition
	EngineManifestDefinition     = model.EngineManifestDefinition
	EngineNetworkDefinition      = model.EngineNetworkDefinition
	EnginePythonRequirement      = model.EnginePythonRequirement
	EngineInstallationDefinition = model.EngineInstallationDefinition
	EngineConfigFileDefinition   = engine.EngineConfigFileDefinition
	EngineExecutionDefinition    = model.EngineExecutionDefinition
	EngineMCPDefinition          = model.EngineMCPDefinition
	EngineBehaviorDefinition     = model.EngineBehaviorDefinition
	EngineDurableDefinition      = model.EngineDurableDefinition
	AuthBinding                  = model.AuthBinding
	EngineDefinition             = model.EngineDefinition
)

// EngineCatalog is a collection of EngineDefinition entries backed by an EngineRegistry
// for runtime adapter resolution.
type EngineCatalog struct {
	offline          bool
	version          string
	definitions      map[string]*EngineDefinition
	declaredRuntimes []*EngineDefinition
	registry         *EngineRegistry
}

// Imports can replace entries in either map, but never edit a registered
// definition or engine. Keep those immutable values and isolate the indexes.
func (c *EngineCatalog) clone() *EngineCatalog {
	catalog := *c
	registry := *c.registry
	registry.engines = maps.Clone(registry.engines)
	catalog.registry = &registry
	catalog.definitions = maps.Clone(c.definitions)
	catalog.declaredRuntimes = slices.Clone(c.declaredRuntimes)
	return &catalog
}

// Only source declarations and a detached selected definition travel with the
// workflow. The rendering host supplies adapters and its own lookup policy.
func (c engineBinding) workflowEngineDefinitions(base *EngineCatalog, selected string) EngineDefinitions {
	defs := EngineDefinitions{ByID: make(map[string]*EngineDefinition), DeclaredRuntimes: c.engineCatalog.declaredRuntimes}
	for id, def := range c.engineCatalog.definitions {
		if def != base.Get(id) {
			defs.ByID[id] = def
		} else if id == selected {
			copy := deepCopyEngineDefinition(*def)
			defs.ByID[id] = &copy
		}
	}
	return defs
}

type unknownEngineError struct {
	message string
}

func (e *unknownEngineError) Error() string {
	return e.message
}

// ResolvedEngineTarget is the result of resolving an engine ID through the catalog.
// It combines the EngineDefinition, the caller-supplied EngineConfig, and the resolved
// CodingAgentEngine runtime adapter.
type ResolvedEngineTarget struct {
	Definition *EngineDefinition
	Config     *EngineConfig     // resolved merged config supplied by the caller
	Runtime    CodingAgentEngine // resolved adapter from the EngineRegistry
}

const (
	knownEngineImportsOwner          = "github"
	knownEngineImportsRepo           = "gh-aw"
	knownEngineImportsPath           = ".github/aw/engines.json"
	knownEngineImportsRef            = "refs/heads/main"
	knownEngineImportsTimeout        = 3 * time.Second
	knownEngineImportsMaxBytes int64 = 1 << 20
)

type knownEngineImportEntry struct {
	ID     string `json:"id"`
	Import string `json:"import"`
}

type knownEngineImportsFile struct {
	Engines []knownEngineImportEntry `json:"engines"`
}

var (
	knownEngineImportsMu     sync.Mutex
	knownEngineImportsLoaded bool
	knownEngineImports       map[string]string

	knownEngineImportsRawBaseURL = "https://raw.githubusercontent.com"
	knownEngineImportsAPIBaseURL = "https://api.github.com"
	knownEngineImportsHTTPClient = func() *http.Client {
		return &http.Client{Timeout: knownEngineImportsTimeout}
	}
	knownEngineImportsDownload = func(ctx context.Context) ([]byte, error) {
		return downloadKnownEngineImports(ctx, knownEngineImportsRawURL())
	}
)

func knownEngineImportsRawURL() string {
	//nolint:manualpathconcat // Raw GitHub download URLs are not filesystem paths.
	return strings.TrimRight(knownEngineImportsRawBaseURL, "/") + "/" + strings.Join([]string{
		knownEngineImportsOwner,
		knownEngineImportsRepo,
		knownEngineImportsRef,
		knownEngineImportsPath,
	}, "/")
}

func downloadKnownEngineImports(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := knownEngineImportsHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			engineCatalogLog.Printf("Known engine import catalog close failed: %v", closeErr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	return io.ReadAll(io.LimitReader(resp.Body, knownEngineImportsMaxBytes))
}

// knownEngineImportFor returns the shared import spec for a known external
// engine. The first call fetches the catalog on demand and may block for up to
// knownEngineImportsTimeout; fetch and parse failures are treated as an empty
// catalog so engine validation remains unchanged.
func knownEngineImportFor(id string) (string, bool) {
	importPath, ok, initialized, download := func() (string, bool, bool, func(context.Context) ([]byte, error)) {
		knownEngineImportsMu.Lock()
		defer knownEngineImportsMu.Unlock()

		if knownEngineImportsLoaded {
			importPath, ok := knownEngineImports[strings.ToLower(id)]
			return importPath, ok, true, nil
		}

		return "", false, false, knownEngineImportsDownload
	}()
	if initialized {
		return importPath, ok
	}

	// Avoid holding the catalog mutex during the network fetch. Concurrent cold
	// callers may each fetch once, but only the first completed result is cached.
	loaded := loadKnownEngineImports(download)

	knownEngineImportsMu.Lock()
	defer knownEngineImportsMu.Unlock()
	if !knownEngineImportsLoaded {
		knownEngineImports = loaded //nolint:packagelevelmutableslicemap // The catalog cache is assigned once while holding knownEngineImportsMu.
		knownEngineImportsLoaded = true
	}

	importPath, ok = knownEngineImports[strings.ToLower(id)]
	return importPath, ok
}

func loadKnownEngineImports(download func(context.Context) ([]byte, error)) map[string]string {
	loaded := map[string]string{}

	ctx, cancel := context.WithTimeout(context.Background(), knownEngineImportsTimeout)
	defer cancel()

	content, err := download(ctx)
	if err != nil {
		engineCatalogLog.Printf("Known engine import catalog unavailable: %v", err)
		return loaded
	}

	var catalog knownEngineImportsFile
	if err := json.Unmarshal(content, &catalog); err != nil {
		engineCatalogLog.Printf("Known engine import catalog invalid: %v", err)
		return loaded
	}

	for _, engine := range catalog.Engines {
		id := strings.ToLower(strings.TrimSpace(engine.ID))
		importPath := strings.TrimSpace(engine.Import)
		if id == "" || importPath == "" { //nolint:tolowerequalfold
			continue
		}
		// Cache only host-independent refs. The compiler tag belongs to the
		// requesting catalog, not the first compiler to download this list.
		if !strings.Contains(importPath, "@") && !strings.HasPrefix(importPath, GitHubOrgRepo+"/") {
			importPath += "@" + knownEngineImportDefaultBranch(ctx, importPath)
		}
		loaded[id] = importPath
	}
	return loaded
}

func knownEngineImportWithCompilerRef(importPath, version string) string {
	if ref := versionToGitRef(version); ref != "" && !strings.Contains(importPath, "@") && strings.HasPrefix(importPath, GitHubOrgRepo+"/") {
		return importPath + "@" + ref
	}
	return importPath
}

func knownEngineImportDefaultBranch(ctx context.Context, importPath string) string {
	const fallback = "main"

	owner, remainder, ok := strings.Cut(importPath, "/")
	if !ok || owner == "" {
		return fallback
	}
	repo, _, ok := strings.Cut(remainder, "/")
	if !ok || repo == "" {
		return fallback
	}

	requestURL, err := url.JoinPath(knownEngineImportsAPIBaseURL, "repos", owner, repo)
	if err != nil {
		return fallback
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return fallback
	}

	resp, err := knownEngineImportsHTTPClient().Do(req)
	if err != nil {
		return fallback
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			engineCatalogLog.Printf("Known engine import repository response close failed: %v", closeErr)
		}
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fallback
	}

	var repository struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, knownEngineImportsMaxBytes)).Decode(&repository); err != nil { //nolint:jsondecoderunknownfields // Only default_branch is relevant from the GitHub repository response.
		return fallback
	}
	if branch := strings.TrimSpace(repository.DefaultBranch); branch != "" {
		return branch
	}
	return fallback
}

// NewEngineCatalog creates an EngineCatalog that wraps the given EngineRegistry and
// pre-registers the built-in engine definitions (claude, codex, copilot, gemini, pi)
// loaded from the embedded Markdown files in data/engines/*.md.
func NewEngineCatalog(registry *EngineRegistry) *EngineCatalog {
	catalog := &EngineCatalog{
		version:     GetVersion(),
		definitions: make(map[string]*EngineDefinition),
		registry:    registry,
	}

	for _, def := range loadBuiltinEngineDefinitions() {
		catalog.Register(def)
	}

	engineCatalogLog.Printf("Engine catalog initialized with %d built-in definitions", len(catalog.definitions))
	return catalog
}

// Register adds or replaces an EngineDefinition in the catalog.
func (c *EngineCatalog) Register(def *EngineDefinition) {
	c.definitions[def.ID] = def
}

// Get returns the EngineDefinition for the given ID, or nil if not found.
func (c *EngineCatalog) Get(id string) *EngineDefinition {
	return c.definitions[id]
}

// IDs returns a sorted list of all engine IDs in the catalog.
func (c *EngineCatalog) IDs() []string {
	ids := sliceutil.SortedKeys(c.definitions)
	return ids
}

// All returns all engine definitions in sorted ID order.
func (c *EngineCatalog) All() []*EngineDefinition {
	ids := c.IDs()
	defs := make([]*EngineDefinition, 0, len(ids))
	for _, id := range ids {
		defs = append(defs, c.definitions[id])
	}
	return defs
}

// Resolve returns a ResolvedEngineTarget for the given engine ID and config.
// Resolution order:
//  1. Exact match in the catalog by ID
//  2. Prefix match in the underlying EngineRegistry (backward compat, e.g. "codex-experimental")
//  3. Returns a formatted validation error when no match is found
func (c *EngineCatalog) Resolve(id string, config *EngineConfig) (*ResolvedEngineTarget, error) {
	engineCatalogLog.Printf("Resolving engine: %s", id)

	// Exact catalog lookup
	if def, ok := c.definitions[id]; ok {
		engineCatalogLog.Printf("Exact catalog match found for engine: %s (runtimeID=%s)", id, def.RuntimeID)
		runtime, err := c.registry.GetEngine(def.RuntimeID)
		if err != nil {
			return nil, fmt.Errorf("engine %q definition references unknown runtime %q: %w", id, def.RuntimeID, err)
		}
		return &ResolvedEngineTarget{Definition: def, Config: config, Runtime: runtime}, nil
	}

	// Fall back to runtime-ID prefix lookup for backward compat (e.g. "codex-experimental").
	runtime, err := c.registry.GetEngineByPrefix(id)
	if err == nil {
		engineCatalogLog.Printf("Engine %q resolved via runtime-ID prefix fallback to %q", id, runtime.GetID())
		def := &EngineDefinition{
			ID:          id,
			DisplayName: runtime.GetDisplayName(),
			Description: runtime.GetDescription(),
			RuntimeID:   runtime.GetID(),
		}
		return &ResolvedEngineTarget{Definition: def, Config: config, Runtime: runtime}, nil
	}

	// Engine not found — produce a helpful validation error matching the existing format
	engineCatalogLog.Printf("Engine not found: %s", id)
	validEngines := c.registry.GetSupportedEngines()
	suggestions := parser.FindClosestMatches(id, validEngines, 1)
	enginesStr := strings.Join(validEngines, ", ")

	errMsg := fmt.Sprintf("unknown engine %q. Valid engines are: %s.\n\nExample:\nengine: copilot\n\nSee: %s",
		id,
		enginesStr,
		constants.DocsEnginesURL)

	if len(suggestions) > 0 {
		errMsg = fmt.Sprintf("unknown engine %q; did you mean %q? Valid engines are: %s.\n\nExample:\nengine: %s\n\nSee: %s",
			id,
			suggestions[0],
			enginesStr,
			suggestions[0],
			constants.DocsEnginesURL)
	}

	if !c.offline {
		if importPath, ok := knownEngineImportFor(id); ok {
			importPath = knownEngineImportWithCompilerRef(importPath, c.version)
			errMsg += fmt.Sprintf("\n\nTip: %q is a known engine with a shared definition file. Import it before using this engine:\n\nimports:\n  - %s",
				id, importPath)
		}
	}

	return nil, &unknownEngineError{message: errMsg}
}
