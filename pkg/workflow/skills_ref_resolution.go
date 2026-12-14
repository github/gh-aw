package workflow

import (
	"fmt"
	"os"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/feature/skills"
)

// resolveFrontmatterSkillRefs pins non-SHA remote skill refs (owner/repo[/path]@ref) to
// their resolved commit SHA at compile time, using the compiler's shared action resolver
// (the same GitHub API/cache infrastructure used to pin "uses:" action references). Refs
// that are already a full 40-character SHA are left untouched. Remote skill entries with
// no ref specified (owner/repo[/path]@) are left unpinned and trigger an advisory warning
// recommending an explicit ref. Local skill paths and GitHub Actions expressions are
// ignored.
func (c *Compiler) resolveFrontmatterSkillRefs(data *WorkflowData, markdownPath string) {
	if data == nil {
		return
	}
	// Dry-run copies can share the original references.
	refs := slices.Clone(data.Slices.Skills.References)
	for i, ref := range refs {
		refs[i].Skill = c.resolveSkillRefSpec(markdownPath, ref.Skill, i)
	}
	data.Slices.Skills.References = refs
}

// resolveSkillRefSpec resolves a single skills[] entry, returning the (possibly
// SHA-pinned) spec to use going forward. It never returns an error: resolution
// failures degrade to a warning and the original, unpinned spec is kept so
// compilation can proceed.
func (c *Compiler) resolveSkillRefSpec(markdownPath, spec string, idx int) string {
	parsed := skills.ParseSpec(spec)
	if !parsed.IsRemote {
		return spec
	}

	if parsed.Ref == "" {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning",
			fmt.Sprintf(
				"skills[%d] %q has no ref pinned; the skill will be installed from the repository's default branch on every run. "+
					"Pin a branch, tag, or commit SHA for reproducible builds, e.g. skills[%d]: \"%s@main\".",
				idx, parsed.Trimmed, idx, parsed.RepoPath)))
		c.IncrementWarningCount()
		return spec
	}

	if parsed.IsFullSHA {
		skillsFrontmatterLog.Printf("skills[%d] %q is already SHA-pinned", idx, parsed.Trimmed)
		return spec
	}

	if c.actionResolver == nil {
		skillsFrontmatterLog.Printf("skills[%d]: no action resolver available, skipping SHA pinning for %q", idx, parsed.Trimmed)
		return spec
	}

	sha, err := c.actionResolver.ResolveSHA(c.requestContext(), parsed.RepoPath, parsed.Ref)
	if err != nil {
		skillsFrontmatterLog.Printf("skills[%d]: failed to resolve ref %q for %q to a SHA: %v", idx, parsed.Ref, parsed.RepoPath, err)
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning",
			fmt.Sprintf(
				"skills[%d]: failed to resolve ref %q for %q to a commit SHA (%v); the workflow will use the unpinned ref as-is.",
				idx, parsed.Ref, parsed.RepoPath, err)))
		c.IncrementWarningCount()
		return spec
	}

	pinned := fmt.Sprintf("%s@%s", parsed.RepoPath, sha)
	skillsFrontmatterLog.Printf("skills[%d]: pinned %q to %q", idx, parsed.Trimmed, pinned)
	return pinned
}
