//go:build !integration && !js && !wasm

package console

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"charm.land/huh/v2"
	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
)

func TestPromptWrappersReturnNonNilForms(t *testing.T) {
	t.Parallel()
	var inputValue string
	inputForm := NewInputForm(huh.NewInput().Value(&inputValue))
	require.NotNil(t, inputForm)

	var selectValue string
	require.NotNil(t, NewSelectForm(huh.NewSelect[string]().
		Options(huh.NewOption("Option", "option")).
		Value(&selectValue)))

	var confirmValue bool
	require.NotNil(t, NewConfirmForm(huh.NewConfirm().Value(&confirmValue)))
}

func TestAccessibleFormUsesStdinAndStderr(t *testing.T) {
	t.Setenv("ACCESSIBLE", "1")
	oldStdin, oldStdout, oldStderr := os.Stdin, os.Stdout, os.Stderr
	input, inputWriter, err := os.Pipe()
	require.NoError(t, err)
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	require.NoError(t, err)
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	require.NoError(t, err)
	t.Cleanup(func() {
		os.Stdin, os.Stdout, os.Stderr = oldStdin, oldStdout, oldStderr
		input.Close()
		stdout.Close()
		stderr.Close()
	})
	_, err = inputWriter.WriteString("example\n")
	require.NoError(t, err)
	require.NoError(t, inputWriter.Close())
	os.Stdin, os.Stdout, os.Stderr = input, stdout, stderr

	var value string
	form := NewInputForm(huh.NewInput().Title("Enter value").Value(&value))
	require.NoError(t, form.Form.Run())
	require.Equal(t, "example", value)

	stdoutText, err := os.ReadFile(stdout.Name())
	require.NoError(t, err)
	stderrText, err := os.ReadFile(stderr.Name())
	require.NoError(t, err)
	require.Empty(t, stdoutText)
	require.Contains(t, string(stderrText), "Enter value")
}

func TestAccessibleSecretInput(t *testing.T) {
	if os.Getenv("GH_AW_SECRET_PROMPT_TEST") == "1" {
		value, err := PromptSecretInput("Secret prompt", "")
		fmt.Printf("result:%t:%t:%t\n", IsCancelled(err), err == nil, value == "test-secret")
		return
	}

	for _, tt := range []struct {
		name, input, result string
		disconnect          bool
	}{
		{name: "valid", input: "test-secret\n", result: "result:false:true:true"},
		{name: "terminal disconnect", disconnect: true, result: "result:true:false:false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			master, slave, err := pty.Open()
			require.NoError(t, err)
			defer master.Close()
			defer slave.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAccessibleSecretInput$")
			cmd.Env = append(os.Environ(), "GH_AW_SECRET_PROMPT_TEST=1", "ACCESSIBLE=1", "TERM=dumb")
			cmd.Stdin, cmd.Stderr = slave, slave
			var stdout bytes.Buffer
			cmd.Stdout = &stdout
			require.NoError(t, cmd.Start())
			require.NoError(t, slave.Close())

			prompt := make(chan struct{})
			go func() {
				var output strings.Builder
				var buf [256]byte
				for {
					n, err := master.Read(buf[:])
					output.Write(buf[:n])
					if strings.Contains(output.String(), "Secret prompt") {
						close(prompt)
						return
					}
					if err != nil {
						return
					}
				}
			}()
			select {
			case <-prompt:
			case <-ctx.Done():
				t.Fatal("secret prompt did not appear")
			}
			// Wait for ReadPassword to disable terminal echo before sending input.
			time.Sleep(50 * time.Millisecond)
			if tt.disconnect {
				require.NoError(t, master.Close())
			} else {
				_, err = master.Write([]byte(tt.input))
				require.NoError(t, err)
			}
			require.NoError(t, cmd.Wait())
			require.Contains(t, stdout.String(), tt.result)
			require.NotContains(t, stdout.String(), "Secret prompt")
		})
	}
}

func TestPromptFormClearsCompletedQuestion(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	form := &PromptForm{out: &output, clearOnRun: true}

	err := form.run(func() error { return nil })

	require.NoError(t, err)
	require.Equal(t, strings.Repeat("\n", promptReservedRows)+cursorUp(promptReservedRows)+ansiSaveCursor+"\n"+ansiRestoreCursor+ansiClearScreenBelow, output.String())
}

func TestPromptFormDoesNotClearAccessibleOrNonTTYQuestion(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	form := &PromptForm{out: &output, clearOnRun: false}

	err := form.run(func() error { return nil })

	require.NoError(t, err)
	require.Equal(t, "\n", output.String())
}

func TestPromptFormRunRejectsNonTTYStdin(t *testing.T) {
	for _, accessible := range []string{"0", "1"} {
		t.Run("accessible="+accessible, func(t *testing.T) {
			t.Setenv("ACCESSIBLE", accessible)
			for _, method := range []string{"Run", "RunWithContext"} {
				t.Run(method, func(t *testing.T) {
					oldStdin := os.Stdin
					r, w, err := os.Pipe()
					require.NoError(t, err)
					t.Cleanup(func() { os.Stdin = oldStdin })
					t.Cleanup(func() { r.Close() })
					t.Cleanup(func() { w.Close() })
					_, err = w.WriteString("n\n")
					require.NoError(t, err)
					require.NoError(t, w.Close())
					os.Stdin = r

					var confirmed bool
					form := NewConfirmForm(huh.NewConfirm().Value(&confirmed))
					if method == "Run" {
						err = form.Run()
					} else {
						err = form.RunWithContext(context.Background())
					}
					require.ErrorContains(t, err, "stdin and stderr must be TTYs")
					var remaining bytes.Buffer
					_, err = remaining.ReadFrom(r)
					require.NoError(t, err)
					require.Equal(t, "n\n", remaining.String(), "rejected prompts must not consume piped answers")
				})
			}
		})
	}
}

func TestIsCancelled(t *testing.T) {
	t.Parallel()
	t.Run("returns true for huh.ErrUserAborted", func(t *testing.T) {
		require.True(t, IsCancelled(huh.ErrUserAborted))
	})

	t.Run("returns true for wrapped huh.ErrUserAborted", func(t *testing.T) {
		wrapped := fmt.Errorf("outer: %w", huh.ErrUserAborted)
		require.True(t, IsCancelled(wrapped))
	})

	t.Run("returns false for other errors", func(t *testing.T) {
		require.False(t, IsCancelled(errors.New("some other error")))
	})

	t.Run("returns false for nil", func(t *testing.T) {
		require.False(t, IsCancelled(nil))
	})
}
