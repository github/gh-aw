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
	if metadata == nil || metadata.BodyHash != data.Document.BodyHash || metadata.FrontmatterHash != data.Document.FrontmatterHash {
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
	return validateCompileSBOMBinding(path, data, lock)
}

func validateCompileSBOMBinding(path string, data, lock []byte) error {
	if err := bom.Validate(data); err != nil {
		return fmt.Errorf("invalid workflow SBOM %s: %w; regenerate with gh aw compile --sbom", path, err)
	}
	if err := bom.CheckBinding(data, lock, workflow.SBOMWorkflowHash(lock)); err != nil {
		return fmt.Errorf("stale workflow SBOM %s: %w; regenerate with gh aw compile --sbom", path, err)
	}
	return nil
}

// finishCompileSBOM runs after every lock-mutating postprocessor, including actions-lock.
func finishCompileSBOM(config CompileConfig, results []ValidationResult) error {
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
			if result.workflowData != nil || result.compileResult != nil {
				withMetadata, err := workflow.WithSBOMMetadata(lock, result.workflowData, result.compileResult)
				if err != nil {
					return err
				}
				if !bytes.Equal(withMetadata, lock) {
					if err := writeFileAtomically(lockFile, withMetadata); err != nil {
						return fmt.Errorf("write SBOM lock metadata: %w", err)
					}
				}
				lock = withMetadata
			}
			data, err := workflow.ExportSBOM(lock, filepath.Base(lockFile))
			if err != nil {
				return fmt.Errorf("export workflow SBOM %s: %w", lockFile, err)
			}
			if err := writeFileAtomically(compileSBOMPath(lockFile), data); err != nil {
				return fmt.Errorf("write workflow SBOM: %w", err)
			}
		} else if config.validateSBOM() && !config.DryRun {
			if err := restoreValidatedCompileSBOMMetadata(lockFile, result.workflowData, result.compileResult); err != nil {
				return err
			}
		}
	}
	return nil
}

// Restore regenerated headers only when they still bind to the existing companion.
func restoreValidatedCompileSBOMMetadata(lockFile string, data *workflow.WorkflowData, compileResult *workflow.CompileResult) error {
	path := compileSBOMPath(lockFile)
	companion, err := os.ReadFile(path)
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
	withMetadata, err := workflow.WithSBOMMetadata(lock, data, compileResult)
	if err != nil {
		return err
	}
	if err := validateCompileSBOMBinding(path, companion, withMetadata); err != nil {
		return err
	}
	if !bytes.Equal(lock, withMetadata) {
		if err := writeFileAtomically(lockFile, withMetadata); err != nil {
			return fmt.Errorf("restore SBOM lock metadata: %w", err)
		}
	}
	return nil
}
