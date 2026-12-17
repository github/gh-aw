//go:build !integration

package logger_test

import (
	"bytes"
	"flag"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/logger"
)

var loggerSpecChild = flag.Bool("logger-spec-child", false, "run a logger specification case with controlled debug settings")

// runLoggerSpec uses only explicit, nonsecret debug settings in a fresh process.
// It observes public behavior without changing global writers or relying on the
// test runner's DEBUG configuration.
func runLoggerSpec(t *testing.T, settings map[string]string, check func(*testing.T)) string {
	t.Helper()
	if *loggerSpecChild {
		check(t)
		return ""
	}

	executable, err := os.Executable()
	require.NoError(t, err, "locate the test binary for an isolated specification case")
	parts := strings.Split(t.Name(), "/")
	for index, part := range parts {
		parts[index] = "^" + regexp.QuoteMeta(part) + "$"
	}
	cmd := exec.CommandContext(t.Context(), executable,
		"-test.run="+strings.Join(parts, "/"), "-logger-spec-child")
	if testing.CoverMode() != "" {
		directory := flag.Lookup("test.gocoverdir")
		require.NotNil(t, directory, "covered test binary must expose its coverage directory")
		require.NotEmpty(t, directory.Value.String(), "subprocess coverage must be collected with the parent")
		cmd.Args = append(cmd.Args, "-test.gocoverdir="+directory.Value.String())
	}
	config := map[string]string{
		"DEBUG_COLORS":         "0",
		"ACTIONS_RUNNER_DEBUG": "false",
		"RUNNER_DEBUG":         "0",
	}
	maps.Copy(config, settings)
	cmd.Env = make([]string, 0, len(config))
	for key, value := range config {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	require.NoError(t, err, "isolated README contract must pass:\n%s\n%s", stdout.String(), stderr.String())
	testOutput := stdout.String()
	if testing.CoverMode() != "" {
		lines := strings.Split(strings.TrimSuffix(testOutput, "\n"), "\n")
		require.Len(t, lines, 2, "covered subprocess must emit only test status and coverage")
		assert.True(t, strings.HasPrefix(lines[1], "coverage: "), "second stdout line must report Go test coverage")
		assert.True(t, strings.HasSuffix(lines[1], " of statements"), "coverage line must use the Go test format")
		testOutput = lines[0] + "\n"
	}
	assert.Equal(t, "PASS\n", testOutput, "logger output must leave stdout for the test runner")
	return stderr.String()
}

// TestSpec_PublicAPI_New derives from README "Logger" and namespace examples.
func TestSpec_PublicAPI_New(t *testing.T) {
	for _, namespace := range []string{"myapp:feature", "workflow:compiler", "cli:audit", "parser:frontmatter"} {
		t.Run(namespace, func(t *testing.T) {
			require.NotNil(t, logger.New(namespace), "New must create a logger for documented namespace %q", namespace)
		})
	}
}

// TestSpec_PublicAPI_EnabledPatterns derives from README "DEBUG Environment
// Variable" and "Pattern Syntax", including exclusion precedence.
func TestSpec_PublicAPI_EnabledPatterns(t *testing.T) {
	for _, tt := range []struct {
		name      string
		pattern   string
		namespace string
		enabled   bool
	}{
		{"all", "*", "workflow:compiler", true},
		{"exact", "workflow:compiler", "workflow:compiler", true},
		{"different namespace", "workflow:compiler", "cli:audit", false},
		{"prefix", "workflow:*", "workflow:compiler", true},
		{"different prefix", "workflow:*", "cli:audit", false},
		{"suffix", "*:audit", "cli:audit", true},
		{"different suffix", "*:audit", "workflow:compiler", false},
		{"middle wildcard", "workflow:*:cache", "workflow:compiler:cache", true},
		{"middle wildcard mismatch", "workflow:*:cache", "workflow:compiler:other", false},
		{"multiple namespaces", "workflow:compiler,cli:audit", "cli:audit", true},
		{"exclude exact", "*,-workflow:compiler", "workflow:compiler", false},
		{"keep nonexcluded", "*,-workflow:compiler", "cli:audit", true},
		{"exclude nested", "workflow:*,-workflow:compiler:cache", "workflow:compiler:cache", false},
		{"exclude before include", "-workflow:test,workflow:*", "workflow:test", false},
		{"multiple with exclusion", "workflow:*,cli:*,-workflow:test", "cli:audit", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runLoggerSpec(t, map[string]string{"DEBUG": tt.pattern}, func(t *testing.T) {
				assert.Equal(t, tt.enabled, logger.New(tt.namespace).Enabled(),
					"documented DEBUG pattern %q must classify %q", tt.pattern, tt.namespace)
			})
		})
	}
}

