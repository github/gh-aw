package memory

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var (
	repoLog           = logger.New("workflow:repo_memory")
	repoValidationLog = logger.New("workflow:repo_memory_validation")
)

const (
	// DefaultRepoMaxFileSize is the default maximum file size in bytes (100KB).
	DefaultRepoMaxFileSize = 102400
	// DefaultRepoMaxPatchSize is the default maximum total patch size in bytes (10KB).
	DefaultRepoMaxPatchSize = 10240
	// MaxRepoPatchSize is the maximum allowed value for max-patch-size (1MB).
	MaxRepoPatchSize = 1048576

	maxRepoLedgerShards      = 1024
	defaultRepoLedgerSegment = DefaultRepoMaxFileSize / 1024
	defaultRepoLedgerRecord  = 32
	defaultRepoLedgerCompact = 32
	maxRepoLedgerSegmentKB   = 10 * 1024
	maxRepoLedgerRecordKB    = 32
	maxRepoLedgerPatchKB     = MaxRepoPatchSize / 1024
)

var (
	branchPrefixValidPattern    = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	repoTargetPattern           = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)
	repoTargetPartPattern       = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
	repoLedgerSchemaPathPattern = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)
	repoLedgerIDPattern         = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	repoBranchNamePattern       = regexp.MustCompile(`^[a-zA-Z0-9_-]+/.+`)
)

// RepoConfig holds configuration for tools.repo-memory.
type RepoConfig struct {
	BranchPrefix string      `yaml:"branch-prefix,omitempty"`
	Memories     []RepoEntry `yaml:"memories,omitempty"`

	fromArray bool
}

// RepoEntry represents a single repo-memory configuration.
type RepoEntry struct {
	ID                string            `yaml:"id"`
	TargetRepo        string            `yaml:"target-repo,omitempty"`
	GitHubApp         *githubapp.Config `yaml:"github-app,omitempty"`
	GitHubAppRead     *githubapp.Config `yaml:"github-app-read,omitempty"`
	GitHubAppWrite    *githubapp.Config `yaml:"github-app-write,omitempty"`
	BranchName        string            `yaml:"branch-name,omitempty"`
	FileGlob          []string          `yaml:"file-glob,omitempty"`
	MaxFileSize       int               `yaml:"max-file-size,omitempty"`
	MaxFileCount      int               `yaml:"max-file-count,omitempty"`
	MaxPatchSize      int               `yaml:"max-patch-size,omitempty"`
	Description       string            `yaml:"description,omitempty"`
	CreateOrphan      bool              `yaml:"create-orphan,omitempty"`
	AllowedExtensions []string          `yaml:"allowed-extensions,omitempty"`
	Wiki              bool              `yaml:"wiki,omitempty"`
	FormatJSON        bool              `yaml:"format-json,omitempty"`
	Validation        *ValidationConfig `yaml:"validation,omitempty"`
	Ledger            *RepoLedgerConfig `yaml:"ledger,omitempty"`

	explicitID         bool
	explicitBranchName bool
}

// RepoLedgerConfig enables the legacy repo-memory ledger projection.
type RepoLedgerConfig struct {
	Schema       string                      `yaml:"schema,omitempty"`
	MaxShards    int                         `yaml:"max-shards,omitempty"`
	MaxSegmentKB int                         `yaml:"max-segment-kb,omitempty"`
	MaxRecordKB  int                         `yaml:"max-record-kb,omitempty"`
	MaxPatchKB   int                         `yaml:"max-patch-kb,omitempty"`
	Compaction   *RepoLedgerCompactionConfig `yaml:"compaction,omitempty"`
}

// RepoLedgerCompactionConfig bounds deterministic repo-memory ledger compaction.
type RepoLedgerCompactionConfig struct {
	MinSegments int `yaml:"min-segments,omitempty" json:"minSegments"`
	MaxSegments int `yaml:"max-segments,omitempty" json:"maxSegments"`
}

// LedgerEntry returns a copy of the first repo-memory entry that declares a
// legacy ledger projection, or nil if none does.
func (c *RepoConfig) LedgerEntry() *RepoEntry {
	if c == nil {
		return nil
	}
	for _, entry := range c.Memories {
		if entry.Ledger != nil {
			cp := entry
			return &cp
		}
	}
	return nil
}

// GitHubAppForRead returns the GitHub App used for reading this repo memory.
func (e RepoEntry) GitHubAppForRead() *githubapp.Config {
	if e.GitHubAppRead != nil {
		return e.GitHubAppRead
	}
	return e.GitHubApp
}

