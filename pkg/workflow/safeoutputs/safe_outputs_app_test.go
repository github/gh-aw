//go:build !integration

package safeoutputs

import (
	"reflect"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
)

func TestGetHandlerGitHubAppRegisteredHandlers(t *testing.T) {
	config := &model.SafeOutputsConfig{}
	configValue := reflect.ValueOf(config).Elem()
	appFieldType := reflect.TypeFor[*model.GitHubAppConfig]()

	for _, handler := range safeOutputHandlers {
		if handler.StructField == "" {
			continue
		}

		field := configValue.FieldByName(handler.StructField)
		if !field.IsValid() || field.Kind() != reflect.Pointer || !field.CanSet() {
			continue
		}

		handlerValue := reflect.New(field.Type().Elem())
		inner := handlerValue.Elem()
		expected := &model.GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key"}

		switch {
		case inner.FieldByName("GitHubApp").IsValid() && inner.FieldByName("GitHubApp").Type() == appFieldType:
			inner.FieldByName("GitHubApp").Set(reflect.ValueOf(expected))
		case inner.FieldByName("BaseSafeOutputConfig").IsValid():
			baseField := inner.FieldByName("BaseSafeOutputConfig")
			appField := baseField.FieldByName("GitHubApp")
			if !appField.IsValid() || appField.Type() != appFieldType {
				continue
			}
			appField.Set(reflect.ValueOf(expected))
		default:
			continue
		}

		field.Set(handlerValue)
		assert.Same(t, expected, GetHandlerGitHubApp(config, handler.StructField), handler.StructField)
		field.Set(reflect.Zero(field.Type()))
	}
}

func TestResolveHandlerGitHubTokenFallbackForHandlersWithoutPerHandlerMinting(t *testing.T) {
	app := &model.GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key"}
	const fallback = "${{ secrets.FALLBACK_TOKEN }}"

	for _, handlerKey := range []string{"missing-tool", "missing-data", "upload-asset", "upload-artifact"} {
		t.Run(handlerKey, func(t *testing.T) {
			assert.Equal(t, fallback, ResolveHandlerGitHubToken(app, handlerKey, fallback))
			assert.Empty(t, ResolveHandlerGitHubToken(app, handlerKey, ""))
		})
	}
}

func TestResolveHandlerGitHubTokenUsesDedicatedMintStepForSupportedHandlers(t *testing.T) {
	app := &model.GitHubAppConfig{AppID: "app-id", PrivateKey: "private-key"}

	assert.Equal(t,
		"${{ steps.report-incomplete-app-token.outputs.token }}",
		ResolveHandlerGitHubToken(app, "report-incomplete", "${{ secrets.FALLBACK_TOKEN }}"),
	)
	assert.Equal(t,
		"${{ steps.close-issue-app-token.outputs.token }}",
		ResolveHandlerGitHubToken(app, "close-issue", "${{ secrets.FALLBACK_TOKEN }}"),
	)
}
