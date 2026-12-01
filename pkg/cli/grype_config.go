package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"go.yaml.in/yaml/v3"
)

// localGrypeConfig deliberately excludes output paths, database locations, and
// other host-affecting settings from repository-controlled configuration.
type localGrypeConfig struct {
	Ignore []struct {
		Vulnerability    string `yaml:"vulnerability,omitempty"`
		IncludeAliases   bool   `yaml:"include-aliases,omitempty"`
		Reason           string `yaml:"reason,omitempty"`
		Namespace        string `yaml:"namespace,omitempty"`
		FixState         string `yaml:"fix-state,omitempty"`
		VexStatus        string `yaml:"vex-status,omitempty"`
		VexJustification string `yaml:"vex-justification,omitempty"`
		MatchType        string `yaml:"match-type,omitempty"`
		Package          *struct {
			Name         string `yaml:"name,omitempty"`
			Version      string `yaml:"version,omitempty"`
			Language     string `yaml:"language,omitempty"`
			Type         string `yaml:"type,omitempty"`
			Location     string `yaml:"location,omitempty"`
			UpstreamName string `yaml:"upstream-name,omitempty"`
		} `yaml:"package,omitempty"`
	} `yaml:"ignore,omitempty"`
}

func writeLocalGrypeConfig(configFile string) (string, error) {
	var config localGrypeConfig
	if configFile != "" {
		path, err := validateLocalScannerPolicyFile(configFile)
		if err != nil {
			return "", fmt.Errorf("invalid grype config: %w", err)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read grype config: %w", err)
		}
		decoder := yaml.NewDecoder(bytes.NewReader(content))
		decoder.KnownFields(true)
		if err := decoder.Decode(&config); err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("local grype config supports only ignore policy fields: %w", err)
		}
	}
	content, err := yaml.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("encode local grype policy: %w", err)
	}
	file, err := os.CreateTemp("", "gh-aw-grype-policy-*.yaml")
	if err != nil {
		return "", fmt.Errorf("create local grype policy: %w", err)
	}
	if _, err := file.Write(content); err != nil {
		return "", fmt.Errorf("write local grype policy: %w", errors.Join(err, file.Close(), os.Remove(file.Name())))
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close local grype policy: %w", errors.Join(err, os.Remove(file.Name())))
	}
	return file.Name(), nil
}
