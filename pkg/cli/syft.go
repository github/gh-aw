package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/logger"
)

var syftLog = logger.New("cli:syft")

var (
	errInvalidSyftJSON     = errors.New("invalid syft JSON")
	errInvalidStandardSBOM = errors.New("invalid standard SBOM")
	errSyftOutput          = errors.New("syft output error")
)

type syftPersistenceError struct {
	err error
}

func (e *syftPersistenceError) Error() string { return e.err.Error() }
func (e *syftPersistenceError) Unwrap() error { return e.err }

func syftPersistenceFailure(err error) error {
	return &fatalFindingError{err: &syftPersistenceError{err: err}}
}

type syftOutput struct {
	Artifacts []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Type    string `json:"type"`
	} `json:"artifacts"`
	Source struct {
		Metadata struct {
			ManifestDigest string   `json:"manifestDigest"`
			RepoDigests    []string `json:"repoDigests"`
		} `json:"metadata"`
	} `json:"source"`
}

// SyftScanResult holds the results of a Syft scan.
type SyftScanResult struct {
	Image          string `json:"image"`
	ImageRef       string `json:"image_ref"`
	Digest         string `json:"digest,omitempty"`
	Platform       string `json:"platform"`
	ScannerVersion string `json:"scanner_version"`
	PackageCount   int    `json:"package_count"`
	SBOMPath       string `json:"syft_json,omitempty"`
	SPDXPath       string `json:"spdx_json,omitempty"`
	CycloneDXPath  string `json:"cyclonedx_json,omitempty"`
	Status         string `json:"status"`
	ErrorCode      string `json:"error_code,omitempty"`
}

type syftIndex struct {
	SchemaVersion   int                             `json:"schema_version"`
	ScanStatus      string                          `json:"scan_status"`
	SourceFiles     []string                        `json:"source_files"`
	SourceIssues    []containerImageCollectionIssue `json:"source_issues,omitempty"`
	Scanner         string                          `json:"scanner"`
	ScannerVersion  string                          `json:"scanner_version"`
	Subjects        []SyftScanResult                `json:"subjects"`
	RuntimeCoverage syftRuntimeCoverage             `json:"runtime_coverage"`
}

type syftRuntimeCoverage struct {
	Status      string   `json:"status"`
	Observed    []string `json:"observed"`
	NotObserved []string `json:"not_observed"`
}

// runSyftOnLockFiles extracts container image references from lock-file manifests
// and runs syft to generate SBOM data for each unique image.
// SBOM files are persisted to disk and paths are returned in the results.
func runSyftOnLockFiles(lockFiles []string, verbose bool, strict bool) error { //nolint:largefunc
	return runSyftOnLockFilesWithOutputDir(lockFiles, "", verbose, strict)
}

func runSyftOnLockFilesWithOutputDir(lockFiles []string, outputDir string, verbose bool, strict bool) error { //nolint:largefunc
	return runSyftOnLockFilesWithOutputDirContext(context.Background(), lockFiles, outputDir, verbose, strict)
}