// GitHubAppForWrite returns the GitHub App used for writing this repo memory.
func (e RepoEntry) GitHubAppForWrite() *githubapp.Config {
	if e.GitHubAppWrite != nil {
		return e.GitHubAppWrite
	}
	return e.GitHubApp
}

// DefaultBranchName returns the default branch name for a memory ID and prefix.
func DefaultBranchName(memoryID, branchPrefix string) string {
	if branchPrefix == "" {
		branchPrefix = "memory"
	}
	return fmt.Sprintf("%s/%s", branchPrefix, memoryID)
}

// ContainsLegacyRepoMemoryLedger reports whether a raw tools.repo-memory object
// declares the retired top-level `ledger` key.
func ContainsLegacyRepoMemoryLedger(value any) bool {
	config, ok := value.(map[string]any)
	if !ok {
		return false
	}
	_, found := config["ledger"]
	return found
}

// DecodeRepo decodes and resolves a single raw tools.repo-memory value using
// workflowID for default branch naming. Unlike Decode(Section), it does not
// reject the legacy object-form `ledger` key so legacy repo-memory ledger unit
// tests can continue exercising the projection parser.
func DecodeRepo(raw any, workflowID string) (*RepoConfig, error) {
	decoded, err := decodeRepo(raw)
	if err != nil {
		return nil, err
	}
	if decoded == nil {
		return nil, nil
	}
	return resolveRepo(decoded, workflowID)
}

func defaultRepoBranchID(workflowID string) string {
	if workflowID != "" {
		return workflowID
	}
	return "default"
}

func newDefaultRepoEntry() RepoEntry {
	return RepoEntry{
		ID:                "default",
		MaxFileSize:       DefaultRepoMaxFileSize,
		MaxFileCount:      100,
		MaxPatchSize:      DefaultRepoMaxPatchSize,
		CreateOrphan:      true,
		AllowedExtensions: constants.DefaultAllowedMemoryExtensions,
	}
}

func decodeRepo(raw any) (*RepoConfig, error) {
	repoLog.Print("Extracting repo-memory configuration")
	config := &RepoConfig{
		BranchPrefix: "memory",
	}
	if raw == nil {
		repoLog.Print("Using default repo-memory configuration (nil value)")
		config.Memories = []RepoEntry{newDefaultRepoEntry()}
		return config, nil
	}
	if boolValue, ok := raw.(bool); ok {
		if boolValue {
			repoLog.Print("Using default repo-memory configuration (boolean true)")
			config.Memories = []RepoEntry{newDefaultRepoEntry()}
		} else {
			repoLog.Print("Repo-memory disabled (boolean false)")
		}
		return config, nil
	}
	if memoryArray, ok := raw.([]any); ok {
		config.fromArray = true
		memories, err := parseRepoArray(memoryArray, config)
		if err != nil {
			return nil, err
		}
		ledgerEnabled := false
		for _, entry := range memories {
			ledgerEnabled = ledgerEnabled || entry.Ledger != nil
		}
		if ledgerEnabled && len(memories) != 1 {
			return nil, errors.New("tools.repo-memory.ledger requires exactly one repo-memory entry")
		}
		config.Memories = memories
		return config, nil
	}
	if configMap, ok := raw.(map[string]any); ok {
		if err := applyRepoBranchPrefix(configMap, config); err != nil {
			return nil, err
		}
		entry, err := parseRepoEntry(configMap)
		if err != nil {
			return nil, err
		}
		config.Memories = []RepoEntry{entry}
		return config, nil
	}
	return nil, nil
}

