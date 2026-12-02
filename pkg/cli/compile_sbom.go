package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/workflow"
)

func compileSBOMPath(lockFile string) string {
	return strings.TrimSuffix(lockFile, ".yml") + ".cdx.json"
}

func validateCompileSBOMSource(lockFile string, data *workflow.WorkflowData) error {
	if _, err := os.Stat(compileSBOMPath(lockFile)); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	lock, err := os.ReadFile(lockFile)
	if err != nil {
		return err
	}
	metadata, _, err := workflow.ExtractMetadataFromLockFile(string(lock))
	if err != nil {
		return err
	}
	if metadata == nil || metadata.BodyHash != data.BodyHash || metadata.FrontmatterHash != data.FrontmatterHash {
		return fmt.Errorf("stale workflow SBOM %s: source no longer matches the recorded workflow body/frontmatter; regenerate with gh aw compile --sbom", compileSBOMPath(lockFile))
	}
	return nil
}

func validateCompileSBOM(lockFile string) error {
	path := compileSBOMPath(lockFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read workflow SBOM %s: %w", path, err)
	}
	lock, err := os.ReadFile(lockFile)
	if err != nil {
		return fmt.Errorf("read SBOM lock %s: %w", lockFile, err)
	}
	if err := bom.Validate(data); err != nil {
		return fmt.Errorf("invalid workflow SBOM %s: %w; regenerate with gh aw compile --sbom", path, err)
	}
	if err := bom.CheckBinding(data, lock, workflow.SBOMWorkflowHash(lock)); err != nil {
		return fmt.Errorf("stale workflow SBOM %s: %w; regenerate with gh aw compile --sbom", path, err)
	}
	return nil
}

// finishCompileSBOM runs after every lock-mutating postprocessor, including actions-lock.
func finishCompileSBOM(config CompileConfig, results []ValidationResult, workflows ...*workflow.WorkflowData) error {
	for _, result := range results {
		if !result.Valid || result.CompiledFile == "" {
			continue
		}
		lockFile := result.CompiledFile
		if config.SBOM && !config.NoEmit && !config.ReadOnly {
			lock, err := os.ReadFile(lockFile)
			if err != nil {
				return fmt.Errorf("read lock for SBOM: %w", err)
			}
			for _, data := range workflows {
				if data.WorkflowID != strings.TrimSuffix(filepath.Base(lockFile), ".lock.yml") {
					continue
				}
				withMetadata, err := workflow.WithSBOMMetadata(lock, data)
				if err != nil {
					return err
				}
				if !bytes.Equal(withMetadata, lock) {
					if err := writeSessionFileAtomically(lockFile, withMetadata); err != nil {
						return fmt.Errorf("write SBOM lock metadata: %w", err)
					}
				}
				lock = withMetadata
				break
			}
			data, err := workflow.ExportSBOM(lock, filepath.Base(lockFile))
			if err != nil {
				return fmt.Errorf("export workflow SBOM %s: %w", lockFile, err)
			}
			if err := writeSessionFileAtomically(compileSBOMPath(lockFile), data); err != nil {
				return fmt.Errorf("write workflow SBOM: %w", err)
			}
		} else if config.Validate {
			if err := validateCompileSBOM(lockFile); err != nil {
				return err
			}
		}
	}
	return nil
}
