//go:build !integration

package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/stretchr/testify/require"
)

func installTestScanner(t *testing.T, dir, name, version string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	script := "#!/bin/sh\n" +
		"case \"${0##*/}\" in\n" +
		"  zizmor) [ \"$#\" -eq 1 ] && [ \"$1\" = \"--version\" ] || exit 2 ;;\n" +
		"  poutine) [ \"$#\" -eq 2 ] && [ \"$1\" = \"version\" ] && [ \"$2\" = \"--disable-version-check\" ] || exit 2 ;;\n" +
		"  actionlint) [ \"$#\" -eq 1 ] && [ \"$1\" = \"--version\" ] || exit 2 ;;\n" +
		"  syft|grype|grant) [ \"$#\" -eq 1 ] && [ \"$1\" = \"version\" ] || exit 2 ;;\n" +
		"esac\n" +
		"printf '%s\\n' '" + version + "'\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolvedPath
}

func TestLocalScannerPathVersionSelection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test binaries use a POSIX shell")
	}
	t.Setenv(localScannerTrustEnv, "true")
	for _, tt := range []struct {
		name, version string
		want          bool
	}{
		{"zizmor", "zizmor 1.33.0", false},
		{"zizmor", "zizmor 1.33.1", true},
		{"zizmor", "zizmor 1.32.0", false},
		{"zizmor", "zizmor 1.30.1", false},
		{"zizmor", "zizmor 1.9.9", false},
		{"zizmor", "zizmor 1.33.1-rc.1", false},
		{"zizmor", "zizmor unknown", false},
		{"poutine", "poutine version v1.1.7", true},
		{"poutine", "poutine 1.2.0", true},
		{"poutine", "poutine 1.1.5", false},
		{"actionlint", "1.7.12\ninstalled by building from source\nbuilt with go1.25", true},
		{"actionlint", "1.8.0", true},
		{"actionlint", "1.7.11", false},
		{"actionlint", "1.7.12-rc.1", false},
		{"actionlint", "unknown", false},
		{"syft", "Application: syft\nVersion: 1.58.0", true},
		{"syft", "Version: 1.57.1", false},
		{"syft", "Version: 1.58.0", true},
		{"grype", "Application: grype\nVersion: 0.124.0\nSyft Version: v1.58.0", true},
		{"grype", "Version: 0.123.0\nSyft Version: v1.58.0", false},
		{"grype", "Version: [not provided]\nSyft Version: v1.58.0", false},
		{"grype", "Version: 0.122.1-rc.1", false},
		{"grant", "Application: grant\r\nVersion: 0.8.1\r\n", true},
		{"grant", "Version: 0.7.9", false},
		{"grant", "Version: unknown", false},
	} {
		t.Run(tt.name+" "+tt.version, func(t *testing.T) {
			dir := t.TempDir()
			path := installTestScanner(t, dir, tt.name, tt.version)
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			got := localScannerPath(context.Background(), tt.name)
			if (got == path) != tt.want {
				t.Fatalf("localScannerPath(%q) = %q; expected local binary: %t", tt.name, got, tt.want)
			}
		})
	}
}

