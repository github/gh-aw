//go:build !integration

package envutil_test

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/envutil"
	"github.com/github/gh-aw/pkg/logger"
)

var specLoggerMode = flag.String("spec-envutil-logger-mode", "", "isolated logger fixture mode")

// captureSpecStderr captures public output for the README warning contracts.
// Tests using it run sequentially because os.Stderr is process-wide.
func captureSpecStderr(t *testing.T, run func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	require.NoError(t, err, "creating the stderr capture pipe should succeed")
	original := os.Stderr
	os.Stderr = writer
	t.Cleanup(func() {
		os.Stderr = original
		reader.Close()
		writer.Close()
	})
	type output struct {
		data []byte
		err  error
	}
	done := make(chan output, 1)
	go func() {
		data, err := io.ReadAll(reader)
		done <- output{data: data, err: err}
	}()
	run()
	os.Stderr = original
	require.NoError(t, writer.Close(), "closing the capture writer should succeed")
	captured := <-done
	require.NoError(t, captured.err, "reading captured stderr should succeed")
	return string(captured.data)
}

// TestSpec_PublicAPI_GetIntFromEnv validates inclusive bounds, Atoi parsing,
// default handling, and nil-logger warnings from README Public API.
func TestSpec_PublicAPI_GetIntFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		unset   bool
		want    int
		warning bool
	}{
		{name: "absent", unset: true, want: 5},
		{name: "empty", want: 5},
		{name: "documented example", value: "8", want: 8},
		{name: "inclusive minimum", value: "1", want: 1},
		{name: "inclusive maximum", value: "20", want: 20},
		{name: "standard signed integer", value: "+10", want: 10},
		{name: "unparseable", value: "not-an-integer", want: 5, warning: true},
		{name: "whitespace is not an integer", value: " 10 ", want: 5, warning: true},
		{name: "below minimum", value: "0", want: 5, warning: true},
		{name: "above maximum", value: "21", want: 5, warning: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const key = "GH_AW_SPEC_ENFORCER_INT_FIXTURE"
			t.Setenv(key, tt.value)
			if tt.unset {
				require.NoError(t, os.Unsetenv(key), "unsetting the synthetic fixture should succeed")
			}
			output := captureSpecStderr(t, func() {
				assert.Equal(t, tt.want, envutil.GetIntFromEnv(key, 5, 1, 20, nil), "integer result should follow the documented default and inclusive bounds")
			})
			if tt.warning {
				assert.Contains(t, output, strings.TrimSpace(console.FormatWarningMessage("")), "invalid integers should emit a console-formatted warning on stderr")
				assert.NotEmpty(t, strings.TrimSpace(output), "invalid integers should produce a warning")
			} else {
				assert.Empty(t, output, "absent and valid values should not emit nil-logger debug output or warnings")
			}
		})
	}
}

// TestSpec_PublicAPI_GetBoolFromEnv validates all ParseBool spellings and
// default/warning handling documented in README Public API.
func TestSpec_PublicAPI_GetBoolFromEnv(t *testing.T) {
	type boolCase struct {
		name    string
		value   string
		unset   bool
		want    bool
		warning bool
	}
	tests := []boolCase{
		{name: "absent", unset: true, want: true},
		{name: "empty", want: true},
		{name: "invalid", value: "not-a-boolean", want: true, warning: true},
		{name: "unsupported mixed case", value: "tRuE", want: true, warning: true},
	}
	for _, value := range []string{"1", "t", "T", "true", "TRUE", "True"} {
		tests = append(tests, boolCase{name: "accepted " + value, value: value, want: true})
	}
	for _, value := range []string{"0", "f", "F", "false", "FALSE", "False"} {
		tests = append(tests, boolCase{name: "accepted " + value, value: value})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const key = "GH_AW_SPEC_ENFORCER_BOOL_FIXTURE"
			t.Setenv(key, tt.value)
			if tt.unset {
				require.NoError(t, os.Unsetenv(key), "unsetting the synthetic fixture should succeed")
			}
			defaultValue := !tt.want
			if tt.value == "" || tt.warning {
				defaultValue = tt.want
			}
			output := captureSpecStderr(t, func() {
				assert.Equal(t, tt.want, envutil.GetBoolFromEnv(key, defaultValue, nil), "boolean result should follow ParseBool rules and default handling")
			})
			if tt.warning {
				assert.Contains(t, output, strings.TrimSpace(console.FormatWarningMessage("")), "invalid booleans should emit a console-formatted warning on stderr")
				assert.NotEmpty(t, strings.TrimSpace(output), "invalid booleans should produce a warning")
			} else {
				assert.Empty(t, output, "absent and valid values should not emit nil-logger debug output or warnings")
			}
		})
	}
}