func resolveRepo(decoded *RepoConfig, workflowID string) (*RepoConfig, error) {
	if decoded == nil {
		return nil, nil
	}
	resolved := &RepoConfig{
		BranchPrefix: decoded.BranchPrefix,
		fromArray:    decoded.fromArray,
	}
	if len(decoded.Memories) == 0 {
		return resolved, nil
	}

	resolved.Memories = make([]RepoEntry, len(decoded.Memories))
	for index, entry := range decoded.Memories {
		if entry.BranchName == "" {
			branchID := entry.ID
			if !entry.explicitID {
				branchID = defaultRepoBranchID(workflowID)
			}
			entry.BranchName = DefaultBranchName(branchID, resolved.BranchPrefix)
		}
		if entry.Wiki {
			if !entry.explicitBranchName {
				entry.BranchName = "master"
			}
			entry.CreateOrphan = false
		}
		if err := validateRepoBranchName(entry); err != nil {
			if resolved.fromArray {
				var ve *ValidationError
				if errors.As(err, &ve) && ve.Field == "tools.repo-memory.branch-name" {
					ve.Field = fmt.Sprintf("tools.repo-memory[%d].branch-name", index)
				}
			}
			return nil, err
		}
		resolved.Memories[index] = entry
	}
	if err := validateRepoBranchesNotReserved(resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

func parseRepoArray(memoryArray []any, config *RepoConfig) ([]RepoEntry, error) {
	repoLog.Printf("Processing memory array with %d entries", len(memoryArray))
	if len(memoryArray) > 0 {
		if firstItem, ok := memoryArray[0].(map[string]any); ok {
			if err := applyRepoBranchPrefix(firstItem, config); err != nil {
				return nil, err
			}
		}
	}
	memories := make([]RepoEntry, 0, len(memoryArray))
	for _, item := range memoryArray {
		memoryMap, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry, err := parseRepoEntry(memoryMap)
		if err != nil {
			return nil, err
		}
		memories = append(memories, entry)
	}
	if err := validateNoDuplicateRepoIDs(memories); err != nil {
		return nil, err
	}
	return memories, nil
}

func applyRepoBranchPrefix(configMap map[string]any, config *RepoConfig) error {
	branchPrefix, exists := configMap["branch-prefix"]
	if !exists {
		return nil
	}
	prefixStr, ok := branchPrefix.(string)
	if !ok {
		return nil
	}
	if err := ValidateBranchPrefix(prefixStr); err != nil {
		return err
	}
	config.BranchPrefix = prefixStr
	repoLog.Printf("Using custom branch-prefix: %s", prefixStr)
	return nil
}

func parseRepoEntry(memoryMap map[string]any) (RepoEntry, error) {
	entry := newDefaultRepoEntry()
	applyRepoIdentityFields(&entry, memoryMap)
	if err := validateRepoAppConfig(entry); err != nil {
		return entry, err
	}
	if err := validateRepoAppTarget(entry); err != nil {
		return entry, err
	}
	if entry.ID == "" {
		entry.ID = "default"
	}
	if err := applyRepoFileFields(&entry, memoryMap); err != nil {
		return RepoEntry{}, err
	}
	if err := applyRepoLimits(&entry, memoryMap); err != nil {
		return RepoEntry{}, err
	}
	if err := applyRepoOptionalFields(&entry, memoryMap); err != nil {
		return RepoEntry{}, err
	}
	if ledger, exists := memoryMap["ledger"]; exists {
		cfg, err := parseRepoLedgerConfig(ledger)
		if err != nil {
			return RepoEntry{}, err
		}
		if !repoLedgerIDPattern.MatchString(entry.ID) {
			return RepoEntry{}, errors.New("tools.repo-memory.ledger requires a memory id with only letters, numbers, hyphens or underscores")
		}
		hasJSONL := false
		for _, ext := range entry.AllowedExtensions {
			hasJSONL = hasJSONL || strings.EqualFold(ext, ".jsonl")
		}
		if len(entry.AllowedExtensions) > 0 && !hasJSONL {
			return RepoEntry{}, errors.New("tools.repo-memory.ledger requires .jsonl in allowed-extensions to persist ledger records")
		}
		if len(entry.FileGlob) > 0 && !slices.Contains(entry.FileGlob, "ledger/shards/*.jsonl") {
			entry.FileGlob = append(entry.FileGlob, "ledger/shards/*.jsonl")
		}
		entry.Ledger = cfg
	}
	if err := ValidateSchemaTargets(entry.Validation, entry.AllowedExtensions, entry.FileGlob, "tools.repo-memory.validation"); err != nil {
		return RepoEntry{}, err
	}
	return entry, nil
}

func applyRepoIdentityFields(entry *RepoEntry, memoryMap map[string]any) {
	if id, ok := memoryMap["id"].(string); ok {
		entry.ID = id
		entry.explicitID = true
	}
	if targetRepo, ok := memoryMap["target-repo"].(string); ok {
		entry.TargetRepo = targetRepo
	}
	if app, ok := memoryMap["github-app"].(map[string]any); ok {
		entry.GitHubApp = githubapp.Parse(app)
	}
	if app, ok := memoryMap["github-app-read"].(map[string]any); ok {
		entry.GitHubAppRead = githubapp.Parse(app)
	}
	if app, ok := memoryMap["github-app-write"].(map[string]any); ok {
		entry.GitHubAppWrite = githubapp.Parse(app)
	}
	if branchName, ok := memoryMap["branch-name"].(string); ok {
		entry.BranchName = branchName
		entry.explicitBranchName = true
	}
}

func applyRepoFileFields(entry *RepoEntry, memoryMap map[string]any) error {
	entry.FileGlob = parseRepoStringList(memoryMap["file-glob"])
	if len(entry.FileGlob) > 0 {
		if err := ValidateFileGlobPatterns(entry.FileGlob); err != nil {
			return err
		}
	}
	allowedExtensions := parseRepoStringList(memoryMap["allowed-extensions"])
	if len(allowedExtensions) > 0 {
		entry.AllowedExtensions = allowedExtensions
	}
	if len(entry.AllowedExtensions) == 0 {
		entry.AllowedExtensions = constants.DefaultAllowedMemoryExtensions
	}
	return nil
}

func applyRepoLimits(entry *RepoEntry, memoryMap map[string]any) error {
	limits := []struct {
		key   string
		min   int
		max   int
		field *int
	}{
		{key: "max-file-size", min: 1, max: 104857600, field: &entry.MaxFileSize},
		{key: "max-file-count", min: 1, max: 1000, field: &entry.MaxFileCount},
		{key: "max-patch-size", min: 1, max: MaxRepoPatchSize, field: &entry.MaxPatchSize},
	}
	for _, limit := range limits {
		if value, ok := parseRepoInt(memoryMap[limit.key]); ok {
			*limit.field = value
			if err := validationerror.ValidateIntRange(value, limit.min, limit.max, limit.key); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyRepoOptionalFields(entry *RepoEntry, memoryMap map[string]any) error {
	if description, ok := memoryMap["description"].(string); ok {
		entry.Description = description
	}
	if createOrphan, ok := memoryMap["create-orphan"].(bool); ok {
		entry.CreateOrphan = createOrphan
	}
	if wiki, ok := memoryMap["wiki"].(bool); ok {
		entry.Wiki = wiki
	}
	if formatJSON, ok := memoryMap["format-json"].(bool); ok {
		entry.FormatJSON = formatJSON
	}
	validation, err := ParseValidationConfig(memoryMap, "tools.repo-memory.validation")
	if err != nil {
		return err
	}
	entry.Validation = validation
	return nil
}

func parseRepoStringList(value any) []string {
	switch v := value.(type) {
	case []any:
		result := make([]string, 0, len(v))
		for _, item := range v {
			if str, ok := item.(string); ok {
				result = append(result, str)
			}
		}
		return result
	case []string:
		return slices.Clone(v)
	case string:
		return []string{v}
	default:
		return nil
	}
}

func parseRepoInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	case uint64:
		return int(v), true
	default:
		return 0, false
	}
}

func validateRepoAppConfig(entry RepoEntry) error {
	for _, config := range []struct {
		field string
		app   *githubapp.Config
	}{
		{"github-app", entry.GitHubApp},
		{"github-app-read", entry.GitHubAppRead},
		{"github-app-write", entry.GitHubAppWrite},
	} {
		if config.app == nil {
			continue
		}
		if !config.app.IgnoreIfMissing && !config.app.HasRequiredCredentials() {
			return fmt.Errorf("tools.repo-memory.%s requires client-id (or app-id) and private-key; configure both credentials or set ignore-if-missing: true", config.field)
		}
		if len(config.app.Permissions) > 0 {
			return fmt.Errorf("tools.repo-memory.%s does not support permissions; repo-memory requests only contents permission", config.field)
		}
	}
	return nil
}

func validateRepoAppTarget(entry RepoEntry) error {
	readApp := entry.GitHubAppForRead()
	writeApp := entry.GitHubAppForWrite()
	if (readApp == nil && writeApp == nil) || entry.TargetRepo == "" {
		return nil
	}
	if !strings.Contains(entry.TargetRepo, "${{") {
		if !repoTargetPattern.MatchString(entry.TargetRepo) {
			return errors.New("tools.repo-memory.target-repo must use owner/repo format when github-app is configured")
		}
		return nil
	}
	for _, app := range []*githubapp.Config{readApp, writeApp} {
		if app == nil {
			continue
		}
		if app.Owner != "" && !repoTargetPartPattern.MatchString(app.Owner) {
			return errors.New("tools.repo-memory.github-app.owner must be a literal owner for expression target-repo authorization")
		}
		for _, repository := range app.Repositories {
			if !repoTargetPartPattern.MatchString(repository) {
				return errors.New("tools.repo-memory.github-app.repositories must contain literal repository names for expression target-repo authorization")
			}
		}
	}
	return nil
}

func validateRepoBranchName(entry RepoEntry) error {
	if strings.Contains(entry.BranchName, "${{") {
		return nil // Resolved names are validated by push_repo_memory.cjs.
	}
	switch entry.BranchName {
	case "master", "main", "gh-pages":
		if entry.Wiki || strings.HasSuffix(entry.TargetRepo, ".wiki") || strings.Contains(entry.TargetRepo, "${{") {
			return nil
		}
		return newValidationError("tools.repo-memory.branch-name", entry.BranchName,
			"bare branch names master, main, and gh-pages are only valid for wiki repositories",
			"Use a namespaced branch, for example branch-name: memory/default, or set wiki: true for wiki storage.")
	}
	if !repoBranchNamePattern.MatchString(entry.BranchName) {
		return newValidationError("tools.repo-memory.branch-name", entry.BranchName,
			"branch name must be namespaced with an alphanumeric, hyphen, or underscore prefix and a nonempty suffix",
			"Use a namespaced branch, for example branch-name: memory/default. Bare master, main, and gh-pages are allowed only for wiki repositories.")
	}
	return nil
}

func validateRepoBranchesNotReserved(config *RepoConfig) error {
	if config == nil {
		return nil
	}
	for _, entry := range config.Memories {
		if entry.Wiki {
			continue
		}
		if entry.BranchName == RoutingHistoryBranchRoot || strings.HasPrefix(entry.BranchName, RoutingHistoryBranchPrefix) {
			return newValidationError("tools.repo-memory.branch-name", entry.BranchName,
				RoutingHistoryBranchPrefix+" is reserved for adaptive routing histories",
				"Choose another branch name or branch-prefix for this repo-memory entry.")
		}
	}
	return nil
}

// ValidateBranchPrefix validates that a repo-memory branch-prefix meets length,
// character, and reserved-name requirements.
func ValidateBranchPrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	repoValidationLog.Printf("Validating branch prefix: %q", prefix)
	if len(prefix) < 4 {
		return fmt.Errorf("branch-prefix must be at least 4 characters long, got %d. Example: branch-prefix: my-bot", len(prefix))
	}
	if len(prefix) > 32 {
		return fmt.Errorf("branch-prefix must be at most 32 characters long, got %d. Example: branch-prefix: my-bot", len(prefix))
	}
	if !branchPrefixValidPattern.MatchString(prefix) {
		return fmt.Errorf("branch-prefix must contain only alphanumeric characters, hyphens, and underscores, got '%s'. Example: branch-prefix: my-bot", prefix)
	}
	if strings.EqualFold(prefix, "copilot") {
		return errors.New("branch-prefix cannot be 'copilot' (reserved). Example: branch-prefix: my-bot")
	}
	repoValidationLog.Printf("Branch prefix %q passed validation", prefix)
	return nil
}

func validateNoDuplicateRepoIDs(memories []RepoEntry) error {
	repoValidationLog.Printf("Validating %d memory entries for duplicate IDs", len(memories))
	return validateNoDuplicateIDs(memories, func(m RepoEntry) string { return m.ID }, func(id string) error {
		return fmt.Errorf("duplicate memory ID found: '%s'. Each memory must have a unique ID. Example: id: my-memory", id)
	})
}

// ValidateFileGlobPatterns validates repo-memory file-glob patterns, rejecting
// absolute paths starting with '/'.
func ValidateFileGlobPatterns(patterns []string) error {
	for _, pat := range patterns {
		repoValidationLog.Printf("Validating file-glob pattern: %q", pat)
		if strings.HasPrefix(pat, "/") {
			return fmt.Errorf("file-glob pattern %q is not supported: patterns must not start with '/' (absolute paths are not allowed). Example: file-glob: [\"*.json\", \"*.md\"]", pat)
		}
	}
	return nil
}

func parseRepoLedgerConfig(raw any) (*RepoLedgerConfig, error) {
	if raw == nil {
		return &RepoLedgerConfig{}, nil
	}
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("tools.repo-memory.ledger must be an object (use ledger: {} to enable defaults)")
	}
	config := &RepoLedgerConfig{}
	for key, value := range fields {
		if key == "compaction" {
			compaction, err := parseRepoLedgerCompaction(value)
			if err != nil {
				return nil, err
			}
			config.Compaction = compaction
			continue
		}
		if key == "max-shards" {
			maxShards, ok := value.(int)
			if !ok || maxShards < 1 || maxShards > maxRepoLedgerShards {
				return nil, fmt.Errorf("tools.repo-memory.ledger.max-shards must be between 1 and %d, got %v", maxRepoLedgerShards, value)
			}
			config.MaxShards = maxShards
			continue
		}
		if handled, err := applyRepoLedgerLimit(config, key, value); err != nil {
			return nil, err
		} else if handled {
			continue
		}
		if key != "schema" {
			return nil, fmt.Errorf("tools.repo-memory.ledger has unknown property %q (only schema, max-shards, max-segment-kb, max-record-kb, max-patch-kb, and compaction are supported)", key)
		}
		schema, ok := value.(string)
		if !ok {
			return nil, errors.New("tools.repo-memory.ledger.schema must be a repository-relative path")
		}
		if err := validateRepoLedgerSchemaPath(schema); err != nil {
			return nil, err
		}
		config.Schema = schema
	}
	maxSegmentKB := config.MaxSegmentKB
	if maxSegmentKB == 0 {
		maxSegmentKB = defaultRepoLedgerSegment
	}
	maxRecordKB := config.MaxRecordKB
	if maxRecordKB == 0 {
		maxRecordKB = defaultRepoLedgerRecord
	}
	if maxRecordKB > maxSegmentKB {
		return nil, errors.New("tools.repo-memory.ledger.max-record-kb cannot exceed max-segment-kb")
	}
	return config, nil
}

func parseRepoLedgerCompaction(raw any) (*RepoLedgerCompactionConfig, error) {
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("tools.repo-memory.ledger.compaction must be an object")
	}
	config := &RepoLedgerCompactionConfig{
		MinSegments: defaultRepoLedgerCompact,
		MaxSegments: defaultRepoLedgerCompact,
	}
	for key, value := range fields {
		if key != "min-segments" && key != "max-segments" {
			return nil, fmt.Errorf("tools.repo-memory.ledger.compaction has unknown property %q (only min-segments and max-segments are supported)", key)
		}
		parsed, ok := parseRepoLedgerCompactionBound(value)
		if !ok {
			return nil, fmt.Errorf("tools.repo-memory.ledger.compaction.%s must be an integer between 2 and %d", key, maxRepoLedgerShards)
		}
		switch key {
		case "min-segments":
			config.MinSegments = parsed
		case "max-segments":
			config.MaxSegments = parsed
		}
	}
	if config.MaxSegments < config.MinSegments {
		return nil, errors.New("tools.repo-memory.ledger.compaction.max-segments cannot be smaller than min-segments")
	}
	return config, nil
}

