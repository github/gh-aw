package cli

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// minuteTimeoutValue preserves integer-minute flags while accepting whole-minute durations.
type minuteTimeoutValue struct {
	pflag.Value
}

func (v minuteTimeoutValue) Type() string {
	return "minutes"
}

func (v minuteTimeoutValue) Set(value string) error {
	if minutes, err := parseTimeoutMinutes(value); err == nil {
		return v.Value.Set(strconv.FormatInt(minutes, 10))
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration%time.Minute != 0 {
		return errors.New("must be an integer number of minutes or a whole-minute duration like \"5m\" or \"1h\"")
	}
	return v.Value.Set(strconv.FormatInt(int64(duration/time.Minute), 10))
}

func parseTimeoutMinutes(value string) (int64, error) {
	unsigned := strings.TrimPrefix(strings.TrimPrefix(value, "+"), "-")
	if len(unsigned) > 1 && unsigned[0] == '0' && strings.ContainsRune("xXoObB", rune(unsigned[1])) {
		return strconv.ParseInt(value, 0, 0)
	}
	if !validDecimalGrouping(unsigned) {
		return strconv.ParseInt(value, 10, 0)
	}
	sign := value[:len(value)-len(unsigned)]
	return strconv.ParseInt(sign+strings.ReplaceAll(unsigned, "_", ""), 10, 0)
}

// validDecimalGrouping reports whether s is digits with single underscores only between digits.
func validDecimalGrouping(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
		case c == '_' && i > 0 && i < len(s)-1 && s[i-1] != '_' && s[i+1] != '_':
		default:
			return false
		}
	}
	return true
}

type durationTimeoutValue struct {
	pflag.Value
}

func (v durationTimeoutValue) Set(value string) error {
	if minutes, err := parseTimeoutMinutes(value); err == nil {
		value = strconv.FormatInt(minutes, 10) + "m"
	}
	return v.Value.Set(value)
}

func allowMinuteDurationTimeout(cmd *cobra.Command) {
	flag := cmd.Flags().Lookup("timeout")
	flag.Value = durationTimeoutValue{Value: flag.Value}
}

func addMinuteTimeoutFlag(cmd *cobra.Command, defaultValue int, usage string) {
	cmd.Flags().Int("timeout", defaultValue, "Accepts integer minutes or whole-minute durations (e.g. 10 or 1h). "+usage)
	flag := cmd.Flags().Lookup("timeout")
	flag.Value = minuteTimeoutValue{Value: flag.Value}
	flag.DefValue = (time.Duration(defaultValue) * time.Minute).String()
}

const engineFlagHelpList = "copilot, claude, codex, gemini, pi, agy (experimental)"

const (
	EngineFlagOverrideUsage = "Override AI engine (" + engineFlagHelpList + ")"
	EngineFlagFilterUsage   = "Filter logs by AI engine (" + engineFlagHelpList + ")"
	repoHostUsage           = "Target repository ([HOST/]owner/repo format)"
	repoNoHostUsage         = "Target repository (owner/repo format only; GHES host prefixes are not supported; select the host separately with GH_HOST)"
)

// addEngineFlag adds the --engine/-e flag to a command.
// This flag allows overriding the AI engine type.
func addEngineFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("engine", "e", "", EngineFlagOverrideUsage)
}

// addEngineFilterFlag adds the --engine/-e flag to a command for filtering.
// This flag allows filtering results by AI engine type.
func addEngineFilterFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("engine", "e", "", EngineFlagFilterUsage)
}

// addRepoFlag adds the --repo/-r flag to a command.
// This flag allows specifying a target repository.
func addRepoFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("repo", "r", "", repoHostUsage+". Defaults to current repository")
}

// addOutputFlag adds the --output/-o flag to a command.
// This flag allows specifying an output directory for generated files.
func addOutputFlag(cmd *cobra.Command, defaultValue string) {
	cmd.Flags().StringP("output", "o", defaultValue, "Output directory for generated files")
}

// addJSONFlag adds the --json/-j flag to a command.
// This flag enables JSON output format.
func addJSONFlag(cmd *cobra.Command) {
	cmd.Flags().BoolP("json", "j", false, "Output results in JSON format")
}

// addSecurityScannerFlag adds the --no-security-scanner flag and its deprecated
// --disable-security-scanner alias to a command.
func addSecurityScannerFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("no-security-scanner", false, "Skip security scanning of workflow markdown content")
	cmd.Flags().Bool("disable-security-scanner", false, "Skip security scanning of workflow markdown content")
	_ = cmd.Flags().MarkDeprecated("disable-security-scanner", "use --no-security-scanner instead")
}

// resolveDeprecatedBoolFlag returns true if either the newName flag or the
// deprecated oldName flag is set on cmd. It is intended for cases where a flag
// has been renamed: callers register both names and use this helper to collapse
// them into a single effective value.
func resolveDeprecatedBoolFlag(cmd *cobra.Command, newName, oldName string) bool {
	newVal, _ := cmd.Flags().GetBool(newName)
	oldVal, _ := cmd.Flags().GetBool(oldName)
	return newVal || oldVal
}
