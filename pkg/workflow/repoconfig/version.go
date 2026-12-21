package repoconfig

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/semverutil"
)

// ErrCompilerVersion identifies a repository requirement that must stop CLI startup.
var ErrCompilerVersion = errors.New(RepoConfigFileName + ": gh_aw_version")

var compilerComparison = regexp.MustCompile(`^(>=|<=|>|<|=)?\s*([^,\s]+)(?:\s*,\s*|\s+|$)`)

// CheckCompilerVersion validates the range and enforces it for a non-nil version.
func CheckCompilerVersion(constraint string, version *string) error {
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
		if version != nil && !semverutil.MatchesVersionComparison(current, parts[1], parts[2]) {
			matches = false
		}
	}
	if version != nil && (!semverutil.IsValid(current) || !matches) {
		return fmt.Errorf("gh aw %q does not satisfy %q. Install a compatible release, use --ignore-gh-aw-version once, or run gh aw --update-gh-aw-version to change the requirement: %w", *version, constraint, ErrCompilerVersion)
	}
	return nil
}