func runSyftOnLockFilesWithOutputDirContext(ctx context.Context, lockFiles []string, outputDir string, verbose bool, strict bool) (retErr error) { //nolint:largefunc
	var rawErr error
	defer func() {
		reportErr := retErr
		if rawErr != nil && (retErr == nil || !errors.Is(retErr, rawErr)) {
			reportErr = errors.Join(rawErr, retErr)
		}
		reportCompileScannerResult(ctx, "syft", reportErr)
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(lockFiles) == 0 && outputDir == "" {
		return nil
	}

	images, sourceIssues := collectContainerImagesFromLockFilesWithIssues(lockFiles)
	if outputDir == "" {
		relevantIssues := sourceIssues[:0]
		for _, issue := range sourceIssues {
			if issue.Code != "manifest_missing" {
				relevantIssues = append(relevantIssues, issue)
			}
		}
		sourceIssues = relevantIssues
	}
	if len(images) == 0 && outputDir == "" {
		syftLog.Print("No container images found in lock files")
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Running syft SBOM scanner (0 container images found in lock files)"))
		if len(sourceIssues) > 0 {
			rawErr = fmt.Errorf("syft could not inspect %d lock file(s)", len(sourceIssues))
			if strict {
				return rawErr
			}
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(rawErr.Error()))
		}
		return nil
	}

	if len(images) == 1 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Running syft SBOM scanner on 1 container image"))
	} else {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Running syft SBOM scanner on %d container images", len(images))))
	}

	if outputDir != "" {
		absoluteOutputDir, err := filepath.Abs(outputDir)
		if err != nil {
			return syftPersistenceFailure(fmt.Errorf("failed to resolve Syft output directory: %w", err))
		}
		outputDir = absoluteOutputDir
		if err := os.MkdirAll(outputDir, constants.DirPermOwnerOnly); err != nil {
			return syftPersistenceFailure(fmt.Errorf("failed to create Syft output directory: %w", err))
		}
	}
	// Each scan gets a private directory so output names cannot collide or follow
	// pre-existing files in a user-selected destination.
	tempRoot := ""
	if outputDir != "" {
		tempRoot = outputDir
	}
	sbomDir, err := os.MkdirTemp(tempRoot, "gh-aw-syft-sboms-")
	if err != nil {
		if outputDir != "" {
			return syftPersistenceFailure(fmt.Errorf("failed to create SBOM directory: %w", err))
		}
		return fmt.Errorf("failed to create SBOM directory: %w", err)
	}
	syftLog.Printf("SBOM directory: %s", sbomDir)

	var scanErrors []string
	var persistenceErr error
	var results []SyftScanResult
	successfulScans := 0
	scannerVersion := syftScannerVersion(ctx)
	coverage := syftRuntimeCoverage{
		Status:      "partial",
		Observed:    []string{"container images declared in compiled workflow manifests"},
		NotObserved: []string{"packages installed dynamically by workflow steps", "runner image contents outside declared containers", "external services"},
	}
	defer func() {
		if outputDir == "" && successfulScans == 0 {
			if err := os.RemoveAll(sbomDir); err != nil {
				syftLog.Printf("Error removing empty SBOM directory: %v", err)
			}
		}
	}()

	for _, img := range images {
		if err := ctx.Err(); err != nil {
			return err
		}
		imageRef := img.PinnedImage
		if imageRef == "" {
			imageRef = img.Image
		}
		digest := img.Digest
		if digest == "" {
			digest = syftImageDigest(imageRef)
		}

		result, err := runSyftOnImageWithFormats(ctx, imageRef, sbomDir, verbose, outputDir != "")
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			syftLog.Printf("Syft scan failed for %s: %v", img.Image, err)
			scanErrors = append(scanErrors, fmt.Sprintf("%s: %v", img.Image, err))
			if outputDir != "" && errors.Is(err, errSyftOutput) {
				persistenceErr = errors.Join(persistenceErr, syftPersistenceFailure(err))
			}
			results = append(results, SyftScanResult{
				Image: img.Image, ImageRef: imageRef, Digest: digest,
				Platform: syftContainerPlatform(), ScannerVersion: scannerVersion,
				Status: "failed", ErrorCode: syftFailureCode(err),
			})
			continue
		}
		result.Image = img.Image
		if digest != "" {
			result.Digest = digest
		}
		result.ScannerVersion = scannerVersion
		result.Status = "complete"
		results = append(results, *result)
		successfulScans++
	}

	indexStatus := "complete"
	if len(lockFiles) == 0 {
		indexStatus = "incomplete"
		rawErr = errors.New("syft coverage incomplete: no lock files were available for inspection")
	} else if len(sourceIssues) > 0 || len(scanErrors) > 0 {
		indexStatus = "incomplete"
		errMsg := fmt.Sprintf("syft coverage incomplete: %d source issue(s), %d image scan failure(s)", len(sourceIssues), len(scanErrors))
		if len(scanErrors) > 0 {
			errMsg += ": " + strings.Join(scanErrors, "; ")
		}
		rawErr = errors.New(errMsg)
	}
	if outputDir != "" {
		workingDir, err := os.Getwd()
		if err != nil {
			return syftPersistenceFailure(fmt.Errorf("failed to resolve source paths for Syft index: %w", err))
		}
		indexSourceFiles := make([]string, len(lockFiles))
		for i, path := range lockFiles {
			indexSourceFiles[i] = syftIndexSourcePath(workingDir, path)
		}
		indexSourceIssues := append([]containerImageCollectionIssue(nil), sourceIssues...)
		for i := range indexSourceIssues {
			indexSourceIssues[i].LockFile = syftIndexSourcePath(workingDir, indexSourceIssues[i].LockFile)
		}
		indexSubjects := make([]SyftScanResult, len(results))
		for i, result := range results {
			indexSubjects[i] = result
			for _, outputPath := range []*string{&indexSubjects[i].SBOMPath, &indexSubjects[i].SPDXPath, &indexSubjects[i].CycloneDXPath} {
				if *outputPath == "" {
					continue
				}
				relativePath, err := filepath.Rel(sbomDir, *outputPath)
				if err != nil {
					return syftPersistenceFailure(fmt.Errorf("failed to create relative Syft index path: %w", err))
				}
				if relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) || filepath.IsAbs(relativePath) {
					return syftPersistenceFailure(fmt.Errorf("syft index output %q is outside its scan directory", *outputPath))
				}
				*outputPath = filepath.ToSlash(relativePath)
			}
		}
		index := syftIndex{
			SchemaVersion: 1, ScanStatus: indexStatus, SourceFiles: indexSourceFiles, SourceIssues: indexSourceIssues,
			Scanner: "syft", ScannerVersion: scannerVersion, Subjects: indexSubjects, RuntimeCoverage: coverage,
		}
		indexBytes, err := json.MarshalIndent(index, "", "  ")
		if err != nil {
			return syftPersistenceFailure(fmt.Errorf("failed to encode Syft index: %w", err))
		}
		indexPath := filepath.Join(sbomDir, "index.json")
		if err := writeSyftSBOM(indexPath, indexBytes); err != nil {
			return syftPersistenceFailure(fmt.Errorf("failed to write Syft index: %w", err))
		}
		if report, ok := ctx.Value(syftEvidenceReporterKey{}).(func(SyftEvidence)); ok {
			report(SyftEvidence{IndexPath: indexPath, ScanStatus: indexStatus})
		}
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Syft index saved to: "+indexPath))
	}

	// Report SBOM file locations
	if verbose && len(results) > 0 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("SBOM files saved to: "+sbomDir))
		for _, result := range results {
			fmt.Fprintln(os.Stderr, console.FormatVerboseMessage(fmt.Sprintf("  %s: %s (%d packages)", result.ImageRef, result.SBOMPath, result.PackageCount)))
		}
	}

	if persistenceErr != nil {
		return persistenceErr
	}
	if rawErr == nil {
		return nil
	}

	if strict {
		return rawErr
	}
	fmt.Fprintln(os.Stderr, console.FormatWarningMessage(rawErr.Error()))
	return nil
}