func parseRepoLedgerCompactionBound(value any) (int, bool) {
	number, err := slicedecode.Int(value, "")
	if err != nil || number < 2 || number > maxRepoLedgerShards {
		return 0, false
	}
	return number, true
}

func applyRepoLedgerLimit(config *RepoLedgerConfig, key string, raw any) (bool, error) {
	limits := map[string]struct {
		target *int
		max    int
	}{
		"max-segment-kb": {&config.MaxSegmentKB, maxRepoLedgerSegmentKB},
		"max-record-kb":  {&config.MaxRecordKB, maxRepoLedgerRecordKB},
		"max-patch-kb":   {&config.MaxPatchKB, maxRepoLedgerPatchKB},
	}
	limit, ok := limits[key]
	if !ok {
		return false, nil
	}
	value, ok := raw.(int)
	if !ok || value < 1 || value > limit.max {
		return true, fmt.Errorf("tools.repo-memory.ledger.%s must be between 1 and %d, got %v", key, limit.max, raw)
	}
	*limit.target = value
	return true, nil
}

func validateRepoLedgerSchemaPath(schema string) error {
	if schema == "" || !repoLedgerSchemaPathPattern.MatchString(schema) ||
		strings.HasPrefix(schema, "/") || path.Clean(schema) != schema ||
		schema == "." || schema == ".." || strings.HasPrefix(schema, "../") {
		return fmt.Errorf("tools.repo-memory.ledger.schema must be a repository-relative path without traversal or expressions, got %q", schema)
	}
	return nil
}
