// Package workflowpolicy owns decoding, import resolution, and strict-mode
// precedence for top-level workflow policy and metadata settings: strict,
// features (including the hidden samples replay flag), inlined-imports,
// metadata.docs, docker-image-pull-policy, and top-level github-app.
package workflowpolicy

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

const samplesFeatureName = "samples"

// DockerImagePullPolicy controls how pre-start Docker images are pulled or
// validated in agent and detection jobs. The zero value uses the default policy.
type DockerImagePullPolicy string

const (
	DockerImagePullPolicyDefault DockerImagePullPolicy = ""
	DockerImagePullPolicyAlways  DockerImagePullPolicy = "always"
	DockerImagePullPolicyNever   DockerImagePullPolicy = "never"
)

// Section holds the raw frontmatter values for the keys owned by this slice.
type Section struct {
	Strict                any
	Features              any
	InlinedImports        any
	Metadata              any
	DockerImagePullPolicy any
	GitHubApp             any
}

// Config holds decoded per-workflow policy and metadata settings.
// Its zero value means none of these settings were configured.
type Config struct {
	Strict                *bool
	Features              map[string]any
	InlinedImports        bool
	Docs                  string
	DockerImagePullPolicy DockerImagePullPolicy
	GitHubApp             *githubapp.Config
}

// SamplesEnabled reports whether this config's features map explicitly enables
// the hidden samples replay flag (features.samples: true).
func (c Config) SamplesEnabled() bool {
	return samplesEnabledInMap(c.Features)
}

// Options carries external compiler flags and repository configuration facts
// needed to resolve workflow policy without performing file I/O in the slice.
type Options struct {
	CLIStrict     bool
	RepoStrict    bool
	CLIUseSamples bool
}

// Resolved holds resolved workflow policy and metadata settings for a compiled
// workflow. Its zero value represents the defaults: strict mode enabled, no
// features, imports not inlined, no docs URL, default image pull policy, no
// top-level GitHub App fallback, and samples replay disabled.
type Resolved struct {
	StrictDisabled         bool
	authoredStrictDisabled bool
	MainFeatures           map[string]any
	Features               map[string]any
	UseSamples             bool
	InlinedImports         bool
	Docs                   string
	DockerImagePullPolicy  DockerImagePullPolicy
	GitHubApp              *githubapp.Config
}

// Strict reports whether strict mode is active for the workflow.
func (r Resolved) Strict() bool {
	return !r.StrictDisabled
}

// StrictForCompile applies the compiling compiler's overrides to the authored setting.
func (r Resolved) StrictForCompile(forceStrict bool) bool {
	return forceStrict || (!r.authoredStrictDisabled && !r.StrictDisabled)
}

// Decode decodes the workflow policy and top-level metadata keys from section.
func Decode(section Section) (Config, error) {
	var cfg Config

	if section.Strict != nil {
		strictBool, ok := section.Strict.(bool)
		if !ok {
			return Config{}, fmt.Errorf("strict must be a boolean, got %T", section.Strict)
		}
		cfg.Strict = &strictBool
	}

	if section.Features != nil {
		featuresMap, ok := section.Features.(map[string]any)
		if !ok {
			return Config{}, fmt.Errorf("features must be an object, got %T", section.Features)
		}
		cfg.Features = maps.Clone(featuresMap)
	}

	if section.InlinedImports != nil {
		inlined, ok := section.InlinedImports.(bool)
		if !ok {
			return Config{}, fmt.Errorf("inlined-imports must be a boolean, got %T", section.InlinedImports)
		}
		cfg.InlinedImports = inlined
	}

	docs, err := decodeMetadataDocs(section.Metadata)
	if err != nil {
		return Config{}, err
	}
	cfg.Docs = docs

	pullPolicy, err := decodeDockerImagePullPolicy(section.DockerImagePullPolicy)
	if err != nil {
		return Config{}, err
	}
	cfg.DockerImagePullPolicy = pullPolicy

	app, err := decodeGitHubApp(section.GitHubApp)
	if err != nil {
		return Config{}, err
	}
	cfg.GitHubApp = app

	return cfg, nil
}