func runSyftOnImage(ctx context.Context, imageRef, sbomDir string, verbose bool) (*SyftScanResult, error) { //nolint:largefunc
	return runSyftOnImageWithFormats(ctx, imageRef, sbomDir, verbose, false)
}

func runSyftOnImageWithFormats(ctx context.Context, imageRef, sbomDir string, verbose bool, standardFormats bool) (*SyftScanResult, error) { //nolint:largefunc
	syftLog.Printf("Scanning %s with syft", imageRef)

	// Validate the image reference before it reaches docker: lock-file manifests can carry
	// attacker-influenced content, and an image reference starting with "-" (or containing
	// control characters) would otherwise be interpreted as a docker/syft option.
	validatedImageRef, err := validateDockerImageRef(imageRef)
	if err != nil {
		return nil, err
	}

	syftImageRef, err := validateDockerImageRef(SyftImage)
	if err != nil {
		return nil, fmt.Errorf("invalid syft scanner image reference %q: %w", SyftImage, err)
	}

	platform := syftContainerPlatform()
	imageHash := sha256.Sum256([]byte(imageRef))
	baseName := fmt.Sprintf("sbom-%x", imageHash)
	sbomPath := filepath.Join(sbomDir, baseName+".json")
	spdxPath := filepath.Join(sbomDir, baseName+".spdx.json")
	cycloneDXPath := filepath.Join(sbomDir, baseName+".cyclonedx.json")
	keepStandardOutputs := false
	if standardFormats {
		defer func() {
			if !keepStandardOutputs {
				_ = os.Remove(sbomPath)
				_ = os.Remove(spdxPath)
				_ = os.Remove(cycloneDXPath)
			}
		}()
	}
	var cmd *exec.Cmd
	if localPath := localScannerPath(ctx, "syft"); localPath != "" {
		args := []string{"registry:" + validatedImageRef, "--platform", platform, "-o", "syft-json"}
		if standardFormats {
			args = append(args, "-o", "spdx-json="+spdxPath, "-o", "cyclonedx-json="+cycloneDXPath)
		}
		// #nosec G204 -- the executable is resolved from PATH and the image is validated above.
		cmd = exec.CommandContext(ctx, localPath, args...)
	} else {
		dockerPath, err := fileutil.ResolveExecutablePath("docker")
		if err != nil {
			return nil, fmt.Errorf("no compatible local syft (>= %s) and docker command not found: %w", minSyftVersion, err)
		}
		args := []string{"run", "--rm"}
		if standardFormats {
			mount, err := buildDockerVolumeMount(sbomDir, "/output")
			if err != nil {
				return nil, fmt.Errorf("%w: invalid SBOM volume: %w", errSyftOutput, err)
			}
			args = append(args, "--volume", mount+":rw")
		}
		args = append(args, syftImageRef, "registry:"+validatedImageRef, "--platform", platform, "-o", "syft-json")
		if standardFormats {
			args = append(args, "-o", "spdx-json=/output/"+baseName+".spdx.json", "-o", "cyclonedx-json=/output/"+baseName+".cyclonedx.json")
		}
		// #nosec G204 -- the executable and image arguments are validated above.
		cmd = exec.CommandContext(ctx, dockerPath, args...)
	}

	if verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Run syft directly: "+shellJoinArgs(cmd.Args)))
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		stderrStr := strings.TrimSpace(stderr.String())
		if stderrStr != "" {
			syftLog.Printf("syft stderr for %s: %s", imageRef, stderrStr)
			return nil, fmt.Errorf("syft failed on %s: %w\nstderr: %s", imageRef, err, stderrStr)
		}
		return nil, fmt.Errorf("syft failed on %s: %w", imageRef, err)
	}

	var output syftOutput
	if len(bytes.TrimSpace(stdout.Bytes())) == 0 {
		return nil, fmt.Errorf("%w: syft returned empty JSON output for %s", errInvalidSyftJSON, imageRef)
	}
	if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
		return nil, fmt.Errorf("%w: failed to parse syft JSON output for %s: %w", errInvalidSyftJSON, imageRef, err)
	}
	if output.Artifacts == nil {
		return nil, fmt.Errorf("%w: syft JSON output for %s has no artifacts array", errInvalidSyftJSON, imageRef)
	}

	// Persist the SBOM to disk
	if err := writeSyftSBOM(sbomPath, stdout.Bytes()); err != nil {
		return nil, fmt.Errorf("%w: failed to write SBOM file for %s: %w", errSyftOutput, imageRef, err)
	}
	if standardFormats {
		spdxData, cycloneDXData, err := validateStandardSBOM(spdxPath, cycloneDXPath)
		if err != nil {
			if errors.Is(err, errSyftOutput) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: invalid standard SBOM output for %s: %w", errInvalidStandardSBOM, imageRef, err)
		}
		for _, file := range []struct {
			path string
			data []byte
		}{{spdxPath, spdxData}, {cycloneDXPath, cycloneDXData}} {
			if err := os.Remove(file.path); err != nil {
				return nil, fmt.Errorf("%w: failed to replace standard SBOM: %w", errSyftOutput, err)
			}
			if err := writeSyftSBOM(file.path, file.data); err != nil {
				return nil, fmt.Errorf("%w: failed to write standard SBOM: %w", errSyftOutput, err)
			}
		}
		keepStandardOutputs = true
	}

	fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("syft scanned %s (%d packages, SBOM: %s)", imageRef, len(output.Artifacts), sbomPath)))

	digest := syftImageDigest(imageRef)
	if digest == "" {
		digest = output.Source.Metadata.ManifestDigest
	}
	if digest == "" {
		for _, ref := range output.Source.Metadata.RepoDigests {
			if digest = syftImageDigest(ref); digest != "" {
				break
			}
		}
	}
	return &SyftScanResult{
		ImageRef:      imageRef,
		Digest:        digest,
		PackageCount:  len(output.Artifacts),
		SBOMPath:      sbomPath,
		Platform:      platform,
		SPDXPath:      optionalPath(standardFormats, spdxPath),
		CycloneDXPath: optionalPath(standardFormats, cycloneDXPath),
	}, nil
}

