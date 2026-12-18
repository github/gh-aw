package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/gitutil"
)

type valueGit struct {
	ctx    context.Context
	dir    string
	budget *valueEvidenceBudget
}

func (g valueGit) run(args ...string) (string, error) {
	output, err := g.output(args...)
	return strings.TrimRight(string(output), "\r\n"), err
}

func (g valueGit) output(args ...string) ([]byte, error) {
	cmd := exec.CommandContext(g.ctx, "git", append([]string{"--no-pager"}, args...)...)
	cmd.Dir = g.dir
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
	output, err := valueCommandOutput(cmd, valueCommandLimit)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("git: %w: %s", err, valueDisplayText(strings.TrimSpace(string(exit.Stderr))))
		}
		return nil, err
	}
	return output, nil
}

func (g valueGit) prepare(definition valueMeasurementDefinition, ref string, end time.Time) (string, error) {
	if err := gitutil.ValidateGitRef(ref); err != nil {
		return "", err
	}
	remote, err := g.run("remote", "get-url", "origin")
	if err != nil {
		return "", err
	}
	repository := path.Join(definition.Host, definition.Repository)
	if remote != "https://"+repository && remote != "https://"+repository+".git" &&
		remote != "git@"+definition.Host+":"+definition.Repository+".git" && remote != "ssh://git@"+repository+".git" {
		return "", fmt.Errorf("value requires a checkout with origin pointing to %s", repository)
	}
	shallow, err := g.run("rev-parse", "--is-shallow-repository")
	if err != nil {
		return "", err
	}
	if shallow != "false" {
		return "", errors.New("value requires full Git history; use a full checkout (the command never fetches history)")
	}
	tip, err := g.run("rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve --ref: %w", err)
	}
	if !gitutil.IsValidFullSHA(tip) {
		return "", errors.New("--ref did not resolve to a full commit SHA")
	}
	clock, err := g.run("show", "-s", "--format=%cI", tip)
	if err != nil {
		return "", err
	}
	at, err := time.Parse(time.RFC3339, clock)
	if err != nil || at.Before(end) {
		return "", errors.New("--ref does not cover --end; select an up-to-date main-history ref")
	}
	return tip, nil
}

func (g valueGit) snapshot(measurement valueMeasurement, tip string, at time.Time) (valueSnapshot, error) {
	sha, err := g.run("rev-list", "--first-parent", "-1", "--before="+at.Format(time.RFC3339), tip)
	if err != nil {
		return valueSnapshot{}, err
	}
	if sha == "" {
		return valueSnapshot{}, fmt.Errorf("no main-history snapshot at %s; full history is required", at.Format(time.RFC3339))
	}
	snapshot, err := g.measure(measurement, sha)
	snapshot.At = at
	return snapshot, err
}

type valueSurvival struct {
	Through time.Time `json:"through"`
	Commits int       `json:"commits"`
	Files   int       `json:"files"`
	Touched int       `json:"touched"`
	// Intact reports that every line the merge changed still stands at the window end. Later commits
	// may touch the same files, beside those lines, without undoing it.
	Intact bool `json:"intact"`
}

func (g valueGit) changedPaths(base, sha string) ([]string, error) {
	files, err := g.run("diff-tree", "--no-commit-id", "--name-only", "-r", "-z", base, sha)
	if err != nil || files == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(files, "\x00"), "\x00"), nil
}

func (g valueGit) survival(tip, base, sha string, end time.Time, policy ...valueWindowPolicy) (valueSurvival, error) {
	result := valueSurvival{Through: end}
	endSHA, err := g.run("rev-list", "--first-parent", "-1", "--before="+end.Format(time.RFC3339), tip)
	if err != nil {
		return result, err
	}
	if endSHA == "" {
		return result, errors.New("survival window has no end commit")
	}
	commits, err := g.run("rev-list", "--first-parent", sha+".."+endSHA)
	if err != nil {
		return result, err
	}
	paths, err := g.changedPaths(base, sha)
	if err != nil {
		return result, err
	}
	if len(paths) == 0 {
		return result, errors.New("merge has no changed files; survival evidence is unavailable")
	}
	// Literal pathspecs keep filenames containing glob syntax from widening the check.
	args := []string{"log", "--first-parent", "--format=%H", sha + ".." + endSHA, "--"}
	for _, path := range paths {
		args = append(args, ":(literal)"+path)
	}
	touched, err := g.run(args...)
	if err != nil {
		return result, err
	}
	result.Commits, result.Files, result.Touched = valueLineCount(commits), len(paths), valueLineCount(touched)
	result.Intact = result.Touched == 0
	survivalPolicy := defaultValueWindowPolicy().Survival
	if len(policy) > 0 {
		survivalPolicy = policy[0].resolved().Survival
	}
	if !result.Intact && survivalPolicy == "merged_change" {
		if result.Intact, err = g.mergedChangeIntact(base, sha, endSHA, paths); err != nil {
			return result, err
		}
	}
	return result, nil
}

