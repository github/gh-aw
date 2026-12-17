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
	for _, args := range [][]string{{"compile"}, {"work-queue"}, {"parse", "missing.md"}} {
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
