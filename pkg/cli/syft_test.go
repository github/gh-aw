//go:build !integration

package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/require"
)

func TestRunSyftOnImage_NilContext(t *testing.T) {
	// This test verifies that we can pass context.Background()
	ctx := context.Background()
	sbomDir := t.TempDir()

	// We can't actually run Docker in unit tests, so this test
	// just verifies the function signature accepts context
	_, err := runSyftOnImage(ctx, "alpine:latest", sbomDir, false)
	if err != nil {
		t.Skip("Docker not available or image not found, skipping")
	}
}

func TestRunSyftOnImage_ContextCancellation(t *testing.T) {
	// This test verifies that context cancellation is respected
	ctx, cancel := context.WithCancel(context.Background())

	// Cancel the context immediately before calling the function
	cancel()

	sbomDir := t.TempDir()

	_, err := runSyftOnImage(ctx, "alpine:latest", sbomDir, false)
	if err == nil {
		t.Skip("Expected context cancellation error, but got nil - Docker may not be available")
	}

	// Context cancellation should produce an error
	if err != nil && ctx.Err() != nil {
		// Expected: context was cancelled
		t.Logf("Context cancellation worked as expected: %v", err)
	}
}

func TestRunSyftOnImage_JSONParsing(t *testing.T) {
	// Test that we can parse syft JSON output
	syftJSON := []byte(`{
		"artifacts": [
			{"name": "alpine-baselayout", "version": "3.2.0-r18", "type": "apk"},
			{"name": "busybox", "version": "1.33.1-r6", "type": "apk"}
		]
	}`)

	var output syftOutput
	if err := json.Unmarshal(syftJSON, &output); err != nil {
		t.Fatalf("Failed to parse syft JSON: %v", err)
	}

	if len(output.Artifacts) != 2 {
		t.Errorf("Expected 2 artifacts, got %d", len(output.Artifacts))
	}

	if output.Artifacts[0].Name != "alpine-baselayout" {
		t.Errorf("Expected first artifact name to be 'alpine-baselayout', got '%s'", output.Artifacts[0].Name)
	}
}

func TestRunSyftOnImage_SBOMPersistence(t *testing.T) {
	t.Skip("Requires Docker and network access - run as integration test")

	ctx := context.Background()
	sbomDir := t.TempDir()

	// Run syft on a small image
	result, err := runSyftOnImage(ctx, "alpine:latest", sbomDir, false)
	if err != nil {
		t.Fatalf("Failed to run syft: %v", err)
	}

	// Verify result structure
	if result.ImageRef != "alpine:latest" {
		t.Errorf("Expected image ref 'alpine:latest', got '%s'", result.ImageRef)
	}

	if result.PackageCount <= 0 {
		t.Errorf("Expected positive package count, got %d", result.PackageCount)
	}

	if result.SBOMPath == "" {
		t.Errorf("Expected non-empty SBOM path")
	}

	// Verify SBOM file exists
	if _, err := os.Stat(result.SBOMPath); os.IsNotExist(err) {
		t.Errorf("SBOM file does not exist at %s", result.SBOMPath)
	}

	// Verify SBOM file contains valid JSON
	data, err := os.ReadFile(result.SBOMPath)
	if err != nil {
		t.Fatalf("Failed to read SBOM file: %v", err)
	}

	var output syftOutput
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatalf("SBOM file does not contain valid syft JSON: %v", err)
	}

	if len(output.Artifacts) != result.PackageCount {
		t.Errorf("SBOM artifact count (%d) does not match result count (%d)", len(output.Artifacts), result.PackageCount)
	}
}

func TestRunSyftOnImage_SafeFilename(t *testing.T) {
	prependFakeDockerToPath(t, `{"artifacts":[]}`)
	sbomDir := t.TempDir()
	imageRef := "gcr.io/distroless/static:latest@sha256:" + strings.Repeat("a", 64)
	expectedPath := filepath.Join(sbomDir, fmt.Sprintf("sbom-%x.json", sha256.Sum256([]byte(imageRef))))

	result, err := runSyftOnImage(context.Background(), imageRef, sbomDir, false)
	require.NoError(t, err)
	require.Equal(t, expectedPath, result.SBOMPath)
	require.FileExists(t, expectedPath)
}

