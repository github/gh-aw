//go:build !integration

package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const containerScannerTestHelper = "GH_AW_CONTAINER_SCANNER_TEST_HELPER"

// Re-execute the test binary as a scanner so the same tests run on Windows.
func init() {
	if os.Getenv(containerScannerTestHelper) != "1" {
		return
	}
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	prefix := "GH_AW_TEST_SCANNER_" + strings.ToUpper(name) + "_"
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Fprintf(os.Stdout, "Application: %s\r\nVersion: %s\r\n", name, os.Getenv(prefix+"VERSION"))
		os.Exit(0)
	}
	if err := os.WriteFile(os.Getenv("SCANNER_ARGS_FILE"), []byte(strings.Join(os.Args[1:], "\n")+"\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if name == "grype" && os.Getenv("SCANNER_CONFIG_FILE") != "" && len(os.Args) > 2 && os.Args[1] == "--config" {
		content, err := os.ReadFile(os.Args[2])
		if err == nil {
			err = os.WriteFile(os.Getenv("SCANNER_CONFIG_FILE"), content, 0o600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	if name == "syft" || name == "docker" {
		var outputDir string
		for i, arg := range os.Args[1:] {
			if name == "docker" && arg == "--volume" && i+2 < len(os.Args) {
				outputDir = strings.TrimSuffix(os.Args[i+2], ":/output:rw")
			}
		}
		for _, formatArg := range os.Args[1:] {
			for format, envName := range map[string]string{
				"spdx-json=":      prefix + "SPDX_OUTPUT",
				"cyclonedx-json=": prefix + "CYCLONEDX_OUTPUT",
			} {
				if path, found := strings.CutPrefix(formatArg, format); found && path != "" {
					if content := os.Getenv(envName); content != "" {
						if name == "docker" {
							path = filepath.Join(outputDir, filepath.Base(path))
						}
						mode := os.FileMode(0o600)
						if name == "docker" && runtime.GOOS != "windows" {
							mode = 0o444
						}
						if err := os.WriteFile(path, []byte(content), mode); err != nil {
							fmt.Fprintln(os.Stderr, err)
							os.Exit(2)
						}
						if name == "docker" && os.Getenv(prefix+"LINK_OUTPUTS") == "true" {
							if err := os.Link(path, path+".old"); err != nil {
								fmt.Fprintln(os.Stderr, err)
								os.Exit(2)
							}
						}
					}
				}
			}
		}
	}
	fmt.Fprint(os.Stdout, os.Getenv(prefix+"OUTPUT"))
	fmt.Fprint(os.Stderr, os.Getenv(prefix+"STDERR"))
	code, err := strconv.Atoi(os.Getenv(prefix + "EXIT"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(code)
}

func installContainerScanner(t *testing.T, dir, name, version, output, stderr string, exitCode int) string {
	t.Helper()
	t.Setenv(containerScannerTestHelper, "1")
	prefix := "GH_AW_TEST_SCANNER_" + strings.ToUpper(name) + "_"
	t.Setenv(prefix+"VERSION", version)
	t.Setenv(prefix+"OUTPUT", output)
	t.Setenv(prefix+"STDERR", stderr)
	t.Setenv(prefix+"EXIT", strconv.Itoa(exitCode))
	if runtime.GOOS == "windows" {
		name += ".exe"
		t.Setenv("PATHEXT", ".EXE")
	}

	self, err := os.Executable()
	require.NoError(t, err)
	target := filepath.Join(dir, name)
	if err := os.Link(self, target); err == nil {
		return target
	}
	source, err := os.Open(self)
	require.NoError(t, err)
	defer source.Close()
	destination, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	require.NoError(t, err)
	_, err = io.Copy(destination, source)
	require.NoError(t, err)
	require.NoError(t, destination.Close())
	return target
}

func readScannerArgs(t *testing.T, path string) []string {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
}

func TestLocalContainerScanners(t *testing.T) {
	t.Setenv(localScannerTrustEnv, "true")
	t.Run("explicit trust required", func(t *testing.T) {
		dir := t.TempDir()
		path := installContainerScanner(t, dir, "syft", minSyftVersion, "", "", 0)
		path, err := filepath.EvalSymlinks(path)
		require.NoError(t, err)
		t.Setenv("PATH", dir)
		t.Setenv(localScannerTrustEnv, "")
		require.Empty(t, localScannerPath(context.Background(), "syft"))

		t.Setenv(localScannerTrustEnv, "true")
		require.Equal(t, path, localScannerPath(context.Background(), "syft"))
	})
	t.Run("grype", func(t *testing.T) {
		dir := t.TempDir()
		argsFile := filepath.Join(dir, "args")
		t.Setenv("PATH", dir)
		t.Setenv("SCANNER_ARGS_FILE", argsFile)
		configCopy := filepath.Join(dir, "config-copy")
		t.Setenv("SCANNER_CONFIG_FILE", configCopy)
		installContainerScanner(t, dir, "grype", minGrypeVersion,
			`{"matches":[{"vulnerability":{"id":"CVE-2026-1234"}}]}`, "", 1)
		config := filepath.Join(dir, "grype policy.yaml")
		policy := "ignore:\n  - vulnerability: CVE-2026-1234\n    package:\n      name: example\n      version: '1.0'\n"
		require.NoError(t, os.WriteFile(config, []byte(policy), 0o600))
		image := "ghcr.io/example/local-grype:v1@sha256:" + strings.Repeat("a", 64)

		output, err := grypeRunOnImage(image, config, false)
		require.NoError(t, err)
		require.Len(t, output.Matches, 1)
		args := readScannerArgs(t, argsFile)
		require.Len(t, args, 5)
		require.NotEqual(t, config, args[1])
		require.Equal(t, []string{"--config", args[1], "registry:" + image, "-o", "json"}, args)
		content, err := os.ReadFile(configCopy)
		require.NoError(t, err)
		require.YAMLEq(t, policy, string(content))
		require.NoFileExists(t, args[1])
	})

	t.Run("grype failure", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("PATH", dir)
		t.Setenv("SCANNER_ARGS_FILE", filepath.Join(dir, "args"))
		installContainerScanner(t, dir, "grype", minGrypeVersion, "", "registry denied", 2)

		_, err := grypeRunOnImage("ghcr.io/example/local-grype-failure:v1", "", false)
		require.ErrorContains(t, err, "registry denied")
		args := readScannerArgs(t, filepath.Join(dir, "args"))
		require.Equal(t, "--config", args[0])
		require.NoFileExists(t, args[1])
	})

	t.Run("syft", func(t *testing.T) {
		dir := t.TempDir()
		argsFile := filepath.Join(dir, "args")
		t.Setenv("PATH", dir)
		t.Setenv("SCANNER_ARGS_FILE", argsFile)
		installContainerScanner(t, dir, "syft", minSyftVersion,
			`{"artifacts":[{"name":"package","version":"1.0","type":"apk"}]}`, "", 0)
		image := "ghcr.io/example/local-syft:v1"

		result, err := runSyftOnImage(context.Background(), image, t.TempDir(), false)
		require.NoError(t, err)
		require.Equal(t, 1, result.PackageCount)
		require.FileExists(t, result.SBOMPath)
		require.Equal(t, []string{"registry:" + image, "--platform", syftContainerPlatform(), "-o", "syft-json"}, readScannerArgs(t, argsFile))
	})

	t.Run("grant", func(t *testing.T) {
		dir := t.TempDir()
		argsFile := filepath.Join(dir, "args")
		t.Setenv("PATH", dir)
		t.Setenv("SCANNER_ARGS_FILE", argsFile)
		installContainerScanner(t, dir, "grant", minGrantVersion,
			`{"run":{"targets":[{"evaluation":{"status":"noncompliant","findings":{"packages":[{"name":"package","decision":"deny"}]}}}]}}`, "", 1)
		policy := filepath.Join(dir, "grant policy.yaml")
		require.NoError(t, os.WriteFile(policy, []byte("allow: [MIT]\n"), 0o600))
		image := "ghcr.io/example/local-grant:v1"

		output, err := grantRunOnImage(image, policy, false)
		require.NoError(t, err)
		require.Len(t, output.Run.Targets, 1)
		require.Equal(t, "deny", output.Run.Targets[0].Evaluation.Findings.Packages[0].Decision)
		require.Equal(t, []string{"--config", policy, "--output", "json", "check", "registry:" + image}, readScannerArgs(t, argsFile))
	})

	t.Run("policy path containing a colon", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("colons are not valid in Windows directory names")
		}
		binDir := t.TempDir()
		t.Setenv("PATH", binDir)
		t.Setenv("SCANNER_ARGS_FILE", filepath.Join(binDir, "args"))
		installContainerScanner(t, binDir, "grype", minGrypeVersion, `{"matches":[]}`, "", 0)
		installContainerScanner(t, binDir, "grant", minGrantVersion,
			`{"run":{"targets":[{"evaluation":{"status":"compliant"}}]}}`, "", 0)
		policyDir := filepath.Join(t.TempDir(), "repository:with spaces")
		require.NoError(t, os.Mkdir(policyDir, 0o700))
		policy := filepath.Join(policyDir, "policy.yaml")
		require.NoError(t, os.WriteFile(policy, []byte("{}\n"), 0o600))

		_, err := grypeRunOnImage("ghcr.io/example/local-colon-grype:v1", policy, false)
		require.NoError(t, err)
		args := readScannerArgs(t, filepath.Join(binDir, "args"))
		require.Len(t, args, 5)
		require.NotEqual(t, policy, args[1])
		require.Equal(t, []string{"--config", args[1], "registry:ghcr.io/example/local-colon-grype:v1", "-o", "json"}, args)
		_, err = grantRunOnImage("ghcr.io/example/local-colon-grant:v1", policy, false)
		require.NoError(t, err)
		require.Equal(t, []string{"--config", policy, "--output", "json", "check", "registry:ghcr.io/example/local-colon-grant:v1"}, readScannerArgs(t, filepath.Join(binDir, "args")))
	})
}

func TestLocalGrypeRejectsHostSettings(t *testing.T) {
	t.Setenv(localScannerTrustEnv, "true")
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	t.Setenv("PATH", dir)
	t.Setenv("SCANNER_ARGS_FILE", argsFile)
	installContainerScanner(t, dir, "grype", minGrypeVersion, `{"matches":[]}`, "", 0)
	target := filepath.Join(dir, "host-file")
	require.NoError(t, os.WriteFile(target, []byte("unchanged"), 0o600))
	for i, config := range []string{
		"file: " + filepath.ToSlash(target),
		"output: [json=" + filepath.ToSlash(target) + "]",
		"db:\n  cache-dir: " + filepath.ToSlash(dir),
		"ignore:\n  - package:\n      unknown-selector: value",
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			policy := filepath.Join(dir, "policy.yaml")
			require.NoError(t, os.WriteFile(policy, []byte(config), 0o600))
			_, err := grypeRunOnImage("ghcr.io/example/untrusted-config:v1", policy, false)
			require.ErrorContains(t, err, "supports only ignore policy fields")
			require.NoFileExists(t, argsFile, "scanner must not run with an unsupported policy")
			content, err := os.ReadFile(target)
			require.NoError(t, err)
			require.Equal(t, "unchanged", string(content))
		})
	}
}

