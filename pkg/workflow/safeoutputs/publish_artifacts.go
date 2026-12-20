package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var publishArtifactsLog = logger.New("workflow:publish_artifacts")

// defaultArtifactMaxUploads is the default maximum number of upload_artifact tool calls allowed per run.
const defaultArtifactMaxUploads = 1

// defaultArtifactMaxSizeBytes is the default maximum total upload size (100 MB).
const defaultArtifactMaxSizeBytes int64 = 104857600

// parseUploadArtifactConfig parses the upload-artifact key from the safe-outputs map.
func (c *safeOutputDecoder) parseUploadArtifactConfig(outputMap map[string]any) *model.UploadArtifactConfig { //nolint:largefunc // Existing upload-artifact parsing remains centralized; Azure attachment staging only reuses its artifact channel.
	configData, exists := outputMap["upload-artifact"]
	if !exists {
		return nil
	}

	// Explicit false disables upload-artifact (e.g. when passed via import-inputs).
	if b, ok := configData.(bool); ok && !b {
		publishArtifactsLog.Print("upload-artifact explicitly set to false, skipping")
		return nil
	}

	publishArtifactsLog.Print("Parsing upload-artifact configuration")
	config := &model.UploadArtifactConfig{
		MaxUploads:   defaultArtifactMaxUploads,
		MaxSizeBytes: defaultArtifactMaxSizeBytes,
	}

	configMap, ok := configData.(map[string]any)
	if !ok {
		// No config map (e.g. upload-artifact: true) – use defaults.
		publishArtifactsLog.Print("upload-artifact enabled with default configuration")
		return config
	}

	// Parse max-uploads.
	if maxUploads, exists := configMap["max-uploads"]; exists {
		if v, ok := typeutil.ParseIntValue(maxUploads); ok && v > 0 {
			config.MaxUploads = v
		}
	}

	// Parse retention-days (templatable int).
	if err := PreprocessIntFieldAsString(configMap, "retention-days", publishArtifactsLog); err != nil {
		publishArtifactsLog.Printf("Warning: %v", err)
	}
	if retDays, exists := configMap["retention-days"]; exists {
		if s, ok := retDays.(string); ok && s != "" {
			config.RetentionDays = &s
		}
	}

	// Parse skip-archive (templatable bool).
	if err := PreprocessBoolFieldAsString(configMap, "skip-archive", publishArtifactsLog); err != nil {
		publishArtifactsLog.Printf("Warning: %v", err)
	}
	if skipArchive, exists := configMap["skip-archive"]; exists {
		if s, ok := skipArchive.(string); ok && s != "" {
			config.SkipArchive = &s
		}
	}

	// Parse max-size-bytes.
	if maxBytes, exists := configMap["max-size-bytes"]; exists {
		if v, ok := typeutil.ParseIntValue(maxBytes); ok && v > 0 {
			config.MaxSizeBytes = int64(v)
		}
	}

	// Parse allowed-paths.
	if allowedPaths, exists := configMap["allowed-paths"]; exists {
		if arr, ok := allowedPaths.([]any); ok {
			for _, p := range arr {
				if s, ok := p.(string); ok && s != "" {
					config.AllowedPaths = append(config.AllowedPaths, s)
				}
			}
		}
	}

	// Parse filters.
	if filtersData, exists := configMap["filters"]; exists {
		if filtersMap, ok := filtersData.(map[string]any); ok {
			filters := &model.ArtifactFiltersConfig{}
			if inc, ok := filtersMap["include"].([]any); ok {
				for _, v := range inc {
					if s, ok := v.(string); ok {
						filters.Include = append(filters.Include, s)
					}
				}
			}
			if exc, ok := filtersMap["exclude"].([]any); ok {
				for _, v := range exc {
					if s, ok := v.(string); ok {
						filters.Exclude = append(filters.Exclude, s)
					}
				}
			}
			if len(filters.Include) > 0 || len(filters.Exclude) > 0 {
				config.Filters = filters
			}
		}
	}

	// Parse defaults (if-no-files only).
	if defaultsData, exists := configMap["defaults"]; exists {
		if defaultsMap, ok := defaultsData.(map[string]any); ok {
			defaults := &model.ArtifactDefaultsConfig{}
			if ifNoFiles, ok := defaultsMap["if-no-files"].(string); ok && ifNoFiles != "" {
				defaults.IfNoFiles = ifNoFiles
			}
			if defaults.IfNoFiles != "" {
				config.Defaults = defaults
			}
		}
	}

	// Parse common base fields (max, github-token, staged).
	ParseBase(configMap, &config.BaseSafeOutputConfig, 0)

	publishArtifactsLog.Printf("Parsed upload-artifact config: max_uploads=%d, retention_days=%v, skip_archive=%v, max_size_bytes=%d",
		config.MaxUploads, config.RetentionDays, config.SkipArchive, config.MaxSizeBytes)
	return config
}