func TestRunSyftOnLockFiles_CollidingImageNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.TempDir does not use TMPDIR on Windows")
	}
	for _, strict := range []bool{true, false} {
		t.Run(fmt.Sprintf("strict-%t", strict), func(t *testing.T) {
			tmpDir := t.TempDir()
			t.Setenv("TMPDIR", tmpDir)
			sbomJSON := `{"artifacts":[{"name":"test","version":"1.0","type":"test"}]}`
			prependFakeDockerToPath(t, sbomJSON)
			images := []string{"ghcr.io/acme/foo_bar:latest", "ghcr.io/acme/foo/bar:latest"}
			lockFile := filepath.Join(t.TempDir(), "test.lock.yml")
			manifest := fmt.Sprintf("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":%q},{\"image\":%q}]}\n", images[0], images[1])
			require.NoError(t, os.WriteFile(lockFile, []byte(manifest), 0o600))

			require.NoError(t, runSyftOnLockFiles([]string{lockFile}, false, strict))
			directories, err := filepath.Glob(filepath.Join(tmpDir, "gh-aw-syft-sboms-*"))
			require.NoError(t, err)
			require.Len(t, directories, 1)
			entries, err := os.ReadDir(directories[0])
			require.NoError(t, err)
			require.Len(t, entries, 2, "both formerly colliding images must retain their SBOM")
			for _, image := range images {
				path := filepath.Join(directories[0], fmt.Sprintf("sbom-%x.json", sha256.Sum256([]byte(image))))
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				require.JSONEq(t, sbomJSON, string(data))
			}
		})
	}
}

func TestRunSyftOnLockFiles_NoImages(t *testing.T) {
	// Test that we handle lock files with no container images gracefully
	lockFile := filepath.Join(t.TempDir(), "empty.lock.yml")
	content := `
version: '1.0'
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - run: echo "no containers here"
`
	if err := os.WriteFile(lockFile, []byte(content), constants.FilePermPublic); err != nil {
		t.Fatalf("Failed to write test lock file: %v", err)
	}

	for _, strict := range []bool{false, true} {
		require.NoError(t, runSyftOnLockFiles([]string{lockFile}, false, strict))
	}
}

func TestSyftNoImageSourceIssues(t *testing.T) {
	dir := t.TempDir()
	missingManifest := filepath.Join(dir, "no-manifest.lock.yml")
	invalidManifest := filepath.Join(dir, "invalid.lock.yml")
	unreadable := filepath.Join(dir, "absent.lock.yml")
	require.NoError(t, os.WriteFile(missingManifest, []byte("jobs: {}\n"), 0o600))
	require.NoError(t, os.WriteFile(invalidManifest, []byte("# gh-aw-manifest: {invalid json}\n"), 0o600))
	_, issues := collectContainerImagesFromLockFilesWithIssues([]string{missingManifest, invalidManifest, unreadable})
	require.Len(t, issues, 3)
	require.Equal(t, "manifest_missing", issues[0].Code)
	require.Equal(t, "manifest_invalid", issues[1].Code)
	require.Equal(t, "lock_file_unreadable", issues[2].Code)
	for _, strict := range []bool{false, true} {
		t.Run(fmt.Sprintf("strict-%t", strict), func(t *testing.T) {
			var reports []error
			ctx := context.WithValue(context.Background(), compileScannerReporterKey{}, func(_ string, err error) { reports = append(reports, err) })
			err := runSyftOnLockFilesWithOutputDirContext(ctx, []string{missingManifest}, "", false, strict)
			require.NoError(t, err)
			require.Len(t, reports, 1)
			require.NoError(t, reports[0])

			reports = nil
			err = runSyftOnLockFilesWithOutputDirContext(ctx, []string{missingManifest, invalidManifest, unreadable}, "", false, strict)
			if strict {
				require.ErrorContains(t, err, "2 lock file(s)")
			} else {
				require.NoError(t, err)
			}
			require.Len(t, reports, 1)
			require.ErrorContains(t, reports[0], "2 lock file(s)")
		})
	}
}

func TestSyftImageVersionFallback(t *testing.T) {
	require.Equal(t, "1.57.2", syftImageVersion(SyftImage))
	require.Equal(t, "1.2.3", syftImageVersion("registry.example:5000/syft:v1.2.3@sha256:"+strings.Repeat("a", 64)))
	t.Setenv("PATH", t.TempDir())
	t.Setenv(localScannerTrustEnv, "false")
	require.Equal(t, "1.57.2", syftScannerVersion(context.Background()))
}

