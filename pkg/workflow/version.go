package workflow

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
)

var versionLog = logger.New("workflow:version")

// ErrCompilerVersion identifies a repository requirement that must stop CLI startup.
var ErrCompilerVersion = errors.New(RepoConfigFileName + ": gh_aw_version")

var compilerComparison = regexp.MustCompile(`^(>=|<=|>|<|=)?\s*([^,\s]+)(?:\s*,\s*|\s+|$)`)

// CheckCompilerVersion verifies a proposed repository range against the running CLI.
func CheckCompilerVersion(constraint string) error {
	version := GetVersion()
	return checkCompilerVersion(constraint, &version)
}

// A nil version validates the range without imposing it on library callers.
func checkCompilerVersion(constraint string, version *string) error {
	if strings.TrimSpace(constraint) == "" {
		return fmt.Errorf("expected a non-empty version range such as %q: %w", ">=1.2.0 <2.0.0", ErrCompilerVersion)
	}
	var current string
	if version != nil {
		current = semverutil.NormalizeGitDescribeSemver(*version)
	}
	matches := true
	for rest := strings.TrimSpace(constraint); rest != ""; {
		parts := compilerComparison.FindStringSubmatch(rest)
		if parts == nil || !semverutil.IsValid(parts[2]) || (len(parts[0]) == len(rest) && strings.HasSuffix(strings.TrimSpace(parts[0]), ",")) {
			return fmt.Errorf("invalid compiler version range %q. Expected comparisons such as %q: %w", constraint, ">=1.2.0 <2.0.0", ErrCompilerVersion)
		}
		rest = rest[len(parts[0]):]
		if version != nil && !matchesVersionComparison(current, parts[1], parts[2]) {
			matches = false
		}
	}
	if version != nil && (!semverutil.IsValid(current) || !matches) {
		return fmt.Errorf("gh aw %q does not satisfy %q. Install a compatible release, use --ignore-gh-aw-version once, or run gh aw --update-gh-aw-version to change the requirement: %w", *version, constraint, ErrCompilerVersion)
	}
	return nil
}

func matchesVersionComparison(version, operator, bound string) bool {
	comparison := semverutil.Compare(version, bound)
	switch operator {
	case ">=":
		return comparison >= 0
	case "<=":
		return comparison <= 0
	case ">":
		return comparison > 0
	case "<":
		return comparison < 0
	case "=", "":
		return comparison == 0
	}
	return false
}

type compilerBuild struct {
	version string
	release bool
}

// CLI defaults are also used by standalone generators without a Compiler.
// A compiler takes one snapshot before applying its constructor options.
var buildMu sync.RWMutex
var compilerVersion = "dev"

// isReleaseBuild indicates whether this binary was built as a release.
// This is set at build time via -X linker flag and used to determine
// if version information should be included in generated workflows.
var isReleaseBuild = false

func defaultCompilerBuild() compilerBuild {
	buildMu.RLock()
	defer buildMu.RUnlock()
	return compilerBuild{version: compilerVersion, release: isReleaseBuild}
}

// SetVersion sets the compiler version. Call once during CLI initialization.
// The version is used in generated workflow headers and as the default version
// for new Compiler instances created via NewCompiler.
func SetVersion(v string) {
	versionLog.Printf("Setting compiler version: %s", v)
	buildMu.Lock()
	defer buildMu.Unlock()
	compilerVersion = v
}

// GetVersion returns the current compiler version.
func GetVersion() string {
	return defaultCompilerBuild().version
}

// SetIsRelease sets whether this binary was built as a release.
func SetIsRelease(release bool) {
	versionLog.Printf("Setting release build flag: %v", release)
	buildMu.Lock()
	defer buildMu.Unlock()
	isReleaseBuild = release
}

// IsRelease returns whether this binary was built as a release.
func IsRelease() bool {
	return defaultCompilerBuild().release
}

// IsReleasedVersion checks if a version string represents a released build.
// It relies on the isReleaseBuild flag set at build time via -X linker flag.
func IsReleasedVersion(version string) bool {
	return IsRelease()
}

// GetCompiledVersionForEmission returns the value to emit as GH_AW_COMPILED_VERSION.
// Release builds keep their concrete release tag; non-release builds normalize to "dev"
// to avoid lock-file churn from ephemeral build metadata.
func GetCompiledVersionForEmission(version string) string {
	return compilerBuild{version: version, release: IsRelease()}.emittedVersion()
}

func (b compilerBuild) emittedVersion() string {
	if !b.release || b.version == "" {
		return "dev"
	}
	return b.version
}
