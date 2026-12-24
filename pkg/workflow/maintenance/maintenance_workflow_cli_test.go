//go:build !integration

package maintenance

import (
	"context"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/workflowyaml"

	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
)

func TestGenerateInstallCLISteps(t *testing.T) {
	t.Run("dev mode generates Setup Go and Build gh-aw steps", func(t *testing.T) {
		result := workflowyaml.SharedSteps(installCLISteps(context.Background(), actionrefs.ActionModeDev, "v1.0.0", "", nil)...)
		if !strings.Contains(result, "Setup Go") {
			t.Errorf("Dev mode should include Setup Go step, got:\n%s", result)
		}
		if !strings.Contains(result, "make build") {
			t.Errorf("Dev mode should include make build step, got:\n%s", result)
		}
		if strings.Contains(result, "setup-cli") {
			t.Errorf("Dev mode should NOT use setup-cli action, got:\n%s", result)
		}
	})

	t.Run("release mode generates setup-cli action step", func(t *testing.T) {
		result := workflowyaml.SharedSteps(installCLISteps(context.Background(), actionrefs.ActionModeRelease, "v1.0.0", "", nil)...)
		if !strings.Contains(result, "github/gh-aw-actions/setup-cli@v1.0.0") {
			t.Errorf("Release mode should use setup-cli action with version, got:\n%s", result)
		}
		if !strings.Contains(result, "version: v1.0.0") {
			t.Errorf("Release mode should pass version to setup-cli, got:\n%s", result)
		}
		if strings.Contains(result, "make build") {
			t.Errorf("Release mode should NOT build from source, got:\n%s", result)
		}
	})

	t.Run("release mode uses actionTag over version", func(t *testing.T) {
		result := workflowyaml.SharedSteps(installCLISteps(context.Background(), actionrefs.ActionModeRelease, "v1.0.0", "v2.0.0", nil)...)
		if !strings.Contains(result, "setup-cli@v2.0.0") {
			t.Errorf("Release mode should use actionTag v2.0.0, got:\n%s", result)
		}
	})

	t.Run("release mode with resolver uses SHA-pinned setup-cli reference", func(t *testing.T) {
		tmpDir := t.TempDir()
		cache := actioncache.NewActionCache(tmpDir)
		cache.Set("github/gh-aw-actions/setup-cli", "v1.0.0", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		resolver := actioncache.NewActionResolver(cache)

		result := workflowyaml.SharedSteps(installCLISteps(context.Background(), actionrefs.ActionModeRelease, "v1.0.0", "", resolver)...)
		expectedRef := "github/gh-aw-actions/setup-cli@aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa # v1.0.0"
		if !strings.Contains(result, expectedRef) {
			t.Errorf("Release mode with resolver should use SHA-pinned setup-cli reference %q, got:\n%s", expectedRef, result)
		}
		// Must not contain the bare mutable tag
		if strings.Contains(result, "setup-cli@v1.0.0") {
			t.Errorf("Release mode with resolver must not use mutable tag setup-cli@v1.0.0, got:\n%s", result)
		}
	})

	t.Run("action mode with resolver uses SHA-pinned setup-cli reference", func(t *testing.T) {
		tmpDir := t.TempDir()
		cache := actioncache.NewActionCache(tmpDir)
		cache.Set("github/gh-aw-actions/setup-cli", "v1.0.0", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
		resolver := actioncache.NewActionResolver(cache)

		result := workflowyaml.SharedSteps(installCLISteps(context.Background(), actionrefs.ActionModeAction, "v1.0.0", "", resolver)...)
		expectedRef := "github/gh-aw-actions/setup-cli@bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb # v1.0.0"
		if !strings.Contains(result, expectedRef) {
			t.Errorf("Action mode with resolver should use SHA-pinned setup-cli reference %q, got:\n%s", expectedRef, result)
		}
		// Must not contain the bare mutable tag
		if strings.Contains(result, "setup-cli@v1.0.0") {
			t.Errorf("Action mode with resolver must not use mutable tag setup-cli@v1.0.0, got:\n%s", result)
		}
	})

	t.Run("release mode without resolver falls back to tag reference", func(t *testing.T) {
		result := workflowyaml.SharedSteps(installCLISteps(context.Background(), actionrefs.ActionModeRelease, "v1.0.0", "", nil)...)
		if !strings.Contains(result, "github/gh-aw-actions/setup-cli@v1.0.0") {
			t.Errorf("Release mode without resolver should fall back to tag reference, got:\n%s", result)
		}
	})
}

func TestGetCLICmdPrefix(t *testing.T) {
	if getCLICmdPrefix(actionrefs.ActionModeDev) != "./gh-aw" {
		t.Errorf("Dev mode should use ./gh-aw prefix")
	}
	if getCLICmdPrefix(actionrefs.ActionModeRelease) != "gh aw" {
		t.Errorf("Release mode should use 'gh aw' prefix")
	}
}