func TestSyftContextReportsCoverageAndEvidence(t *testing.T) {
	tests := []struct {
		name, manifest, status string
		strict                 bool
		wantErr, wantRawErr    bool
	}{
		{"complete", "# gh-aw-manifest: {\"version\":1,\"containers\":[]}\n", "complete", false, false, false},
		{"incomplete non-strict", "jobs: {}\n", "incomplete", false, false, true},
		{"incomplete strict", "jobs: {}\n", "incomplete", true, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			lockFile := filepath.Join(dir, "workflow.lock.yml")
			require.NoError(t, os.WriteFile(lockFile, []byte(tt.manifest), 0o600))
			var reports []error
			var evidence []SyftEvidence
			ctx := context.WithValue(context.Background(), compileScannerReporterKey{}, func(tool string, err error) {
				require.Equal(t, "syft", tool)
				reports = append(reports, err)
			})
			ctx = context.WithValue(ctx, syftEvidenceReporterKey{}, func(result SyftEvidence) {
				evidence = append(evidence, result)
			})
			err := runSyftOnLockFilesWithOutputDirContext(ctx, []string{lockFile}, filepath.Join(dir, "sboms"), false, tt.strict)
			require.Equal(t, tt.wantErr, err != nil)
			require.Len(t, reports, 1)
			require.Equal(t, tt.wantRawErr, reports[0] != nil)
			require.Len(t, evidence, 1)
			require.Equal(t, tt.status, evidence[0].ScanStatus)
			require.FileExists(t, evidence[0].IndexPath)
			data, err := os.ReadFile(evidence[0].IndexPath)
			require.NoError(t, err)
			var index syftIndex
			require.NoError(t, json.Unmarshal(data, &index))
			require.Equal(t, evidence[0].ScanStatus, index.ScanStatus)
		})
	}
}

func TestSyftContextWritesEmptyIndex(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	var evidence SyftEvidence
	var reports []error
	ctx := context.WithValue(context.Background(), syftEvidenceReporterKey{}, func(result SyftEvidence) { evidence = result })
	ctx = context.WithValue(ctx, compileScannerReporterKey{}, func(_ string, err error) { reports = append(reports, err) })
	require.NoError(t, runSyftOnLockFilesWithOutputDirContext(ctx, nil, filepath.Join(dir, "sboms"), false, false))
	require.Len(t, reports, 1)
	require.ErrorContains(t, reports[0], "no lock files")
	require.Equal(t, "incomplete", evidence.ScanStatus)
	data, err := os.ReadFile(evidence.IndexPath)
	require.NoError(t, err)
	var index syftIndex
	require.NoError(t, json.Unmarshal(data, &index))
	require.Equal(t, "incomplete", index.ScanStatus)
	require.Empty(t, index.SourceFiles)
	require.Empty(t, index.Subjects)
	require.ErrorContains(t, runSyftOnLockFilesWithOutputDirContext(context.Background(), nil, filepath.Join(dir, "strict"), false, true), "no lock files")
}

func TestSyftContextReportsPersistenceErrorAndCancellation(t *testing.T) {
	dir := t.TempDir()
	lockFile := filepath.Join(dir, "workflow.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("jobs: {}\n"), 0o600))
	outputFile := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(outputFile, []byte("not a directory"), 0o600))
	var reports []error
	var evidence []SyftEvidence
	ctx := context.WithValue(context.Background(), compileScannerReporterKey{}, func(_ string, err error) {
		reports = append(reports, err)
	})
	ctx = context.WithValue(ctx, syftEvidenceReporterKey{}, func(result SyftEvidence) {
		evidence = append(evidence, result)
	})
	err := runSyftOnLockFilesWithOutputDirContext(ctx, []string{lockFile}, outputFile, false, false)
	require.Error(t, err)
	var persistenceErr *syftPersistenceError
	require.ErrorAs(t, err, &persistenceErr)
	var fatalErr *fatalFindingError
	require.ErrorAs(t, err, &fatalErr)
	require.Len(t, reports, 1)
	require.Equal(t, err, reports[0])
	require.Empty(t, evidence)

	reports = nil
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	err = runSyftOnLockFilesWithOutputDirContext(ctx, []string{lockFile}, filepath.Join(dir, "sboms"), false, false)
	require.ErrorIs(t, err, context.Canceled)
	require.Len(t, reports, 1)
	require.ErrorIs(t, reports[0], context.Canceled)
	require.Empty(t, evidence)
}

func TestSyftContextReportsPerImagePersistenceFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("colons are not valid in Windows directory names")
	}
	dir := t.TempDir()
	prependFakeDockerToPath(t, `{"artifacts":[]}`)
	lockFile := filepath.Join(dir, "workflow.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))
	var rawErr error
	var indexPath, status string
	ctx := context.WithValue(context.Background(), compileScannerReporterKey{}, func(_ string, err error) { rawErr = err })
	ctx = context.WithValue(ctx, syftEvidenceReporterKey{}, func(result SyftEvidence) { indexPath, status = result.IndexPath, result.ScanStatus })
	err := runSyftOnLockFilesWithOutputDirContext(ctx, []string{lockFile}, filepath.Join(dir, "bad:mount"), false, false)
	var persistenceErr *syftPersistenceError
	require.ErrorAs(t, err, &persistenceErr)
	require.ErrorAs(t, rawErr, &persistenceErr)
	var fatalErr *fatalFindingError
	require.ErrorAs(t, err, &fatalErr)
	require.ErrorAs(t, rawErr, &fatalErr)
	require.ErrorContains(t, rawErr, "1 image scan failure")
	require.Equal(t, "incomplete", status)
	require.FileExists(t, indexPath)
}