func TestLocalScannerVersionFailureDoesNotLogOutput(t *testing.T) {
	const helperEnv = "GH_AW_TEST_SCANNER_LOG_HELPER"
	if os.Getenv(helperEnv) == "1" {
		localScannerPath(context.Background(), "zizmor")
		return
	}
	if runtime.GOOS == "windows" {
		t.Skip("test scanner uses a POSIX shell")
	}

	dir := t.TempDir()
	scanner := filepath.Join(dir, "zizmor")
	if err := os.WriteFile(scanner, []byte("#!/bin/sh\nprintf '%s\\n' 'secret-output-sentinel' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestLocalScannerVersionFailureDoesNotLogOutput$")
	cmd.Env = append(os.Environ(),
		helperEnv+"=1",
		"PATH="+dir,
		"DEBUG=cli:scanner_local",
		"DEBUG_COLORS=0",
		localScannerTrustEnv+"=true",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("scanner log helper failed: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "secret-output-sentinel") {
		t.Fatalf("scanner output leaked into logs: %s", output)
	}
	if !strings.Contains(string(output), "version check failed") {
		t.Fatalf("expected scanner failure metadata in logs, got: %s", output)
	}
}

func TestLocalScannerMinimumVersionsMatchDockerImages(t *testing.T) {
	if !strings.Contains(ZizmorImage, ":"+minZizmorVersion+"@") {
		t.Fatalf("zizmor minimum %s does not match pinned image", minZizmorVersion)
	}
	if !strings.Contains(PoutineImage, ":"+minPoutineVersion+"@") {
		t.Fatalf("poutine minimum %s does not match pinned image", minPoutineVersion)
	}
	if !strings.Contains(ActionlintImage, ":"+minActionlintVersion+"@") {
		t.Fatalf("actionlint minimum %s does not match pinned image", minActionlintVersion)
	}
	for _, scanner := range []struct {
		name, image, version string
	}{
		{"syft", SyftImage, minSyftVersion},
		{"grype", GrypeImage, minGrypeVersion},
		{"grant", GrantImage, minGrantVersion},
	} {
		if !strings.Contains(scanner.image, ":v"+scanner.version+"@") {
			t.Fatalf("%s minimum %s does not match pinned image", scanner.name, scanner.version)
		}
	}
}

func TestLocalScannerCommandsAndDockerFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test binaries use a POSIX shell")
	}

	t.Setenv(localScannerTrustEnv, "true")
	dir := t.TempDir()
	zizmor := installTestScanner(t, dir, "zizmor", "zizmor 1.33.1")
	poutine := installTestScanner(t, dir, "poutine", "poutine 1.1.7")
	docker := installTestScanner(t, dir, "docker", "docker")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	root := t.TempDir()
	gitRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Fatal(err)
	}
	zizmorCmd, _, zizmorArgs, err := buildZizmorCommand([]string{filepath.Join(gitRoot, "README.md")})
	if err != nil || zizmorCmd.Path != zizmor || zizmorCmd.Dir != gitRoot ||
		!strings.Contains(strings.Join(zizmorArgs, " "), "--format json ./README.md") {
		t.Fatalf("local zizmor command: %v, %v, %v", zizmorCmd, zizmorArgs, err)
	}

	cmd, args, err := buildPoutineCommand(root)
	if err != nil || cmd.Path != poutine || cmd.Dir != root || !strings.Contains(strings.Join(args, " "), "analyze_local . --format json --quiet") {
		t.Fatalf("local poutine command: %v, %v, %v", cmd, args, err)
	}
	if want := []string{poutine, "analyze_local", ".", "--format", "json", "--quiet"}; !slices.Equal(cmd.Args, want) {
		t.Fatalf("local poutine argv = %q, want %q", cmd.Args, want)
	}
	if err := os.Remove(poutine); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("PATH", dir)
	cmd, args, err = buildPoutineCommand(root)
	t.Setenv("PATH", path)
	if err != nil || cmd.Path != docker || cmd.Dir != root || !strings.Contains(strings.Join(args, " "), PoutineImage) {
		t.Fatalf("docker poutine command: %v, %v, %v", cmd, args, err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	if want := []string{docker, "run", "--rm", "-v", resolvedRoot + ":/workdir", "-w", "/workdir", PoutineImage, "analyze_local", ".", "--format", "json", "--quiet"}; !slices.Equal(cmd.Args, want) {
		t.Fatalf("docker poutine argv = %q, want %q", cmd.Args, want)
	}
	installTestScanner(t, dir, "poutine", "poutine 1.1.5")
	cmd, _, err = buildPoutineCommand(root)
	if err != nil || cmd.Path != docker {
		t.Fatalf("outdated poutine must fall back to Docker: %v, %v", cmd, err)
	}
	if localScannerPath(context.Background(), "zizmor") != zizmor {
		t.Fatal("compatible zizmor not selected")
	}
	if err := os.Remove(zizmor); err != nil {
		t.Fatal(err)
	}
	installTestScanner(t, dir, "zizmor", "zizmor 1.33.0")
	zizmorCmd, _, zizmorArgs, err = buildZizmorCommand([]string{filepath.Join(gitRoot, "README.md")})
	if err != nil || zizmorCmd.Path != docker || !strings.Contains(strings.Join(zizmorArgs, " "), ZizmorImage) {
		t.Fatalf("docker zizmor command: %v, %v, %v", zizmorCmd, zizmorArgs, err)
	}
}

func TestPoutineRejectsInvalidRootForLocalAndDocker(t *testing.T) {
	for _, trustLocal := range []string{"true", "false"} {
		t.Run(trustLocal, func(t *testing.T) {
			t.Setenv(localScannerTrustEnv, trustLocal)
			for _, root := range []string{"relative/path", filepath.Join(t.TempDir(), "invalid\npath")} {
				if _, _, err := buildPoutineCommand(root); err == nil {
					t.Errorf("expected root %q to be rejected", root)
				}
			}
		})
	}
}

func TestPoutineDockerRejectsUnsafeMountTargets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require elevated privileges on Windows")
	}
	t.Setenv(localScannerTrustEnv, "false")
	dir := t.TempDir()
	rootLink := filepath.Join(dir, "root")
	require.NoError(t, os.Symlink(string(filepath.Separator), rootLink))
	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))

	for _, root := range []string{rootLink, file, filepath.Join(dir, "missing")} {
		t.Run(filepath.Base(root), func(t *testing.T) {
			_, _, err := buildPoutineCommand(root)
			require.ErrorContains(t, err, "invalid docker mount path")
		})
	}
}

func TestPoutineDockerMountsResolvedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test executable uses a POSIX shell and symlinks")
	}
	t.Setenv(localScannerTrustEnv, "false")
	dir := t.TempDir()
	docker := installTestScanner(t, dir, "docker", "docker")
	t.Setenv("PATH", dir)
	target := filepath.Join(dir, "repo")
	require.NoError(t, os.Mkdir(target, 0o700))
	link := filepath.Join(dir, "repo link")
	require.NoError(t, os.Symlink(target, link))

	cmd, _, err := buildPoutineCommand(link)
	require.NoError(t, err)
	resolvedTarget, err := filepath.EvalSymlinks(target)
	require.NoError(t, err)
	require.Equal(t, []string{docker, "run", "--rm", "-v", resolvedTarget + ":/workdir", "-w", "/workdir", PoutineImage, "analyze_local", ".", "--format", "json", "--quiet"}, cmd.Args)
	require.Equal(t, link, cmd.Dir)
	require.NoError(t, cmd.Run())
}

func TestPoutineRejectsInvalidRootBeforeLocalScanner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test scanner uses a POSIX shell")
	}
	dir := t.TempDir()
	scanner := installTestScanner(t, dir, "poutine", "poutine 1.1.7")
	called := filepath.Join(dir, "called")
	script := "#!/bin/sh\nprintf called > \"$SCANNER_CALLED\"\nprintf 'poutine 1.1.7\\n'\n"
	require.NoError(t, os.WriteFile(scanner, []byte(script), 0o755))
	t.Setenv("PATH", dir)
	t.Setenv("SCANNER_CALLED", called)
	t.Setenv(localScannerTrustEnv, "true")
	require.Equal(t, scanner, localScannerPath(context.Background(), "poutine"))
	require.NoError(t, os.Remove(called))

	for _, root := range []string{"relative/path", filepath.Join(t.TempDir(), "invalid\npath")} {
		if _, _, err := buildPoutineCommand(root); err == nil {
			t.Errorf("expected root %q to be rejected", root)
		}
		if _, err := os.Stat(called); !os.IsNotExist(err) {
			t.Errorf("scanner invoked for invalid root %q: %v", root, err)
		}
	}
}

func TestLocalZizmorPassesUntrustedPathsAsArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test scanner uses a POSIX shell")
	}

	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".git"), 0o755))
	t.Chdir(root)

	scannerDir := t.TempDir()
	argsFile := filepath.Join(scannerDir, "args")
	scanner := filepath.Join(scannerDir, "zizmor")
	script := `#!/bin/sh
if [ "$#" -eq 1 ] && [ "$1" = "--version" ]; then
  printf '%s\n' 'zizmor 1.33.1'
  exit 0
fi
printf '%s\n' "$@" > "$SCANNER_ARGS_FILE"
`
	require.NoError(t, os.WriteFile(scanner, []byte(script), 0o755))
	t.Setenv("PATH", scannerDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SCANNER_ARGS_FILE", argsFile)
	t.Setenv(localScannerTrustEnv, "true")

	scanPath := "--help;touch unexpected.lock.yml"
	lockFile := filepath.Join(root, scanPath)
	require.NoError(t, os.WriteFile(lockFile, nil, 0o600))

	cmd, _, _, err := buildZizmorCommand([]string{lockFile})
	require.NoError(t, err)
	require.Equal(t, scanner, cmd.Path)
	require.NoError(t, cmd.Run())
	require.Equal(t, []string{
		"--persona", "auditor", "--format", "json", "./" + scanPath,
	}, readScannerArgs(t, argsFile))
	require.NoFileExists(t, filepath.Join(root, "unexpected.lock.yml"))
}

