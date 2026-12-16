package setup

import (
	"io/fs"
	"os"
	"path"
	"regexp"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestSessionParserSourcesIncludeLocalDependencies(t *testing.T) {
	t.Parallel()
	// The staged blob reader is spawned, so require() dependency scanning misses it.
	_, err := SessionParserSources.ReadFile("js/staged_blob_reader.cjs")
	require.NoError(t, err)
	localRequire := regexp.MustCompile(`require\(["'](\./[^"']+\.(?:cjs|json))["']\)`)
	err = fs.WalkDir(SessionParserSources, "js", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		content, err := SessionParserSources.ReadFile(name)
		if err != nil {
			return err
		}
		for _, match := range localRequire.FindAllSubmatch(content, -1) {
			dependency := path.Join(path.Dir(name), string(match[1]))
			_, err := SessionParserSources.ReadFile(dependency)
			require.NoError(t, err, "%s requires missing embedded dependency %s", name, dependency)
		}
		return nil
	})
	require.NoError(t, err)
}

func TestSessionParserSourcesLoadQueueGitTransport(t *testing.T) {
	t.Parallel()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required to load embedded JavaScript sources")
	}

	bundleDir := t.TempDir()
	require.NoError(t, os.CopyFS(bundleDir, SessionParserSources))

	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "session_parsers_session_parser_sources_load_queue_git_transport.cjs"))
	cmd.Dir = bundleDir
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

func TestSessionParserSourcesLoadLogParserBootstrap(t *testing.T) {
	t.Parallel()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required to load embedded JavaScript sources")
	}

	bundleDir := t.TempDir()
	require.NoError(t, os.CopyFS(bundleDir, SessionParserSources))

	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "session_parsers_session_parser_sources_load_log_parser_bootstrap.cjs"))
	cmd.Dir = bundleDir
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

func TestSessionParserSourcesLoadSchemaValidation(t *testing.T) {
	t.Parallel()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required to load embedded JavaScript sources")
	}

	bundleDir := t.TempDir()
	require.NoError(t, os.CopyFS(bundleDir, SessionParserSources))

	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "session_parsers_session_parser_sources_load_schema_validation.cjs"))
	cmd.Dir = bundleDir
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