// TestSpec_PublicAPI_RunnerDebugFallback derives from README "DEBUG Environment
// Variable": runner settings enable all namespaces when DEBUG is unset.
func TestSpec_PublicAPI_RunnerDebugFallback(t *testing.T) {
	for _, tt := range []struct {
		name     string
		settings map[string]string
		enabled  bool
	}{
		{"no debug settings", nil, false},
		{"actions runner fallback", map[string]string{"ACTIONS_RUNNER_DEBUG": "true"}, true},
		{"runner fallback", map[string]string{"RUNNER_DEBUG": "1"}, true},
		{"explicit DEBUG takes precedence", map[string]string{"DEBUG": "cli:*", "ACTIONS_RUNNER_DEBUG": "true", "RUNNER_DEBUG": "1"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runLoggerSpec(t, tt.settings, func(t *testing.T) {
				assert.Equal(t, tt.enabled, logger.New("workflow:compiler").Enabled(),
					"runner fallback must respect the documented DEBUG precedence")
			})
		})
	}
}

// TestSpec_DesignDecision_EnabledStateAtConstruction derives from README
// "Logger Enabled State": existing instances retain their enabled state.
// SPEC_AMBIGUITY: The behavioral contract evaluates DEBUG at construction, but
// Implementation Notes say package initialization. New instances after a DEBUG
// change are excluded until the README resolves these conflicting statements.
func TestSpec_DesignDecision_EnabledStateAtConstruction(t *testing.T) {
	for _, tt := range []struct {
		name    string
		initial string
		updated string
		enabled bool
	}{
		{"enabled stays enabled", "*", "-*", true},
		{"disabled stays disabled", "-*", "*", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runLoggerSpec(t, map[string]string{"DEBUG": tt.initial}, func(t *testing.T) {
				log := logger.New("myapp:feature")
				require.Equal(t, tt.enabled, log.Enabled(), "initial DEBUG must establish the documented state")
				t.Setenv("DEBUG", tt.updated)
				t.Setenv("ACTIONS_RUNNER_DEBUG", "true")
				t.Setenv("RUNNER_DEBUG", "1")
				assert.Equal(t, tt.enabled, log.Enabled(), "debug setting changes must not affect an existing logger")
			})
		})
	}
}

type loggerSpecFormattingProbe struct {
	calls *int
}

func (probe loggerSpecFormattingProbe) String() string {
	*probe.calls++
	return "formatted"
}

// TestSpec_DesignDecision_DisabledNoFormatting derives from README "Behavioral
// contracts": disabled Printf and Print return before formatting or I/O.
func TestSpec_DesignDecision_DisabledNoFormatting(t *testing.T) {
	output := runLoggerSpec(t, map[string]string{"DEBUG": "-*"}, func(t *testing.T) {
		log := logger.New("myapp:feature")
		require.False(t, log.Enabled(), "explicit exclusion must disable this logger")
		calls := 0
		probe := loggerSpecFormattingProbe{calls: &calls}
		log.Printf("%s", probe)
		log.Print(probe)
		assert.Zero(t, calls, "disabled methods must not invoke argument formatting")
	})
	assert.Empty(t, output, "disabled methods must not emit stderr output")
}

// TestSpec_PublicAPI_Output derives from README "Basic Usage", "Printf
// Interface", "Output Destination", and "Time Diff Tracking".
func TestSpec_PublicAPI_Output(t *testing.T) {
	for _, tt := range []struct {
		name  string
		write func(*logger.Logger)
		text  string
	}{
		{"Printf", func(log *logger.Logger) { log.Printf("Starting application with config: %s", "production") }, "Starting application with config: production"},
		{"Print", func(log *logger.Logger) { log.Print("Multiple", " ", "arguments") }, "Multiple arguments"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output := runLoggerSpec(t, map[string]string{"DEBUG": "*"}, func(t *testing.T) {
				log := logger.New("myapp:feature")
				require.True(t, log.Enabled(), "output case must exercise enabled logging")
				tt.write(log)
			})
			if *loggerSpecChild {
				return
			}
			assert.True(t, strings.HasPrefix(output, "myapp:feature "), "stderr output must include the namespace")
			assert.Contains(t, output, tt.text, "stderr output must contain the documented message")
			assert.True(t, strings.HasSuffix(output, "\n"), "each log message must end with a newline")
			assert.Equal(t, 1, strings.Count(output, "\n"), "one call must produce one message")
			assert.NotContains(t, output, "\x1b[", "DEBUG_COLORS=0 must disable ANSI styling")
			requireLogDurationSpec(t, strings.TrimSuffix(output, "\n"))
		})
	}
}

func requireLogDurationSpec(t *testing.T, line string) {
	t.Helper()
	index := strings.LastIndex(line, "+")
	require.NotEqual(t, -1, index, "each log message must include a +<duration> suffix")
	duration, err := time.ParseDuration(line[index+1:])
	require.NoError(t, err, "elapsed suffix must represent a duration")
	assert.GreaterOrEqual(t, duration, time.Duration(0), "elapsed duration must be nonnegative")
}