// TestSpec_PublicAPI_GetStringFromEnv checks README Public API: empty values
// use the default and non-empty strings remain unchanged.
func TestSpec_PublicAPI_GetStringFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		unset bool
		want  string
	}{
		{name: "absent", unset: true, want: "fallback"},
		{name: "empty", want: "fallback"},
		{name: "nonempty", value: "spec fixture", want: "spec fixture"},
		{name: "whitespace preserved", value: "  spec fixture  ", want: "  spec fixture  "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const key = "GH_AW_SPEC_ENFORCER_STRING_FIXTURE"
			t.Setenv(key, tt.value)
			if tt.unset {
				require.NoError(t, os.Unsetenv(key), "unsetting the synthetic fixture should succeed")
			}
			assert.Equal(t, tt.want, envutil.GetStringFromEnv(key, "fallback", nil), "string values should remain unchanged, with a fallback only for absent or empty values")
		})
	}
}

// TestSpec_DesignDecision_LoggerRouting checks README Public API and Design
// Decisions. Explicit nonsecret DEBUG settings exercise the documented logger
// interface; only synthetic fixture values are read.
func TestSpec_DesignDecision_LoggerRouting(t *testing.T) {
	const namespace = "cli:envutil_spec"
	if *specLoggerMode == "" {
		// Configure DEBUG before package initialization. The dependency README
		// describes initialization-time parsing as well as construction-time
		// enabled state; the envutil contract does not select between them.
		executable, err := os.Executable()
		require.NoError(t, err, "locating this test executable should succeed")
		for _, mode := range []string{"disabled", "enabled"} {
			t.Run(mode, func(t *testing.T) {
				pattern := "-*"
				if mode == "enabled" {
					pattern = namespace
				}
				cmd := exec.Command(executable,
					"-test.run=^TestSpec_DesignDecision_LoggerRouting$",
					"-test.v", "-spec-envutil-logger-mode="+mode)
				// Supply only explicit nonsecret fixture settings, without
				// reading or inheriting the parent process environment.
				cmd.Env = []string{"DEBUG=" + pattern, "DEBUG_COLORS=0"}
				output, err := cmd.CombinedOutput()
				require.NoError(t, err, "isolated %s logger checks should pass:\n%s", mode, output)
			})
		}
		return
	}
	require.Contains(t, []string{"disabled", "enabled"}, *specLoggerMode, "the child should use a supported fixture mode")
	enabled := *specLoggerMode == "enabled"
	tests := []struct {
		name  string
		key   string
		value string
		run   func(*testing.T, string, *logger.Logger)
	}{
		{name: "accepted integer", key: "GH_AW_SPEC_ENFORCER_LOG_INT", value: "17", run: func(t *testing.T, key string, log *logger.Logger) {
			assert.Equal(t, 17, envutil.GetIntFromEnv(key, 5, 1, 20, log), "providing a logger should preserve the accepted integer")
		}},
		{name: "accepted boolean", key: "GH_AW_SPEC_ENFORCER_LOG_BOOL", value: "true", run: func(t *testing.T, key string, log *logger.Logger) {
			assert.True(t, envutil.GetBoolFromEnv(key, false, log), "providing a logger should preserve the accepted boolean")
		}},
		{name: "invalid integer", key: "GH_AW_SPEC_ENFORCER_LOG_BAD_INT", value: "invalid", run: func(t *testing.T, key string, log *logger.Logger) {
			assert.Equal(t, 5, envutil.GetIntFromEnv(key, 5, 1, 20, log), "invalid integers should retain the default with a logger")
		}},
		{name: "out of range integer", key: "GH_AW_SPEC_ENFORCER_LOG_RANGE", value: "21", run: func(t *testing.T, key string, log *logger.Logger) {
			assert.Equal(t, 5, envutil.GetIntFromEnv(key, 5, 1, 20, log), "out-of-range integers should retain the default with a logger")
		}},
		{name: "invalid boolean", key: "GH_AW_SPEC_ENFORCER_LOG_BAD_BOOL", value: "invalid", run: func(t *testing.T, key string, log *logger.Logger) {
			assert.False(t, envutil.GetBoolFromEnv(key, false, log), "invalid booleans should retain the default with a logger")
		}},
		{name: "found string", key: "GH_AW_SPEC_ENFORCER_LOG_STRING", value: "ordinary-spec-fixture", run: func(t *testing.T, key string, log *logger.Logger) {
			assert.Equal(t, "ordinary-spec-fixture", envutil.GetStringFromEnv(key, "fallback", log), "providing a logger should preserve the nonempty string")
		}},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s/enabled=%t", tt.name, enabled), func(t *testing.T) {
			t.Setenv(tt.key, tt.value)
			log := logger.New(namespace)
			require.Equal(t, enabled, log.Enabled(), "the fixture should configure the requested logger state")
			output := captureSpecStderr(t, func() { tt.run(t, tt.key, log) })
			if !enabled {
				assert.Empty(t, output, "a disabled logger should suppress routed warnings and debug messages")
				return
			}
			assert.Contains(t, output, namespace, "messages and warnings should be routed through the supplied logger")
			assert.Contains(t, output, tt.key, "the logged message should identify the environment variable")
			if tt.name == "accepted integer" || tt.name == "accepted boolean" {
				assert.Contains(t, output, tt.value, "accepted typed values should be logged as documented")
			}
			if tt.name == "found string" {
				assert.Contains(t, output, "Using "+tt.key+" from environment", "the string debug message should follow the documented form")
				assert.NotContains(t, output, tt.value, "string logging should report presence without logging the value")
			}
		})
	}
}

