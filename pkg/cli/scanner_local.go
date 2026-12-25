package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"time"

	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
)

var scannerLocalLog = logger.New("cli:scanner_local")

const (
	localScannerTrustEnv = "GH_AW_TRUST_LOCAL_SCANNERS"

	minZizmorVersion     = "1.33.1"
	minPoutineVersion    = "1.1.7"
	minActionlintVersion = "1.7.12"
	minSyftVersion       = "1.58.0"
	minGrypeVersion      = "0.124.0"
	minGrantVersion      = "0.8.1"
)

var scannerVersionPattern = regexp.MustCompile(`(?i)\bv?[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9a-z.-]+)?\b`)
var anchoreVersionPattern = regexp.MustCompile(`(?im)^[ \t]*version:[ \t]*v?[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9a-z.-]+)?[ \t\r]*$`)

// localScannerPath returns a compatible local scanner only when the host
// explicitly trusts local scanners, or empty when Docker should be used instead.
// An unrecognized version is not assumed compatible.
func localScannerPath(ctx context.Context, name string) string {
	if os.Getenv(localScannerTrustEnv) != "true" { //nolint:osgetenvlibrary // This host-only opt-in controls execution of local binaries.
		return ""
	}

	var minimum string
	switch name {
	case "zizmor":
		minimum = minZizmorVersion
	case "poutine":
		minimum = minPoutineVersion
	case "actionlint":
		minimum = minActionlintVersion
	case "syft":
		minimum = minSyftVersion
	case "grype":
		minimum = minGrypeVersion
	case "grant":
		minimum = minGrantVersion
	default:
		return ""
	}

	path, err := fileutil.ResolveExecutablePath(name)
	if err != nil {
		return ""
	}
	versionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	versionArgs := []string{"--version"}
	switch name {
	case "poutine":
		versionArgs = []string{"version", "--disable-version-check"}
	case "syft", "grype", "grant":
		versionArgs = []string{"version"}
	}
	// Parse stdout only: update notices or warnings on stderr can contain a
	// version-like string that would otherwise satisfy the minimum-version gate.
	output, _, err := runCommandSeparateStreams(exec.CommandContext(versionCtx, path, versionArgs...))
	if err != nil {
		scannerLocalLog.Printf("Local %s version check failed: %v", name, err)
		return ""
	}
	versionOutput := string(bytes.TrimSpace(output))
	if name == "syft" || name == "grype" || name == "grant" {
		versionOutput = anchoreVersionPattern.FindString(versionOutput)
	}
	version := scannerVersionPattern.FindString(versionOutput)
	if !semverutil.IsValid(version) || semverutil.Compare(version, minimum) < 0 {
		return ""
	}
	return path
}

func validateLocalScannerPolicyFile(filename string) (string, error) {
	path, err := fileutil.ValidateAbsolutePath(filename)
	if err != nil {
		return "", err
	}
	if err := validateExecArgument(path); err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("failed to stat %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", path)
	}
	return path, nil
}
