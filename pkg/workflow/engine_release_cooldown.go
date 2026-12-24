package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"golang.org/x/sync/singleflight"
)

var engineReleaseVersionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)
var engineReleasePackagePattern = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
var engineReleaseCooldownLog = logger.New("workflow:engine_release_cooldown")

const engineReleaseCacheTTL = 5 * time.Minute

// Full npm packuments embed every version and readme, so the streaming parser
// intentionally accepts bodies larger than the buffered 8 MiB metadata limit.
// These bounds only stop a hostile or misbehaving registry from exhausting
// memory (byte cap) or the goroutine stack (nesting depth while skipping values).
const (
	maxNPMMetadataBytes = 256 * 1024 * 1024
	maxNPMMetadataDepth = 128
)

type engineReleaseMetadata struct {
	published time.Time
	fetched   time.Time
	err       error
}

// Cache publication times, not policy decisions: another workflow can require a
// longer cooldown, and a young release can mature while the compiler is running.
// Both successes and failures expire after five minutes; nothing is persisted to disk.
type engineReleaseCache struct {
	sync.Mutex
	inflight singleflight.Group
	entries  map[string]engineReleaseMetadata
}

var sharedEngineReleaseCache = &engineReleaseCache{entries: map[string]engineReleaseMetadata{}}

type releaseLookup struct {
	ctx                 context.Context
	engineReleaseClient *http.Client
	now                 func() time.Time
}

var engineReleaseTimeLookup = releaseLookup.fetchEngineReleaseTime

func literalEngineReleaseVersion(version string) bool {
	return engineReleaseVersionPattern.MatchString(version)
}

func (c *operation) validateEngineReleaseCooldowns(engines engineBinding, data *WorkflowData, markdownPath string) error {
	if data == nil {
		return nil
	}
	if err := c.validateReleaseCooldown(engines, data.Engine, data.SelectedEngine(), markdownPath); err != nil {
		return err
	}
	if IsDetectionJobEnabled(data.SafeOutputs) && !data.SafeOutputs.ThreatDetection.EngineDisabled {
		id := engines.getThreatDetectionEngineID(data)
		var def *EngineDefinition
		if engineConfigID(data.Engine) == id {
			def = data.SelectedEngine()
		}
		if err := c.validateReleaseCooldown(engines, bundledDetectorConfig(data, id, engines.installedVersion), def, markdownPath); err != nil {
			return fmt.Errorf("safe-outputs.threat-detection: %w", err)
		}
	}
	return nil
}

type engineReleaseTarget struct {
	id          string
	version     string
	packageName string
	endpoint    string
}

func (c engineBinding) engineReleaseTarget(config *EngineConfig, def *EngineDefinition) (engineReleaseTarget, bool) {
	id := config.ID
	if def == nil && c.engineCatalog != nil {
		def = c.engineCatalog.Get(id)
	}
	runtimeID := id
	if def != nil && def.RuntimeID != "" {
		runtimeID = def.RuntimeID
	}
	var engine CodingAgentEngine
	if resolved, err := c.engineRegistry.GetEngine(runtimeID); err == nil {
		engine = resolved
	} else if resolved, err := c.engineRegistry.GetEngineByPrefix(id); err == nil {
		engine = resolved
	}
	if engine != nil {
		runtimeID = engine.GetID()
		if def == nil {
			if behaviorEngine, ok := engine.(*BehaviorDefinedEngine); ok {
				def = behaviorEngine.definition
			}
			if def == nil && c.engineCatalog != nil {
				def = c.engineCatalog.Get(runtimeID)
			}
		}
	}
	version := engineInstallVersion(runtimeID, config, c.engineRegistry)
	packageName := ""
	if def != nil && def.Behaviors != nil {
		install := def.Behaviors.Installation
		if install == nil || install.PackageManager != "npm" {
			return engineReleaseTarget{}, false
		}
		packageName = install.PackageName
		if version == "" {
			version = install.Version
		}
	} else if runtimeID != "copilot" {
		packageName = builtinEngineNpmPackage(runtimeID)
		if packageName == "" {
			return engineReleaseTarget{}, false
		}
	}
	if !literalEngineReleaseVersion(version) {
		return engineReleaseTarget{}, false
	}
	version = strings.TrimPrefix(version, "v")
	endpoint := "https://api.github.com/repos/github/copilot-cli/releases/tags/v" + url.PathEscape(version)
	if packageName != "" {
		if !engineReleasePackagePattern.MatchString(packageName) {
			return engineReleaseTarget{}, false
		}
		endpoint = "https://registry.npmjs.org/" + url.PathEscape(packageName)
	}
	return engineReleaseTarget{id: id, version: version, packageName: packageName, endpoint: endpoint}, true
}

