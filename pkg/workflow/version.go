package workflow

import (
	"sync"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

var versionLog = logger.New("workflow:version")

// ErrCompilerVersion identifies a repository requirement that must stop CLI startup.
var ErrCompilerVersion = repoconfig.ErrCompilerVersion

// CheckCompilerVersion verifies a proposed repository range against the running CLI.
func CheckCompilerVersion(constraint string) error {
	version := GetVersion()
	return repoconfig.CheckCompilerVersion(constraint, &version)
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