func syftImageDigest(ref string) string {
	_, digest, _ := strings.Cut(ref, "@")
	return digest
}

func optionalPath(enabled bool, path string) string {
	if !enabled {
		return ""
	}
	return path
}

func syftContainerPlatform() string {
	return "linux/" + runtime.GOARCH
}

func syftIndexSourcePath(workingDir, path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(workingDir, path)
	}
	relativePath, err := filepath.Rel(workingDir, path)
	if err != nil || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) || filepath.IsAbs(relativePath) {
		return filepath.Base(path)
	}
	return filepath.ToSlash(relativePath)
}

func validateStandardSBOM(spdxPath, cyclonedxPath string) ([]byte, []byte, error) {
	spdxData, err := os.ReadFile(spdxPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("%w: failed to read SPDX output: %w", errSyftOutput, err)
		}
		return nil, nil, fmt.Errorf("SPDX output is missing: %w", err)
	}
	var spdx struct {
		Version  string            `json:"spdxVersion"`
		ID       string            `json:"SPDXID"`
		Packages []json.RawMessage `json:"packages"`
	}
	if err := json.Unmarshal(spdxData, &spdx); err != nil || spdx.Version == "" || spdx.ID == "" || spdx.Packages == nil {
		return nil, nil, errors.New("SPDX JSON is empty, malformed, or missing required fields")
	}

	cyclonedxData, err := os.ReadFile(cyclonedxPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("%w: failed to read CycloneDX output: %w", errSyftOutput, err)
		}
		return nil, nil, fmt.Errorf("CycloneDX output is missing: %w", err)
	}
	var cyclonedx struct {
		Format      string            `json:"bomFormat"`
		SpecVersion string            `json:"specVersion"`
		Components  []json.RawMessage `json:"components"`
	}
	if err := json.Unmarshal(cyclonedxData, &cyclonedx); err != nil || cyclonedx.Format != "CycloneDX" || cyclonedx.SpecVersion == "" || cyclonedx.Components == nil {
		return nil, nil, errors.New("CycloneDX JSON is empty, malformed, or missing required fields")
	}
	return spdxData, cyclonedxData, nil
}

func syftFailureCode(err error) string {
	switch {
	case errors.Is(err, errInvalidSyftJSON):
		return "invalid_syft_json"
	case errors.Is(err, errInvalidStandardSBOM):
		return "invalid_standard_sbom"
	case errors.Is(err, errSyftOutput):
		return "output_error"
	default:
		return "scanner_failed"
	}
}

func syftScannerVersion(ctx context.Context) string {
	if localPath := localScannerPath(ctx, "syft"); localPath != "" {
		if output, err := exec.CommandContext(ctx, localPath, "version").CombinedOutput(); err == nil {
			if match := scannerVersionPattern.FindString(anchoreVersionPattern.FindString(string(output))); match != "" {
				return strings.TrimPrefix(match, "v")
			}
		}
	}
	return syftImageVersion(SyftImage)
}

func syftImageVersion(image string) string {
	image, _, _ = strings.Cut(image, "@")
	version := image[strings.LastIndex(image, ":")+1:]
	return strings.TrimPrefix(version, "v")
}

func writeSyftSBOM(path string, content []byte) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, constants.FilePermSensitive)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			err = errors.Join(err, os.Remove(path))
		}
	}()
	_, err = file.Write(content)
	return err
}
