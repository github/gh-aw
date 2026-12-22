package workflowyaml

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSourceJobPermissionCommentsAreScoped(t *testing.T) {
	source := `on:
  # trigger comment
  push:
  # before on permissions
  permissions:
    # on permission
    contents: read # read repo
  steps:
    # unrelated step
jobs:
  first:
    # unrelated job
    runs-on: ubuntu-latest
    # before first permissions
    permissions:
      # first permission
      issues: read
    steps:
      # unrelated step
  second:
    permissions: # custom purpose
      contents: read # second permission
    # not a permission comment
`
	comments, err := permissionCommentSources(source)
	require.NoError(t, err)
	require.Equal(t, "# before on permissions", comments["pre_activation"].key.HeadComment)
	require.Equal(t, "# on permission", permissionCommentEntry(comments["pre_activation"].value, "contents").key.HeadComment)
	require.Equal(t, "# read repo", permissionCommentEntry(comments["pre_activation"].value, "contents").value.LineComment)
	require.Equal(t, "# before first permissions", comments["first"].key.HeadComment)
	require.Equal(t, "# first permission", permissionCommentEntry(comments["first"].value, "issues").key.HeadComment)
	require.Equal(t, "# custom purpose", comments["second"].key.LineComment)
	require.Equal(t, "# second permission", permissionCommentEntry(comments["second"].value, "contents").value.LineComment)
}

func TestSourceJobPermissionCommentsWithWideIndentation(t *testing.T) {
	source := strings.Join([]string{
		"on:",
		"    issues:",
		"        types: [opened]",
		"    # Trigger permissions",
		"    permissions:",
		"        issues: read # Read issue",
		"jobs:",
		"    probe:",
		"        runs-on: ubuntu-latest",
		"        # Job permissions",
		"        permissions:",
		"            # Read source",
		"            contents: read # Checkout",
		"        steps:",
		"            - run: echo ok",
	}, "\n")
	comments, err := permissionCommentSources(source)
	require.NoError(t, err)
	require.Equal(t, "# Trigger permissions", comments["pre_activation"].key.HeadComment)
	require.Equal(t, "# Read issue", permissionCommentEntry(comments["pre_activation"].value, "issues").value.LineComment)
	require.Equal(t, "# Job permissions", comments["probe"].key.HeadComment)
	require.Equal(t, "# Read source", permissionCommentEntry(comments["probe"].value, "contents").key.HeadComment)
	require.Equal(t, "# Checkout", permissionCommentEntry(comments["probe"].value, "contents").value.LineComment)
}