// TestSpec_ThreadSafety_ConcurrentUse checks README Thread Safety using
// concurrent reads of explicit synthetic fixtures, without concurrent mutation.
func TestSpec_ThreadSafety_ConcurrentUse(t *testing.T) {
	const intKey = "GH_AW_SPEC_ENFORCER_CONCURRENT_INT"
	const boolKey = "GH_AW_SPEC_ENFORCER_CONCURRENT_BOOL"
	const stringKey = "GH_AW_SPEC_ENFORCER_CONCURRENT_STRING"
	t.Setenv(intKey, "8")
	t.Setenv(boolKey, "true")
	t.Setenv(stringKey, "concurrent fixture")
	type result struct {
		integer int
		boolean bool
		text    string
	}
	const workers = 24
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			results <- result{
				integer: envutil.GetIntFromEnv(intKey, 5, 1, 20, nil),
				boolean: envutil.GetBoolFromEnv(boolKey, false, nil),
				text:    envutil.GetStringFromEnv(stringKey, "fallback", nil),
			}
		})
	}
	wg.Wait()
	close(results)
	for got := range results {
		assert.Equal(t, result{integer: 8, boolean: true, text: "concurrent fixture"}, got, "all helpers should preserve their documented results during concurrent reads")
	}
}

// SPEC_AMBIGUITY: The README does not specify exact invalid-value warning
// text, reversed integer bounds, or validation of the supplied default.
