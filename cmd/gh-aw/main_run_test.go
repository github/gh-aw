//go:build !integration

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/cli"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestCompilerVersionStartup(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0755))
	path := filepath.Join(dir, workflow.RepoConfigFileName)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	t.Chdir(filepath.Dir(path))
	oldVersion := workflow.GetVersion()
	t.Cleanup(func() {
		workflow.SetVersion(oldVersion)
		rootCmd.SetArgs(nil)
	})
	workflow.SetVersion("v2.0.0")
	require.NoError(t, os.WriteFile(path, []byte(`{"gh_aw_version":">=1.2.0 <2.0.0"}`), 0644))
	for _, args := range [][]string{{"compile"}, {"work-queue"}, {"parse", "missing.md"}, {"upgrade"}} {
		rootCmd.SetArgs(args)
		err := rootCmd.Execute()
		require.ErrorIs(t, err, workflow.ErrCompilerVersion)
		require.ErrorContains(t, err, "gh_aw_version")
		require.ErrorContains(t, err, "v2.0.0")
		require.ErrorContains(t, err, ">=1.2.0 <2.0.0")
	}
	rootCmd.SetArgs([]string{"version"})
	require.NoError(t, rootCmd.Execute())
	rootCmd.SetArgs([]string{"compile"})
	require.NoError(t, os.WriteFile(path, []byte(`{"gh_aw_version":false}`), 0644))
	require.ErrorIs(t, rootCmd.Execute(), workflow.ErrCompilerVersion)
}

func TestCompilerVersionFlags(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))
	path := filepath.Join(dir, workflow.RepoConfigFileName)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	t.Chdir(dir)
	oldVersion := workflow.GetVersion()
	t.Cleanup(func() {
		workflow.SetVersion(oldVersion)
		rootCmd.SetArgs(nil)
	})
	execute := func(args ...string) error {
		t.Helper()
		defer func() {
			ignoreGHAWVersion = false
			updateGHAWVersion = ""
			rootCmd.PersistentFlags().Lookup("ignore-gh-aw-version").Changed = false
			rootCmd.PersistentFlags().Lookup("update-gh-aw-version").Changed = false
		}()
		rootCmd.SetArgs(args)
		return rootCmd.Execute()
	}
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}
	workflow.SetVersion("v2.0.0")
	const original = `{"gh_aw_version":">=1.2.0,<2.0.0","strict":true}`
	require.NoError(t, os.WriteFile(path, []byte(original), 0o644))
	require.NoError(t, os.WriteFile("sample.md", []byte("# Workflow"), 0o644))
	require.NoError(t, execute("parse", "sample.md", "--ignore-gh-aw-version"))
	require.JSONEq(t, original, read())
	require.ErrorIs(t, execute("parse", "sample.md"), workflow.ErrCompilerVersion)
	workflow.SetVersion("v1.5.0")
	require.NoError(t, execute("parse", "sample.md"))
	workflow.SetVersion("v2.0.0")
	for _, value := range []string{"", "invalid", ">=3.0.0"} {
		require.ErrorIs(t, execute("--update-gh-aw-version="+value), workflow.ErrCompilerVersion)
		require.JSONEq(t, original, read())
	}
	require.NoError(t, execute("parse", "sample.md", "--update-gh-aw-version=>=2.0.0,<3.0.0"))
	require.JSONEq(t, `{"strict":true,"gh_aw_version":">=2.0.0,<3.0.0"}`, read())
	require.NoError(t, os.WriteFile(path, []byte(`{"compiler_version":"v1.0.0","strict":true}`), 0o644))
	require.NoError(t, execute("parse", "sample.md", "--update-gh-aw-version=>=2.0.0,<3.0.0"))
	require.JSONEq(t, `{"strict":true,"gh_aw_version":">=2.0.0,<3.0.0"}`, read())
	require.NoError(t, execute("--update-gh-aw-version"))
	require.JSONEq(t, `{"strict":true,"gh_aw_version":"v2.0.0"}`, read())
	workflow.SetVersion("dev")
	require.ErrorContains(t, execute("--update-gh-aw-version"), "unversioned")
	require.JSONEq(t, `{"strict":true,"gh_aw_version":"v2.0.0"}`, read())
}