// valueDiffArgs pins diff output against user configuration (color, external drivers, textconv, rename detection, relative paths).
var valueDiffArgs = []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-relative"}

// mergedChangeIntact reports whether every line the merge changed (base..sha) still stands at end.
// It compares hunk locations in the merge's own coordinates, so identical content elsewhere in a file
// can never stand in for a reverted change. Edits and insertions beside the merge's lines leave it intact.
func (g valueGit) mergedChangeIntact(base, sha, end string, paths []string) (bool, error) {
	args := append(slices.Clone(valueDiffArgs), "--name-only", "-z", sha, end, "--")
	for _, path := range paths {
		args = append(args, ":(literal)"+path)
	}
	later, err := g.run(args...)
	if err != nil || later == "" {
		return err == nil, err
	}
	for path := range strings.SplitSeq(strings.TrimSuffix(later, "\x00"), "\x00") {
		merged, err := g.diffHunks(base, sha, path)
		if err != nil || merged == nil {
			return false, err
		}
		after, err := g.diffHunks(sha, end, path)
		if err != nil || after == nil || valueHunksOverlap(merged, after) {
			return false, err
		}
	}
	return true, nil
}

// valueHunk is one -U0 hunk: lines [Old, Old+OldLines) replaced by [New, New+NewLines); a zero count
// marks the gap after that line.
type valueHunk struct{ Old, OldLines, New, NewLines int }

// diffHunks returns the zero-context hunks for one path, or nil when the change is binary and has no line hunks.
func (g valueGit) diffHunks(from, to, path string) ([]valueHunk, error) {
	stat, err := g.run(append(slices.Clone(valueDiffArgs), "--numstat", from, to, "--", ":(literal)"+path)...)
	if err != nil || strings.HasPrefix(stat, "-\t-\t") {
		return nil, err
	}
	patch, err := g.run(append(slices.Clone(valueDiffArgs), "-U0", from, to, "--", ":(literal)"+path)...)
	if err != nil {
		return nil, err
	}
	hunks := []valueHunk{}
	for line := range strings.SplitSeq(patch, "\n") {
		if !strings.HasPrefix(line, "@@ -") {
			continue
		}
		var h valueHunk
		ranges := strings.Fields(line)
		if len(ranges) < 3 {
			return nil, fmt.Errorf("unexpected diff hunk header %q", line)
		}
		if h.Old, h.OldLines, err = valueHunkRange(ranges[1], "-"); err == nil {
			h.New, h.NewLines, err = valueHunkRange(ranges[2], "+")
		}
		if err != nil {
			return nil, err
		}
		hunks = append(hunks, h)
	}
	return hunks, nil
}

func valueHunkRange(field, sign string) (int, int, error) {
	start, count, found := strings.Cut(strings.TrimPrefix(field, sign), ",")
	n, err := strconv.Atoi(start)
	if err != nil || !strings.HasPrefix(field, sign) {
		return 0, 0, fmt.Errorf("unexpected diff hunk range %q", field)
	}
	if !found {
		return n, 1, nil
	}
	c, err := strconv.Atoi(count)
	return n, c, err
}

// valueHunksOverlap reports whether a later change (old side, in the merge's coordinates) alters any line the
// merge produced (new side), deletes across it, or inserts at the gap a merge deletion left.
func valueHunksOverlap(merged, later []valueHunk) bool {
	for _, m := range merged {
		for _, l := range later {
			switch {
			case m.NewLines > 0 && l.OldLines > 0:
				if l.Old <= m.New+m.NewLines-1 && m.New <= l.Old+l.OldLines-1 {
					return true
				}
			case m.NewLines > 0: // later insertion strictly between two merged lines
				if m.New <= l.Old && l.Old < m.New+m.NewLines-1 {
					return true
				}
			case l.OldLines > 0: // later edit to a line bordering the merge's deletion
				if l.Old <= m.New+1 && m.New <= l.Old+l.OldLines-1 {
					return true
				}
			default: // both are pure gaps: a later insertion where the merge deleted lines
				if l.Old == m.New {
					return true
				}
			}
		}
	}
	return false
}

func valueLineCount(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}