// Resolve combines decoded main and ordered imported settings with CLI and
// repository options using existing precedence rules:
//   - strict: CLI flag > repository aw.json > frontmatter strict > default (true).
//   - features: main workflow wins per key, then first import in order;
//     MainFeatures preserves main-workflow-only flags separately from merged Features.
//   - UseSamples: CLI --use-samples flag, main features.samples: true, or any
//     import declaring features.samples: true.
//   - metadata.docs: main workflow when non-empty, else first non-empty import.
//   - github-app: main workflow when credentials are complete, else first import
//     with complete credentials.
//   - inlined-imports and docker-image-pull-policy: main workflow only.
func Resolve(main Config, imports []Config, opts Options) Resolved {
	strict := resolveStrict(main.Strict, opts.CLIStrict, opts.RepoStrict)
	mainFeatures := maps.Clone(main.Features)
	mergedFeatures := mergeFeatures(main.Features, imports)

	docs := main.Docs
	if docs == "" {
		for _, imp := range imports {
			if imp.Docs != "" {
				docs = imp.Docs
				break
			}
		}
	}

	app := main.GitHubApp
	if !app.HasRequiredCredentials() {
		app = nil
		for _, imp := range imports {
			if imp.GitHubApp.HasRequiredCredentials() {
				app = imp.GitHubApp
				break
			}
		}
	}

	return Resolved{
		StrictDisabled:         !strict,
		authoredStrictDisabled: main.Strict != nil && !*main.Strict,
		MainFeatures:           mainFeatures,
		Features:               mergedFeatures,
		UseSamples:             opts.CLIUseSamples || main.SamplesEnabled() || slices.ContainsFunc(imports, Config.SamplesEnabled),
		InlinedImports:         main.InlinedImports,
		Docs:                   docs,
		DockerImagePullPolicy:  main.DockerImagePullPolicy,
		GitHubApp:              app,
	}
}

func resolveStrict(frontmatterStrict *bool, cliStrict, repoStrict bool) bool {
	if cliStrict || repoStrict {
		return true
	}
	if frontmatterStrict != nil {
		return *frontmatterStrict
	}
	return true
}

func mergeFeatures(mainFeatures map[string]any, imports []Config) map[string]any {
	hasImported := false
	for _, imp := range imports {
		if len(imp.Features) > 0 {
			hasImported = true
			break
		}
	}
	if !hasImported {
		return maps.Clone(mainFeatures)
	}

	merged := make(map[string]any, len(mainFeatures))
	maps.Copy(merged, mainFeatures)
	for _, imp := range imports {
		for key, val := range imp.Features {
			if _, exists := merged[key]; !exists {
				merged[key] = val
			}
		}
	}
	return merged
}

func samplesEnabledInMap(features map[string]any) bool {
	if features == nil {
		return false
	}
	enabled, ok := features[samplesFeatureName].(bool)
	return ok && enabled
}

func decodeMetadataDocs(raw any) (string, error) {
	if raw == nil {
		return "", nil
	}
	switch meta := raw.(type) {
	case map[string]any:
		rawDocs, exists := meta["docs"]
		if !exists || rawDocs == nil {
			return "", nil
		}
		docs, ok := rawDocs.(string)
		if !ok {
			return "", fmt.Errorf("metadata.docs must be a string, got %T", rawDocs)
		}
		return strings.TrimSpace(docs), nil
	case map[string]string:
		return strings.TrimSpace(meta["docs"]), nil
	default:
		return "", fmt.Errorf("metadata must be an object, got %T", raw)
	}
}

func decodeDockerImagePullPolicy(raw any) (DockerImagePullPolicy, error) {
	if raw == nil {
		return DockerImagePullPolicyDefault, nil
	}
	policy, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("docker-image-pull-policy must be a string, got %T", raw)
	}
	switch DockerImagePullPolicy(policy) {
	case DockerImagePullPolicyDefault, DockerImagePullPolicyAlways, DockerImagePullPolicyNever:
		return DockerImagePullPolicy(policy), nil
	default:
		return "", fmt.Errorf("docker-image-pull-policy must be %q or %q, got %q", DockerImagePullPolicyAlways, DockerImagePullPolicyNever, policy)
	}
}

func decodeGitHubApp(raw any) (*githubapp.Config, error) {
	app, err := githubapp.Decode(raw, "github-app")
	if err != nil {
		return nil, fmt.Errorf("github-app has an unsupported type, expected an object: %T", raw)
	}
	if !app.HasRequiredCredentials() {
		return nil, nil
	}
	return app, nil
}