func (c *operation) validateReleaseCooldown(engines engineBinding, config *EngineConfig, def *EngineDefinition, markdownPath string) error {
	if config == nil || config.Command != "" {
		return nil
	}
	days := engineCooldownDays(config)
	if days == 0 {
		return nil
	}
	target, supported := engines.engineReleaseTarget(config, def)
	if !supported {
		return nil
	}
	now := releaseCheckTime(c.engineReleaseNow)
	metadata := c.engineReleaseMetadata(target, c.stringInput)
	if err := c.requestContext(c.ctx).Err(); err != nil {
		return err
	}
	if metadata.err != nil {
		warnEngineReleaseCooldown(&c.report, target, markdownPath, metadata.err)
		return nil
	}
	if now.Sub(metadata.published).Hours()/24 < float64(days) {
		return NewValidationError("engine.cooldown", fmt.Sprintf("%s@%s", target.id, target.version),
			fmt.Sprintf("release published at %s is younger than the required %d-day cooldown", metadata.published.Format(time.RFC3339), days),
			"Choose an older engine.version or wait until the release satisfies the cooldown.")
	}
	return nil
}

func releaseCheckTime(now func() time.Time) time.Time {
	if now != nil {
		return now()
	}
	return time.Now()
}

func (c *compilerServices) ensureEngineReleaseCache() *engineReleaseCache {
	cache := c.engineReleaseCache
	if cache == nil {
		cache = sharedEngineReleaseCache
		if c.engineReleaseClient != nil {
			cache = &engineReleaseCache{entries: map[string]engineReleaseMetadata{}}
		}
		c.engineReleaseCache = cache
	}
	return cache
}

func (c *operation) engineReleaseMetadata(target engineReleaseTarget, stringSource bool) engineReleaseMetadata {
	if c.verifyAuthorization || stringSource {
		return engineReleaseMetadata{err: errors.New("metadata lookup is unavailable during offline or editor compilation")}
	}
	cache := c.ensureEngineReleaseCache()
	key := target.endpoint + "@" + target.version
	ctx := c.requestContext(c.ctx)
	// A canceled caller may reuse its Compiler before the fetch unwinds.
	lookup := releaseLookup{ctx: ctx, engineReleaseClient: c.engineReleaseClient, now: c.engineReleaseNow}
	for ctx.Err() == nil {
		pending := cache.inflight.DoChan(key, func() (any, error) {
			return cache.load(lookup, target, key)
		})
		select {
		case <-ctx.Done():
			return engineReleaseMetadata{err: ctx.Err()}
		case result := <-pending:
			// Only a canceled leader leaves the cache unfilled. Other
			// failures are cached in the metadata like successful lookups.
			if result.Err != nil {
				continue
			}
			metadata, ok := result.Val.(engineReleaseMetadata)
			if !ok {
				return engineReleaseMetadata{err: fmt.Errorf("unexpected release metadata for %s: %T", key, result.Val)}
			}
			return metadata
		}
	}
	return engineReleaseMetadata{err: ctx.Err()}
}

func (cache *engineReleaseCache) load(c releaseLookup, target engineReleaseTarget, key string) (engineReleaseMetadata, error) {
	now := releaseCheckTime(c.now)
	cache.Lock()
	metadata, found := cache.entries[key]
	cache.Unlock()
	if found && now.Sub(metadata.fetched) < engineReleaseCacheTTL && !now.Before(metadata.fetched) {
		return metadata, nil
	}

	metadata = engineReleaseMetadata{fetched: now}
	metadata.published, metadata.err = engineReleaseTimeLookup(c, target.endpoint, target.packageName, target.version)
	if metadata.err == nil && (metadata.published.IsZero() || metadata.published.After(now)) {
		metadata.err = errors.New("missing or future release publication timestamp")
	}
	if err := c.ctx.Err(); err != nil {
		return metadata, err
	}
	cache.Lock()
	defer cache.Unlock()
	if cache.entries == nil {
		cache.entries = map[string]engineReleaseMetadata{}
	}
	cache.entries[key] = metadata
	return metadata, nil
}

func warnEngineReleaseCooldown(report *diagnostics.Reporter, target engineReleaseTarget, markdownPath string, cause error) {
	key := target.endpoint + "@" + target.version
	if report.EngineReleaseWarnings == nil {
		report.EngineReleaseWarnings = map[string]bool{}
	}
	if !report.EngineReleaseWarnings[key] {
		report.EngineReleaseWarnings[key] = true
		if report.Defer != nil {
			report.Defer(func(parent *diagnostics.Reporter) error {
				warnEngineReleaseCooldown(parent, target, markdownPath, cause)
				return nil
			})
			return
		}
		report.EngineReleaseDetails = append(report.EngineReleaseDetails, EngineReleaseMetadataWarning{
			Workflow: markdownPath, Engine: target.id, Version: target.version,
			MetadataURL: target.endpoint, Reason: cause.Error(),
		})
		message := fmt.Sprintf("Could not validate engine.cooldown for %s@%s from public release metadata at %s: %v; validate the release age manually against every applicable engine.cooldown setting before running this workflow. Restore access to this endpoint or pin engine.version to a release with a verifiable publication timestamp, then recompile.", target.id, target.version, target.endpoint, cause)
		report.Diagnostics = append(report.Diagnostics, CompilerDiagnostic{Path: markdownPath, Level: "warning", Message: message})
		report.Notice(formatCompilerMessage(markdownPath, "warning", message))
		report.IncrementWarningCount()
		report.EngineReleaseMetadataWarnings++
	}
}

