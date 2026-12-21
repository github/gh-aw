//go:build !integration

package safeoutputs

import (
	"maps"
	"reflect"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestComputePermissionsForSafeOutputs_StagedReads(t *testing.T) {
	handlers := []struct {
		key         string
		unfiltered  map[permission.PermissionScope]permission.PermissionLevel
		filterScope permission.PermissionScope
	}{
		{key: "add-labels", filterScope: permission.PermissionIssues},
		{key: "remove-labels", filterScope: permission.PermissionIssues},
		{key: "update-issue", filterScope: permission.PermissionIssues},
		{key: "update-pull-request", filterScope: permission.PermissionIssues},
		{key: "assign-to-agent", filterScope: permission.PermissionIssues},
		{key: "assign-to-user", filterScope: permission.PermissionIssues},
		{key: "unassign-from-user", filterScope: permission.PermissionIssues},
		{key: "assign-milestone", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}},
		{key: "add-reviewer", filterScope: permission.PermissionIssues},
		{key: "create-pull-request-review-comment", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionPullRequests: permission.PermissionRead}, filterScope: permission.PermissionIssues},
		{key: "reply-to-pull-request-review-comment", filterScope: permission.PermissionIssues},
		{key: "dismiss-pull-request-review", filterScope: permission.PermissionIssues},
		{key: "submit-pull-request-review", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionPullRequests: permission.PermissionRead}, filterScope: permission.PermissionIssues},
		{key: "set-issue-type", filterScope: permission.PermissionIssues},
		{key: "set-issue-status", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}},
		{key: "set-issue-field", filterScope: permission.PermissionIssues},
		{key: "close-issue", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}},
		{key: "link-sub-issue", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}},
		{key: "replace-label", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}},
		{key: "close-pull-request", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionPullRequests: permission.PermissionRead}},
		{key: "close-discussion", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionDiscussions: permission.PermissionRead}},
		{key: "create-discussion", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionDiscussions: permission.PermissionRead}},
		{key: "create-project-status-update", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionOrganizationProj: permission.PermissionRead}},
		{key: "add-comment", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead}, filterScope: permission.PermissionIssues},
		{key: "hide-comment", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionIssues: permission.PermissionRead, permission.PermissionPullRequests: permission.PermissionRead}},
		{key: "resolve-pull-request-review-thread", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionPullRequests: permission.PermissionRead}, filterScope: permission.PermissionIssues},
		{key: "mark-pull-request-as-ready-for-review", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{permission.PermissionPullRequests: permission.PermissionRead}, filterScope: permission.PermissionIssues},
		{key: "approve-workflow-run"},
		{key: "merge-pull-request", unfiltered: map[permission.PermissionScope]permission.PermissionLevel{
			permission.PermissionPullRequests: permission.PermissionRead, permission.PermissionContents: permission.PermissionRead, permission.PermissionChecks: permission.PermissionRead, permission.PermissionAdministration: permission.PermissionRead,
		}},
	}
	filters := []struct {
		name   string
		config map[string]any
	}{
		{name: "no filters", config: map[string]any{}},
		{name: "required labels", config: map[string]any{"required-labels": []any{"needs-triage"}}},
		{name: "required title prefix", config: map[string]any{"required-title-prefix": "[triage]"}},
		{name: "required author", config: map[string]any{"required-author": "workflow-bot"}},
	}
	for _, handler := range handlers {
		for _, filter := range filters {
			for _, globalStaged := range []bool{true, false} {
				staging := "per-handler staged"
				if globalStaged {
					staging = "globally staged"
				}
				t.Run(handler.key+"/"+filter.name+"/"+staging, func(t *testing.T) {
					safeOutputs := SafeOutputsConfigFromKeys([]string{handler.key})
					descriptor, ok := getSafeOutputHandlerByKey(handler.key)
					require.True(t, ok)
					field := reflect.ValueOf(safeOutputs).Elem().FieldByName(descriptor.StructField)
					require.True(t, field.IsValid())
					require.False(t, field.IsNil())
					if globalStaged {
						safeOutputs.Staged = new(model.TemplatableBool("true"))
					} else {
						field.Elem().FieldByName("Staged").Set(reflect.ValueOf(new(model.TemplatableBool("true"))))
					}
					filterConfigured := false
					if labels := field.Elem().FieldByName("RequiredLabels"); labels.IsValid() && filter.config["required-labels"] != nil {
						labels.Set(reflect.ValueOf([]string{"needs-triage"}))
						filterConfigured = true
					}
					if title := field.Elem().FieldByName("RequiredTitlePrefix"); title.IsValid() && filter.config["required-title-prefix"] != nil {
						title.SetString("[triage]")
						filterConfigured = true
					}
					if author := field.Elem().FieldByName("RequiredAuthor"); author.IsValid() && filter.config["required-author"] != nil {
						author.SetString("workflow-bot")
						filterConfigured = true
					}
					expected := map[permission.PermissionScope]permission.PermissionLevel{}
					maps.Copy(expected, handler.unfiltered)
					if filterConfigured && handler.filterScope != "" {
						expected[handler.filterScope] = permission.PermissionRead
					}
					permissions := ComputePermissionsForSafeOutputs(safeOutputs)
					assert.Equal(t, expected, permissions.Permissions)
					appPermissions := descriptor.PermissionBuilder(safeOutputs)
					if len(expected) == 0 {
						assert.Nil(t, appPermissions)
					} else {
						require.NotNil(t, appPermissions)
						assert.Equal(t, expected, appPermissions.Permissions)
					}
				})
			}
		}
	}
}

func TestComputePermissionsForSafeOutputs_StagedAddCommentDiscussionOnly(t *testing.T) {
	for _, globalStaged := range []bool{true, false} {
		safeOutputs := &model.SafeOutputsConfig{
			AddComments: &model.AddCommentsConfig{
				SafeOutputFilterConfig: model.SafeOutputFilterConfig{
					RequiredLabels:      []string{"needs-triage"},
					RequiredTitlePrefix: "[triage]",
				},
				Issues:       new(false),
				PullRequests: new(false),
				Discussions:  new(true),
			},
		}
		if globalStaged {
			safeOutputs.Staged = new(model.TemplatableBool("true"))
		} else {
			safeOutputs.AddComments.Staged = new(model.TemplatableBool("true"))
		}
		assert.Empty(t, ComputePermissionsForSafeOutputs(safeOutputs).Permissions)
		handler, ok := getSafeOutputHandlerByKey("add-comment")
		require.True(t, ok)
		assert.Nil(t, handler.PermissionBuilder(safeOutputs))
	}
}