// TestSpec_PublicAPI_SlogHandler derives from README "slog Integration":
// handlers implement slog.Handler and do not retain attributes or groups.
func TestSpec_PublicAPI_SlogHandler(t *testing.T) {
	runLoggerSpec(t, map[string]string{"DEBUG": "-*"}, func(t *testing.T) {
		handler := logger.NewSlogHandler(logger.New("myapp:feature"))
		require.NotNil(t, handler, "NewSlogHandler must return the documented adapter")
		var _ slog.Handler = handler
		for _, level := range []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError} {
			assert.False(t, handler.Enabled(t.Context(), level), "disabled logger must disable slog level %s", level)
		}
		assert.Same(t, handler, handler.WithAttrs([]slog.Attr{slog.String("persistent", "ignored")}),
			"WithAttrs must return the receiver unchanged")
		assert.Same(t, handler, handler.WithGroup("ignored"),
			"WithGroup must return the receiver unchanged")
	})
}

// TestSpec_PublicAPI_SlogOutput derives from README "slog Integration":
// record attributes follow the message, levels use glyphs, and output is stderr.
func TestSpec_PublicAPI_SlogOutput(t *testing.T) {
	for _, tt := range []struct {
		name  string
		level slog.Level
		glyph string
	}{
		{"debug", slog.LevelDebug, "·"},
		{"info", slog.LevelInfo, "·"},
		{"warn", slog.LevelWarn, "⚠"},
		{"error", slog.LevelError, "✗"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output := runLoggerSpec(t, map[string]string{"DEBUG": "*"}, func(t *testing.T) {
				handler := logger.NewSlogHandler(logger.New("myapp:feature"))
				record := slog.NewRecord(time.Now(), tt.level, "using slog interface", 0)
				record.AddAttrs(slog.String("key", "value"))
				err := handler.WithAttrs([]slog.Attr{slog.String("persistent", "ignored")}).
					WithGroup("ignored").Handle(t.Context(), record)
				require.NoError(t, err, "documented slog record must be handled successfully")
			})
			if *loggerSpecChild {
				return
			}
			assert.Contains(t, output, tt.glyph+" using slog interface", "slog level must use its documented glyph")
			assert.Contains(t, output, "key=value", "record attributes must be formatted as key=value")
			assert.Greater(t, strings.Index(output, "key=value"), strings.Index(output, "using slog interface"),
				"record attributes must appear after the message")
			assert.NotContains(t, output, "persistent", "WithAttrs must not accumulate attributes")
			assert.NotContains(t, output, "ignored", "WithGroup must not accumulate groups")
		})
	}
}

// TestSpec_PublicAPI_NewSlogLoggerWithHandler derives from the README
// convenience-constructor usage example.
func TestSpec_PublicAPI_NewSlogLoggerWithHandler(t *testing.T) {
	output := runLoggerSpec(t, map[string]string{"DEBUG": "*"}, func(t *testing.T) {
		slogLogger := logger.NewSlogLoggerWithHandler(logger.New("myapp:feature"))
		require.NotNil(t, slogLogger, "convenience constructor must create a slog.Logger")
		slogLogger.Warn("something unusual happened", "count", 42)
	})
	if !*loggerSpecChild {
		assert.Contains(t, output, "⚠ something unusual happened", "README convenience example must emit a warning")
		assert.Contains(t, output, "count=42", "README convenience example must include the record attribute")
	}
}

// TestSpec_ThreadSafety_ConcurrentUse derives from README "Thread Safety".
// Enabled logging and the slog adapter execute concurrently; -race validates
// the documented freedom from data races.
func TestSpec_ThreadSafety_ConcurrentUse(t *testing.T) {
	const goroutines = 20
	output := runLoggerSpec(t, map[string]string{"DEBUG": "*"}, func(t *testing.T) {
		log := logger.New("myapp:feature")
		require.True(t, log.Enabled(), "concurrency case must exercise enabled output")
		slogLogger := logger.NewSlogLoggerWithHandler(log)
		var wg sync.WaitGroup
		for range goroutines {
			wg.Go(func() {
				log.Printf("concurrent %s", "printf")
				log.Print("concurrent", " ", "print")
				slogLogger.Info("concurrent slog")
				_ = log.Enabled()
			})
		}
		wg.Wait()
	})
	if !*loggerSpecChild {
		lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
		require.Len(t, lines, goroutines*3, "each concurrent call must emit an independent message")
		for _, line := range lines {
			assert.True(t, strings.HasPrefix(line, "myapp:feature "), "concurrent messages must retain their namespace")
			requireLogDurationSpec(t, line)
		}
	}
}