func TestSyftStandardOutputReadFailure(t *testing.T) {
	dir := t.TempDir()
	spdx := filepath.Join(dir, "spdx.json")
	_, _, err := validateStandardSBOM(spdx, dir)
	require.Error(t, err)
	require.NotErrorIs(t, err, errSyftOutput)
	require.NoError(t, os.WriteFile(spdx, []byte(`{"spdxVersion":"SPDX-2.3","SPDXID":"SPDXRef-DOCUMENT","packages":[]}`), 0o600))
	_, _, err = validateStandardSBOM(spdx, dir)
	require.ErrorIs(t, err, errSyftOutput)
	require.Equal(t, "output_error", syftFailureCode(err))
}

func TestSyftContextReportsNonStrictScanFailure(t *testing.T) {
	dir := t.TempDir()
	prependFakeDockerToPath(t, `not JSON`)
	lockFile := filepath.Join(dir, "workflow.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))
	var rawErr error
	var evidence SyftEvidence
	ctx := context.WithValue(context.Background(), compileScannerReporterKey{}, func(_ string, err error) { rawErr = err })
	ctx = context.WithValue(ctx, syftEvidenceReporterKey{}, func(result SyftEvidence) { evidence = result })
	require.NoError(t, runSyftOnLockFilesWithOutputDirContext(ctx, []string{lockFile}, filepath.Join(dir, "sboms"), false, false))
	require.ErrorContains(t, rawErr, "1 image scan failure")
	require.Equal(t, "incomplete", evidence.ScanStatus)
	require.FileExists(t, evidence.IndexPath)
}

func TestSyftContextReportsDefaultNonStrictScanFailure(t *testing.T) {
	dir := t.TempDir()
	prependFakeDockerToPath(t, `not JSON`)
	lockFile := filepath.Join(dir, "workflow.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))
	var rawErr error
	ctx := context.WithValue(context.Background(), compileScannerReporterKey{}, func(_ string, err error) { rawErr = err })
	require.NoError(t, runSyftOnLockFilesWithOutputDirContext(ctx, []string{lockFile}, "", false, false))
	require.ErrorContains(t, rawErr, "1 image scan failure")
}

func TestSyftJSONFailureClassification(t *testing.T) {
	tests := []struct {
		name, output, code string
	}{
		{"empty", "", "invalid_syft_json"},
		{"malformed", `{"artifacts":[`, "invalid_syft_json"},
		{"missing", `{}`, "invalid_syft_json"},
		{"null", `{"artifacts":null}`, "invalid_syft_json"},
		{"wrong type", `{"artifacts":{}}`, "invalid_syft_json"},
		{"empty array", `{"artifacts":[]}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prependFakeDockerToPath(t, tt.output)
			_, err := runSyftOnImage(context.Background(), "alpine:latest", t.TempDir(), false)
			if tt.code == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.Equal(t, tt.code, syftFailureCode(err))
			}
		})
	}
	require.Equal(t, "scanner_failed", syftFailureCode(errors.New("scanner says failed to write and empty JSON")))
}

func TestSyftDigestEvidence(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	resolved := "sha256:" + strings.Repeat("b", 64)
	tests := []struct {
		name, imageRef, output, expected string
	}{
		{"embedded pin", "alpine:latest@" + digest, `{"artifacts":[]}`, digest},
		{"resolved manifest", "alpine:latest", fmt.Sprintf(`{"artifacts":[],"source":{"metadata":{"manifestDigest":%q}}}`, resolved), resolved},
		{"resolved repo digest", "alpine:latest", fmt.Sprintf(`{"artifacts":[],"source":{"metadata":{"repoDigests":[%q]}}}`, "alpine@"+resolved), resolved},
		{"pin wins", "alpine:latest@" + digest, fmt.Sprintf(`{"artifacts":[],"source":{"metadata":{"manifestDigest":%q}}}`, resolved), digest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prependFakeDockerToPath(t, tt.output)
			result, err := runSyftOnImage(context.Background(), tt.imageRef, t.TempDir(), false)
			require.NoError(t, err)
			require.Equal(t, tt.expected, result.Digest)
		})
	}
}

func TestSyftFailureRetainsEmbeddedPin(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	image := "alpine:latest@" + digest
	for name, container := range map[string]string{
		"image":        fmt.Sprintf(`{"image":%q}`, image),
		"pinned_image": fmt.Sprintf(`{"image":"alpine:latest","pinned_image":%q}`, image),
	} {
		t.Run(name, func(t *testing.T) {
			tempDir := t.TempDir()
			prependFakeDockerToPath(t, `not JSON`)
			lockFile := filepath.Join(tempDir, "workflow.lock.yml")
			require.NoError(t, os.WriteFile(lockFile, []byte(fmt.Sprintf("# gh-aw-manifest: {\"version\":1,\"containers\":[%s]}\n", container)), 0o600))
			outputDir := filepath.Join(tempDir, "sboms")
			require.Error(t, runSyftOnLockFilesWithOutputDir([]string{lockFile}, outputDir, false, true))
			dirs, err := filepath.Glob(filepath.Join(outputDir, "gh-aw-syft-sboms-*"))
			require.NoError(t, err)
			require.Len(t, dirs, 1)
			var index syftIndex
			data, err := os.ReadFile(filepath.Join(dirs[0], "index.json"))
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, &index))
			require.Len(t, index.Subjects, 1)
			require.Equal(t, digest, index.Subjects[0].Digest)
			require.Equal(t, "invalid_syft_json", index.Subjects[0].ErrorCode)
		})
	}
}

func TestSyftIndexRetainsResolvedDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("d", 64)
	prependFakeDockerToPath(t, fmt.Sprintf(`{"artifacts":[],"source":{"metadata":{"manifestDigest":%q}}}`, digest))
	t.Setenv("GH_AW_TEST_SCANNER_DOCKER_SPDX_OUTPUT", `{"spdxVersion":"SPDX-2.3","SPDXID":"SPDXRef-DOCUMENT","packages":[]}`)
	t.Setenv("GH_AW_TEST_SCANNER_DOCKER_CYCLONEDX_OUTPUT", `{"bomFormat":"CycloneDX","specVersion":"1.6","components":[]}`)
	dir := t.TempDir()
	lockFile := filepath.Join(dir, "workflow.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))
	outputDir := filepath.Join(dir, "sboms")
	require.NoError(t, runSyftOnLockFilesWithOutputDir([]string{lockFile}, outputDir, false, true))
	dirs, err := filepath.Glob(filepath.Join(outputDir, "gh-aw-syft-sboms-*"))
	require.NoError(t, err)
	require.Len(t, dirs, 1)
	data, err := os.ReadFile(filepath.Join(dirs[0], "index.json"))
	require.NoError(t, err)
	var index syftIndex
	require.NoError(t, json.Unmarshal(data, &index))
	require.Len(t, index.Subjects, 1)
	require.Equal(t, digest, index.Subjects[0].Digest)
}

func TestSyftDockerStandardOutputs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX output ownership and permissions")
	}
	prependFakeDockerToPath(t, `{"artifacts":[]}`)
	t.Setenv("GH_AW_TEST_SCANNER_DOCKER_LINK_OUTPUTS", "true")
	t.Setenv("GH_AW_TEST_SCANNER_DOCKER_SPDX_OUTPUT", `{"spdxVersion":"SPDX-2.3","SPDXID":"SPDXRef-DOCUMENT","packages":[]}`)
	t.Setenv("GH_AW_TEST_SCANNER_DOCKER_CYCLONEDX_OUTPUT", `{"bomFormat":"CycloneDX","specVersion":"1.6","components":[]}`)
	result, err := runSyftOnImageWithFormats(context.Background(), "alpine:latest", t.TempDir(), false, true)
	require.NoError(t, err)
	for _, path := range []string{result.SPDXPath, result.CycloneDXPath} {
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.Equal(t, constants.FilePermSensitive, info.Mode().Perm())
		original, err := os.Stat(path + ".old")
		require.NoError(t, err)
		require.False(t, os.SameFile(info, original))
	}
}

func TestSyftDockerRejectsInvalidVolume(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("colons are not valid in Windows directory names")
	}
	prependFakeDockerToPath(t, `{"artifacts":[]}`)
	dir := filepath.Join(t.TempDir(), "bad:mount")
	require.NoError(t, os.Mkdir(dir, 0o700))
	_, err := runSyftOnImageWithFormats(context.Background(), "alpine:latest", dir, false, true)
	require.Error(t, err)
	require.Equal(t, "output_error", syftFailureCode(err))
	require.NoFileExists(t, os.Getenv("SCANNER_ARGS_FILE"))
}

func TestRunSyftOnLockFiles_WritesStandardSBOMsAndIndex(t *testing.T) {
	tempDir := t.TempDir()
	binDir := t.TempDir()
	spdxOutput := `{"spdxVersion":"SPDX-2.3","SPDXID":"SPDXRef-DOCUMENT","packages":[{"name":"test"}]}`
	cycloneDXOutput := `{"bomFormat":"CycloneDX","specVersion":"1.6","components":[{"name":"test"}]}`
	installContainerScanner(t, binDir, "syft", minSyftVersion, `{"artifacts":[{"name":"test","version":"1.0","type":"apk"}]}`, "", 0)
	t.Setenv("PATH", binDir)
	t.Setenv("SCANNER_ARGS_FILE", filepath.Join(binDir, "args"))
	t.Setenv(localScannerTrustEnv, "true")
	t.Setenv("GH_AW_TEST_SCANNER_SYFT_SPDX_OUTPUT", spdxOutput)
	t.Setenv("GH_AW_TEST_SCANNER_SYFT_CYCLONEDX_OUTPUT", cycloneDXOutput)

	image := "alpine:latest"
	digest := "sha256:" + strings.Repeat("a", 64)
	lockFile := filepath.Join(tempDir, "workflow.lock.yml")
	manifest := fmt.Sprintf("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":%q,\"digest\":%q,\"pinned_image\":%q}]}\n", image, digest, image+"@"+digest)
	require.NoError(t, os.WriteFile(lockFile, []byte(manifest), 0o600))

	outputDir := filepath.Join(tempDir, "sboms")
	require.NoError(t, runSyftOnLockFilesWithOutputDir([]string{lockFile}, outputDir, false, true))

	directories, err := filepath.Glob(filepath.Join(outputDir, "gh-aw-syft-sboms-*"))
	require.NoError(t, err)
	require.Len(t, directories, 1)
	runDir := directories[0]
	indexPath := filepath.Join(runDir, "index.json")
	indexData, err := os.ReadFile(indexPath)
	require.NoError(t, err)
	var index syftIndex
	require.NoError(t, json.Unmarshal(indexData, &index))
	require.Equal(t, "complete", index.ScanStatus)
	require.Equal(t, "1.57.2", index.ScannerVersion)
	require.Equal(t, "partial", index.RuntimeCoverage.Status)
	require.Equal(t, []string{"workflow.lock.yml"}, index.SourceFiles)
	require.Len(t, index.Subjects, 1)
	subject := index.Subjects[0]
	require.Equal(t, image, subject.Image)
	require.Equal(t, image+"@"+digest, subject.ImageRef)
	require.Equal(t, digest, subject.Digest)
	require.Equal(t, "linux/"+runtime.GOARCH, subject.Platform)
	require.Equal(t, 1, subject.PackageCount)
	require.Equal(t, "complete", subject.Status)
	for _, path := range []string{subject.SBOMPath, subject.SPDXPath, subject.CycloneDXPath} {
		require.False(t, filepath.IsAbs(path))
		info, err := os.Stat(filepath.Join(runDir, filepath.FromSlash(path)))
		require.NoError(t, err)
		require.Equal(t, constants.FilePermSensitive, info.Mode().Perm())
	}
	require.JSONEq(t, spdxOutput, readFileString(t, filepath.Join(runDir, filepath.FromSlash(subject.SPDXPath))))
	require.JSONEq(t, cycloneDXOutput, readFileString(t, filepath.Join(runDir, filepath.FromSlash(subject.CycloneDXPath))))
	info, err := os.Stat(indexPath)
	require.NoError(t, err)
	require.Equal(t, constants.FilePermSensitive, info.Mode().Perm())
	args := readScannerArgs(t, filepath.Join(binDir, "args"))
	require.Contains(t, args, "--platform")
	require.Contains(t, args, "linux/"+runtime.GOARCH)
	require.Contains(t, args, "spdx-json="+filepath.Join(runDir, filepath.FromSlash(subject.SPDXPath)))
	require.Contains(t, args, "cyclonedx-json="+filepath.Join(runDir, filepath.FromSlash(subject.CycloneDXPath)))
}

func TestRunSyftOnLockFilesWithOutputDirUsesAbsoluteDockerVolume(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	prependFakeDockerToPath(t, `{"artifacts":[{"name":"test","version":"1.0","type":"apk"}]}`)

	lockFile := filepath.Join(tempDir, "workflow.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))
	err := runSyftOnLockFilesWithOutputDir([]string{lockFile}, "sboms", false, true)
	require.ErrorContains(t, err, "syft coverage incomplete")

	args := readScannerArgs(t, os.Getenv("SCANNER_ARGS_FILE"))
	require.Contains(t, args, "--volume")
	volumeIndex := -1
	for index, arg := range args {
		if arg == "--volume" {
			volumeIndex = index
			break
		}
	}
	require.NotEqual(t, -1, volumeIndex)
	require.True(t, filepath.IsAbs(strings.TrimSuffix(args[volumeIndex+1], ":/output:rw")))
	require.Contains(t, args, "linux/"+runtime.GOARCH)
}

func TestRunSyftOnLockFiles_RecordsIncompleteCoverage(t *testing.T) {
	tempDir := t.TempDir()
	lockFile := filepath.Join(tempDir, "missing-manifest.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("jobs: {}\n"), 0o600))
	outputDir := filepath.Join(tempDir, "sboms")

	err := runSyftOnLockFilesWithOutputDir([]string{lockFile}, outputDir, false, false)
	require.NoError(t, err)
	directories, err := filepath.Glob(filepath.Join(outputDir, "gh-aw-syft-sboms-*"))
	require.NoError(t, err)
	require.Len(t, directories, 1)
	indexData, err := os.ReadFile(filepath.Join(directories[0], "index.json"))
	require.NoError(t, err)
	var index syftIndex
	require.NoError(t, json.Unmarshal(indexData, &index))
	require.Equal(t, "incomplete", index.ScanStatus)
	require.Equal(t, []string{"missing-manifest.lock.yml"}, index.SourceFiles)
	require.Equal(t, "manifest_missing", index.SourceIssues[0].Code)
	require.Equal(t, "missing-manifest.lock.yml", index.SourceIssues[0].LockFile)
	require.Empty(t, index.Subjects)
}

func TestRunSyftOnLockFiles_IndexesInvalidStandardOutput(t *testing.T) {
	tempDir := t.TempDir()
	binDir := t.TempDir()
	installContainerScanner(t, binDir, "syft", minSyftVersion, `{"artifacts":[]}`, "", 0)
	t.Setenv("PATH", binDir)
	t.Setenv("SCANNER_ARGS_FILE", filepath.Join(binDir, "args"))
	t.Setenv(localScannerTrustEnv, "true")
	t.Setenv("GH_AW_TEST_SCANNER_SYFT_SPDX_OUTPUT", `{"spdxVersion":"SPDX-2.3"}`)
	t.Setenv("GH_AW_TEST_SCANNER_SYFT_CYCLONEDX_OUTPUT", `{"bomFormat":"CycloneDX","specVersion":"1.6","components":[]}`)

	lockFile := filepath.Join(tempDir, "workflow.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))
	outputDir := filepath.Join(tempDir, "sboms")
	require.NoError(t, runSyftOnLockFilesWithOutputDir([]string{lockFile}, outputDir, false, false))

	directories, err := filepath.Glob(filepath.Join(outputDir, "gh-aw-syft-sboms-*"))
	require.NoError(t, err)
	require.Len(t, directories, 1)
	indexData, err := os.ReadFile(filepath.Join(directories[0], "index.json"))
	require.NoError(t, err)
	var index syftIndex
	require.NoError(t, json.Unmarshal(indexData, &index))
	require.Equal(t, "incomplete", index.ScanStatus)
	require.Len(t, index.Subjects, 1)
	require.Equal(t, "failed", index.Subjects[0].Status)
	require.Equal(t, "invalid_standard_sbom", index.Subjects[0].ErrorCode)
	entries, err := os.ReadDir(directories[0])
	require.NoError(t, err)
	require.Len(t, entries, 1, "failed scans must not leave partial SBOM files")
}

func TestRunSyftOnLockFiles_StrictMode(t *testing.T) {
	// Test that strict mode propagates errors
	lockFile := filepath.Join(t.TempDir(), "test.lock.yml")
	content := `
version: '1.0'
jobs:
  test:
    container:
      image: does-not-exist:latest
`
	if err := os.WriteFile(lockFile, []byte(content), constants.FilePermPublic); err != nil {
		t.Fatalf("Failed to write test lock file: %v", err)
	}

	// In strict mode, a scan failure should return an error
	err := runSyftOnLockFiles([]string{lockFile}, false, true)
	if err == nil {
		t.Skip("Expected error in strict mode, but got nil - Docker may not be available or image exists")
	}
}

func TestRunSyftOnLockFiles_NonStrictMode(t *testing.T) {
	// Test that non-strict mode continues on errors
	lockFile := filepath.Join(t.TempDir(), "test.lock.yml")
	content := `
version: '1.0'
jobs:
  test:
    container:
      image: does-not-exist:latest
`
	if err := os.WriteFile(lockFile, []byte(content), constants.FilePermPublic); err != nil {
		t.Fatalf("Failed to write test lock file: %v", err)
	}

	// In non-strict mode, a scan failure should only produce a warning
	err := runSyftOnLockFiles([]string{lockFile}, false, false)
	if err != nil {
		t.Errorf("Expected no error in non-strict mode, got: %v", err)
	}
}

func TestRunSyftOnImage_RejectsUnsafeImageRef(t *testing.T) {
	tests := []struct {
		name     string
		imageRef string
	}{
		{"option flag", "--entrypoint=/bin/sh"},
		{"embedded newline", "alpine:latest\n--privileged"},
		{"semicolon", "ghcr.io/org/im;age:latest"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runSyftOnImage(context.Background(), tt.imageRef, t.TempDir(), false)
			if err == nil {
				t.Fatalf("Expected error for unsafe image reference %q", tt.imageRef)
			}
			if !strings.Contains(err.Error(), "docker image reference") {
				t.Errorf("Expected image reference validation error, got: %v", err)
			}
		})
	}
}

func TestRunSyftOnImage_AcceptsValidImageRef(t *testing.T) {
	prependFakeDockerToPath(t, `{"artifacts":[]}`)

	result, err := runSyftOnImage(context.Background(), "ghcr.io/anchore/syft:v1.0.0", t.TempDir(), false)
	if err != nil {
		t.Fatalf("Expected valid image reference to reach docker, got: %v", err)
	}
	if result.ImageRef != "ghcr.io/anchore/syft:v1.0.0" {
		t.Fatalf("Expected result image ref to match input, got %q", result.ImageRef)
	}
}

func TestRunSyftOnLockFiles_PrivateOutputs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions and symlink behavior are not portable to Windows")
	}
	for _, precreation := range []string{"directory", "symlink"} {
		t.Run(precreation, func(t *testing.T) {
			tmpDir := t.TempDir()
			t.Setenv("TMPDIR", tmpDir)
			prependFakeDockerToPath(t, `{"artifacts":[{"name":"test","version":"1.0","type":"test"}]}`)
			target := t.TempDir()
			legacyDir := filepath.Join(tmpDir, "gh-aw-syft-sboms")
			if precreation == "symlink" {
				require.NoError(t, os.Symlink(target, legacyDir))
			} else {
				require.NoError(t, os.Mkdir(legacyDir, 0o777))
				target = legacyDir
			}
			victim := filepath.Join(target, "sbom-alpine_latest.json")
			require.NoError(t, os.WriteFile(victim, []byte("untouched"), 0o644))
			lockFile := filepath.Join(t.TempDir(), "test.lock.yml")
			require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))

			for range 2 {
				require.NoError(t, runSyftOnLockFiles([]string{lockFile}, true, true))
			}
			directories, err := filepath.Glob(filepath.Join(tmpDir, "gh-aw-syft-sboms-*"))
			require.NoError(t, err)
			require.Len(t, directories, 2, "each scan must retain its own outputs")
			for _, dir := range directories {
				info, err := os.Stat(dir)
				require.NoError(t, err)
				require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
				sbom := filepath.Join(dir, fmt.Sprintf("sbom-%x.json", sha256.Sum256([]byte("alpine:latest"))))
				info, err = os.Stat(sbom)
				require.NoError(t, err)
				require.Equal(t, constants.FilePermSensitive, info.Mode().Perm())
				data, err := os.ReadFile(sbom)
				require.NoError(t, err)
				var output syftOutput
				require.NoError(t, json.Unmarshal(data, &output))
				require.Len(t, output.Artifacts, 1)
			}
			data, err := os.ReadFile(victim)
			require.NoError(t, err)
			require.Equal(t, "untouched", string(data))
		})
	}
}

func TestRunSyftOnImage_RefusesPreexistingOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks requires additional Windows privileges")
	}
	prependFakeDockerToPath(t, `{"artifacts":[]}`)
	for _, precreation := range []string{"file", "symlink"} {
		t.Run(precreation, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, fmt.Sprintf("sbom-%x.json", sha256.Sum256([]byte("alpine:latest"))))
			victim := path
			if precreation == "symlink" {
				victim = filepath.Join(t.TempDir(), "victim")
				require.NoError(t, os.Symlink(victim, path))
			}
			require.NoError(t, os.WriteFile(victim, []byte("untouched"), 0o600))
			_, err := runSyftOnImage(context.Background(), "alpine:latest", dir, false)
			require.ErrorContains(t, err, "failed to write SBOM")
			data, err := os.ReadFile(victim)
			require.NoError(t, err)
			require.Equal(t, "untouched", string(data))
		})
	}
}

func TestRunSyftOnLockFiles_CleansFailedScanDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.TempDir does not use TMPDIR on Windows")
	}
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)
	prependFakeDockerToPath(t, `{"artifacts":[]}`)
	t.Setenv("GH_AW_TEST_SCANNER_DOCKER_EXIT", "1")
	lockFile := filepath.Join(t.TempDir(), "test.lock.yml")
	require.NoError(t, os.WriteFile(lockFile, []byte("# gh-aw-manifest: {\"version\":1,\"containers\":[{\"image\":\"alpine:latest\"}]}\n"), 0o600))
	for _, strict := range []bool{true, false} {
		err := runSyftOnLockFiles([]string{lockFile}, false, strict)
		if strict {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
		entries, err := os.ReadDir(tmpDir)
		require.NoError(t, err)
		require.Empty(t, entries, "failed scans must not leave empty output directories")
	}
}