func (c releaseLookup) fetchEngineReleaseTime(endpoint, packageName, version string) (time.Time, error) {
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return time.Time{}, err
	}
	// Abbreviated npm install metadata omits the publication timestamps.
	request.Header.Set("Accept", "application/json")
	// Never inherit GH_HOST, registry configuration, or caller/runner credentials.
	client := &http.Client{Timeout: 5 * time.Second}
	if c.engineReleaseClient != nil {
		*client = *c.engineReleaseClient
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return errors.New("release metadata redirects are not allowed")
	}
	response, err := client.Do(request)
	if err != nil {
		return time.Time{}, err
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			engineReleaseCooldownLog.Printf("Closing release metadata response: %v", err)
		}
	}()
	if response.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("release metadata returned HTTP %d", response.StatusCode)
	}
	if packageName != "" {
		return parseNPMReleaseTime(io.LimitReader(response.Body, maxNPMMetadataBytes), packageName, version)
	}
	const maxMetadataBytes = 8 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(response.Body, maxMetadataBytes+1))
	if err != nil {
		return time.Time{}, err
	}
	if len(body) > maxMetadataBytes {
		return time.Time{}, errors.New("release metadata exceeds the size limit")
	}
	return parseEngineReleaseTime(body, version)
}

func parseEngineReleaseTime(body []byte, version string) (time.Time, error) {
	var release struct {
		TagName     string `json:"tag_name"`
		PublishedAt string `json:"published_at"`
		Draft       bool   `json:"draft"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return time.Time{}, err
	}
	if release.TagName != "v"+version || release.Draft {
		return time.Time{}, errors.New("release metadata does not match the requested published tag")
	}
	return time.Parse(time.RFC3339Nano, release.PublishedAt)
}

func parseNPMReleaseTime(body io.Reader, packageName, version string) (time.Time, error) {
	decoder := json.NewDecoder(body)
	token, err := decoder.Token()
	if err != nil {
		return time.Time{}, err
	}
	if token != json.Delim('{') {
		return time.Time{}, errors.New("npm release metadata must be a JSON object")
	}

	var name, timestamp string
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return time.Time{}, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return time.Time{}, errors.New("npm release metadata contains an invalid key")
		}
		switch key {
		case "name":
			if err := decoder.Decode(&name); err != nil {
				return time.Time{}, err
			}
		case "time":
			timeToken, err := decoder.Token()
			if err != nil {
				return time.Time{}, err
			}
			if timeToken != json.Delim('{') {
				return time.Time{}, errors.New("npm release timestamps must be a JSON object")
			}
			for decoder.More() {
				versionToken, err := decoder.Token()
				if err != nil {
					return time.Time{}, err
				}
				publishedVersion, ok := versionToken.(string)
				if !ok {
					return time.Time{}, errors.New("npm release metadata contains an invalid version key")
				}
				if publishedVersion == version {
					if err := decoder.Decode(&timestamp); err != nil {
						return time.Time{}, err
					}
				} else if err := skipJSONValue(decoder, 0); err != nil {
					return time.Time{}, err
				}
			}
			closingToken, err := decoder.Token()
			if err != nil {
				return time.Time{}, err
			}
			if closingToken != json.Delim('}') {
				return time.Time{}, errors.New("npm release timestamps are not properly closed")
			}
		default:
			if err := skipJSONValue(decoder, 0); err != nil {
				return time.Time{}, err
			}
		}
	}
	closingToken, err := decoder.Token()
	if err != nil {
		return time.Time{}, err
	}
	if closingToken != json.Delim('}') {
		return time.Time{}, errors.New("npm release metadata is not properly closed")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return time.Time{}, errors.New("npm release metadata contains trailing JSON")
		}
		return time.Time{}, err
	}
	if name != packageName {
		return time.Time{}, errors.New("release metadata does not match the requested npm package")
	}
	if timestamp == "" {
		return time.Time{}, errors.New("npm release metadata does not contain the requested version")
	}
	return time.Parse(time.RFC3339Nano, timestamp)
}

func skipJSONValue(decoder *json.Decoder, depth int) error {
	if depth > maxNPMMetadataDepth {
		return errors.New("npm release metadata is nested too deeply")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delimiter {
	case '{':
		for decoder.More() {
			if _, err := decoder.Token(); err != nil {
				return err
			}
			if err := skipJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		closingToken, err := decoder.Token()
		if err != nil {
			return err
		}
		if closingToken != json.Delim('}') {
			return errors.New("JSON object is not properly closed")
		}
		return nil
	case '[':
		for decoder.More() {
			if err := skipJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		closingToken, err := decoder.Token()
		if err != nil {
			return err
		}
		if closingToken != json.Delim(']') {
			return errors.New("JSON array is not properly closed")
		}
		return nil
	default:
		return errors.New("unexpected JSON delimiter")
	}
}