func TestPrepareDockerImagesUsesLocalScanners(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test binaries use a POSIX shell")
	}
	t.Setenv(localScannerTrustEnv, "true")
	dir := t.TempDir()
	installTestScanner(t, dir, "zizmor", "zizmor 1.33.1")
	installTestScanner(t, dir, "poutine", "poutine 1.1.7")
	t.Setenv("PATH", dir)
	ResetDockerPullState()
	t.Cleanup(ResetDockerPullState)
	SetMockDockerAvailable(false)

	if err := CheckAndPrepareDockerImages(context.Background(), DockerImagesOptions{Zizmor: true, Poutine: true}); err != nil {
		t.Fatalf("compatible local scanners should not require Docker: %v", err)
	}
	if err := CheckAndPrepareDockerImages(context.Background(), DockerImagesOptions{Zizmor: true, Poutine: true, Actionlint: true}); err == nil {
		t.Fatal("missing actionlint requires Docker")
	}
	installTestScanner(t, dir, "actionlint", "1.7.11")
	if err := CheckAndPrepareDockerImages(context.Background(), DockerImagesOptions{Actionlint: true}); err == nil {
		t.Fatal("outdated actionlint requires Docker")
	}
	installTestScanner(t, dir, "actionlint", "1.7.12")
	if err := CheckAndPrepareDockerImages(context.Background(), DockerImagesOptions{Zizmor: true, Poutine: true, Actionlint: true}); err != nil {
		t.Fatalf("compatible local actionlint should not require Docker: %v", err)
	}
	if err := CheckAndPrepareDockerImages(context.Background(), DockerImagesOptions{Actionlint: true, Grant: true}); err == nil {
		t.Fatal("missing grant still requires Docker")
	}
	installTestScanner(t, dir, "syft", "Version: "+minSyftVersion)
	installTestScanner(t, dir, "grype", "Version: "+minGrypeVersion)
	installTestScanner(t, dir, "grant", "Version: "+minGrantVersion)
	if err := CheckAndPrepareDockerImages(context.Background(), DockerImagesOptions{Syft: true, Grype: true, Grant: true}); err != nil {
		t.Fatalf("compatible local container scanners should not require Docker: %v", err)
	}
	installTestScanner(t, dir, "grant", "Version: 0.7.9")
	if err := CheckAndPrepareDockerImages(context.Background(), DockerImagesOptions{Syft: true, Grype: true, Grant: true}); err == nil {
		t.Fatal("outdated grant still requires Docker")
	}
}

func TestLocalActionlintCommandAndDockerFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test binaries use a POSIX shell")
	}
	t.Setenv(localScannerTrustEnv, "true")
	dir := actionlintTestDir(t)
	actionlint := installTestScanner(t, dir, "actionlint", "1.7.12")
	docker := installTestScanner(t, dir, "docker", "docker")
	t.Setenv("PATH", dir)
	root := dir
	files := []string{".github/workflows/a.lock.yml", ".github/workflows/b space.lock.yml"}
	for _, file := range files {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("on: push\njobs: {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	options := actionlintRunOptions{IgnorePatterns: []string{"foo bar", "baz"}}
	cmd := buildActionlintCommand(context.Background(), root, files, options)
	if cmd.Path != actionlint || cmd.Dir != root {
		t.Fatalf("local actionlint command: %v", cmd)
	}
	wantArgs := append([]string{"-format", "{{json .}}", "-shellcheck=", "-pyflakes=", "-ignore", "foo bar", "-ignore", "baz"}, files...)
	if got := cmd.Args[1:]; !slices.Equal(got, wantArgs) {
		t.Fatalf("local actionlint args = %q, want %q", got, wantArgs)
	}

	if hint := formatActionlintCommand(cmd.Args); strings.Contains(hint, "docker") || !strings.Contains(hint, `"foo bar"`) {
		t.Fatalf("unexpected local command hint: %s", hint)
	}
	for _, version := range []string{"1.7.11", "unknown", ""} {
		if err := os.Remove(actionlint); err != nil {
			t.Fatal(err)
		}
		if version != "" {
			installTestScanner(t, dir, "actionlint", version)
		}
		cmd = buildActionlintCommand(context.Background(), root, files, options)
		if cmd.Path != docker || strings.Join(cmd.Args[1:], " ") != strings.Join(buildActionlintDockerArgs(root, files, options), " ") {
			t.Fatalf("actionlint %q must fall back to Docker: %v", version, cmd)
		}
	}
}

func TestLocalActionlintVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test binaries use a POSIX shell")
	}
	t.Setenv(localScannerTrustEnv, "true")
	dir := t.TempDir()
	installTestScanner(t, dir, "actionlint", "1.7.12\ninstalled by building from source")
	t.Setenv("PATH", dir)
	original := actionlintVersion
	actionlintVersion = ""
	t.Cleanup(func() { actionlintVersion = original })
	version, err := getActionlintVersion(context.Background())
	if err != nil || version != "1.7.12" {
		t.Fatalf("local actionlint version = %q, %v", version, err)
	}
}