func TestOptionalRepoConfigSyntaxStartup(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))
	path := filepath.Join(dir, workflow.RepoConfigFileName)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample.md"), []byte("# Workflow"), 0o644))
	t.Chdir(dir)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		ignoreGHAWVersion = false
		rootCmd.PersistentFlags().Lookup("ignore-gh-aw-version").Changed = false
	})
	execute := func(args ...string) error {
		t.Helper()
		rootCmd.SetArgs(args)
		return rootCmd.Execute()
	}

	require.NoError(t, execute("parse", "sample.md"))
	for _, contents := range []string{`{"gh_aw_version":">=1.0.0",}`, `{"gh_aw_version":`, ``} {
		require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
		for _, args := range [][]string{{"compile"}, {"parse", "sample.md"}, {"parse", "sample.md", "--ignore-gh-aw-version"}} {
			ignoreGHAWVersion = false
			err := execute(args...)
			require.ErrorContains(t, err, "could not parse", contents, args)
			require.ErrorContains(t, err, "syntax errors", contents, args)
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, contents, string(data))
	}
	require.NoError(t, execute("version"))
	ignoreGHAWVersion = false
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0o644))
	require.NoError(t, execute("parse", "sample.md"))
}

func TestRunCancelsContext(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		code int
	}{
		{name: "success"},
		{name: "failure", err: errors.New("command failed"), code: 1},
		{name: "intentional exit", err: &cli.ExitCodeError{Code: 7}, code: 7},
		{name: "wrapped intentional exit", err: fmt.Errorf("relaunch: %w", &cli.ExitCodeError{Code: 3}), code: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			commandContexts := make(chan context.Context, 1)
			cmd := &cobra.Command{
				Use:           "test",
				SilenceErrors: true,
				SilenceUsage:  true,
				RunE: func(cmd *cobra.Command, _ []string) error {
					commandContexts <- cmd.Context()
					require.NoError(t, cmd.Context().Err())
					return tt.err
				},
			}
			cmd.SetArgs([]string{})
			require.Equal(t, tt.code, run(cmd))
			commandContext := <-commandContexts
			require.NotNil(t, commandContext)
			require.ErrorIs(t, commandContext.Err(), context.Canceled)
		})
	}
}

func TestCommandFlagReadErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		handler func(*cobra.Command, []string) error
		bools   []string
		strings []string
	}{
		{name: "root", handler: rootCmd.RunE, bools: []string{"version"}},
		{name: "new", handler: newCmd.RunE, bools: []string{"force", "verbose", "interactive"}, strings: []string{"engine"}},
		{name: "remove", handler: removeCmd.RunE, bools: []string{"keep-orphans", "no-remove-orphans"}, strings: []string{"dir"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, flagName := range append(append([]string{}, tt.bools...), tt.strings...) {
				for _, wrongType := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/wrong-type=%t", flagName, wrongType), func(t *testing.T) {
						t.Parallel()
						cmd := &cobra.Command{}
						for _, name := range tt.bools {
							if name != flagName {
								cmd.Flags().Bool(name, false, "")
							} else if wrongType {
								cmd.Flags().String(name, "", "")
							}
						}
						for _, name := range tt.strings {
							if name != flagName {
								cmd.Flags().String(name, "", "")
							} else if wrongType {
								cmd.Flags().Bool(name, false, "")
							}
						}
						err := tt.handler(cmd, []string{"test-workflow"})
						if wrongType {
							require.ErrorContains(t, err, "flag of type")
						} else {
							require.ErrorContains(t, err, flagName)
						}
					})
				}
			}
		})
	}
}