func TestLocalScannerRejectsInvalidPolicyFiles(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"relative.yaml", dir, filepath.Join(dir, "missing.yaml"), filepath.Join(dir, "bad\nname.yaml")} {
		_, err := validateLocalScannerPolicyFile(path)
		require.Error(t, err, path)
	}
}

func TestGrantFallsBackToDockerForOutdatedLocalScanner(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	t.Setenv("PATH", dir)
	t.Setenv("SCANNER_ARGS_FILE", argsFile)
	installContainerScanner(t, dir, "grant", "0.7.9", "", "", 2)
	installContainerScanner(t, dir, "docker", "", `{"run":{"targets":[{"evaluation":{"status":"compliant"}}]}}`, "", 0)
	policy := filepath.Join(dir, "grant policy.yaml")
	require.NoError(t, os.WriteFile(policy, []byte("allow: [MIT]\n"), 0o600))

	_, err := grantRunOnImage("alpine:3.20", policy, false)
	require.NoError(t, err)
	require.Equal(t, []string{
		"run", "--rm", "-v", policy + ":" + grantContainerPolicyPath + ":ro",
		GrantImage, "--config", grantContainerPolicyPath, "--output", "json", "check", "alpine:3.20",
	}, readScannerArgs(t, argsFile))
}

func TestContainerScannersFailWhenUnavailable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	policy := filepath.Join(dir, "grant policy.yaml")
	require.NoError(t, os.WriteFile(policy, []byte("allow: [MIT]\n"), 0o600))

	_, err := grypeRunOnImage("ghcr.io/example/unavailable-grype:v1", "", false)
	require.ErrorContains(t, err, "docker command not found")
	require.ErrorContains(t, err, "grype (>= "+minGrypeVersion+")")
	_, err = runSyftOnImage(context.Background(), "ghcr.io/example/unavailable-syft:v1", dir, false)
	require.ErrorContains(t, err, "docker command not found")
	require.ErrorContains(t, err, "syft (>= "+minSyftVersion+")")
	_, err = grantRunOnImage("ghcr.io/example/unavailable-grant:v1", policy, false)
	require.ErrorContains(t, err, "docker command not found")
	require.ErrorContains(t, err, "grant (>= "+minGrantVersion+")")
}
