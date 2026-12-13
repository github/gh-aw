//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/stretchr/testify/require"
)

func TestParseSkillRefSpec_DelegatesToSlice(t *testing.T) {
	for _, spec := range []string{
		"./skills/my-skill",
		"${{ github.sha }}",
		" githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de6 ",
	} {
		want := skills.ParseSpec(spec)
		got := parseSkillRefSpec(spec)
		require.Equal(t, parsedSkillRefSpec{
			trimmed:      want.Trimmed,
			repoPath:     want.RepoPath,
			ref:          want.Ref,
			isLocal:      want.IsLocal,
			isExpression: want.IsExpression,
			isRemote:     want.IsRemote,
			isFullSHA:    want.IsFullSHA,
		}, got)
	}
}
