package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/spf13/cobra"
)

func TestParseCommandParserParity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
	}{
		{"structures and scalar types", `---
if: "${{ github.event_name == 'workflow_dispatch' }}"
imports: []
on:
  workflow_dispatch:
    inputs:
      enabled:
        type: boolean
        default: false
        required: true
      count:
        type: number
        default: 42
      ratio:
        default: 1.25
      label:
        type: string
        default: "false"
      unset:
        default: null
      choice:
        type: choice
        options: [one, "2"]
unknown-field: preserved
---
# Body
{{#import missing-body.md}}
`},
		{"missing fields", "---\nname: Only a name\n---\nBody"},
		{"missing frontmatter", "# Markdown only\n"},
		{"empty content", ""},
		{"empty frontmatter", "---\n---\n"},
		{"null frontmatter is an error", "---\nnull\n---\n"},
		{"CRLF delimiters", "---\r\nif: false\r\non: push\r\n---\r\nBody\r\n"},
		{"no trailing newline", "---\nimports: []\non: {}\n---"},
		{"malformed YAML", "---\non: [unclosed\n---\n"},
		{"duplicate keys", "---\nif: true\nif: false\n---\n"},
		{"unclosed frontmatter", "---\non: push\n"},
		{"non-mapping frontmatter", "---\n- item\n---\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parsed, parseErr := parser.ExtractFrontmatterFromContent(tt.content)
			if tt.name == "null frontmatter is an error" && parseErr == nil {
				t.Fatal("expected top-level null frontmatter to fail")
			}
			for _, source := range []string{"file", "stdin"} {
				t.Run(source, func(t *testing.T) {
					cmd := NewParseCommand()
					var stdout, stderr bytes.Buffer
					cmd.SetOut(&stdout)
					cmd.SetErr(&stderr)
					cmd.SilenceErrors = true
					if source == "file" {
						path := filepath.Join(t.TempDir(), "workflow.md")
						if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
							t.Fatal(err)
						}
						cmd.SetArgs([]string{path})
					} else {
						cmd.SetIn(strings.NewReader(tt.content))
						cmd.SetArgs([]string{"-"})
					}
					err := cmd.Execute()
					if parseErr != nil {
						if err == nil || err.Error() != parseErr.Error() {
							t.Fatalf("error = %v, parser error = %v", err, parseErr)
						}
						if stdout.Len() != 0 {
							t.Fatalf("unexpected JSON on failure: %s", &stdout)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					if _, exists := parsed.Frontmatter["imports"]; exists {
						parsed.Frontmatter["resolved-imports"] = []string{}
					}
					expected, err := json.Marshal(parsed.Frontmatter)
					if err != nil {
						t.Fatal(err)
					}
					if stdout.String() != string(expected)+"\n" {
						t.Fatalf("JSON = %s, want %s", &stdout, expected)
					}
					if stderr.Len() != 0 {
						t.Fatalf("unexpected stderr: %s", &stderr)
					}
					if tt.name == "structures and scalar types" {
						var decoded map[string]any
						if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
							t.Fatal(err)
						}
						inputs := decoded["on"].(map[string]any)["workflow_dispatch"].(map[string]any)["inputs"].(map[string]any)
						for name, want := range map[string]any{
							"enabled": false, "count": float64(42), "ratio": 1.25, "label": "false", "unset": nil,
						} {
							if got := inputs[name].(map[string]any)["default"]; got != want {
								t.Errorf("%s default = %#v, want %#v", name, got, want)
							}
						}
					}
				})
			}
		})
	}
}

func TestParseCommandResolvedImports(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	files := map[string]string{
		"root.md":   "---\nname: root\nimports: [parent.md, leaf.md]\n---\n",
		"parent.md": "---\nimports: [leaf.md, deep.md]\n---\n",
		"leaf.md":   "---\nname: leaf\n---\n",
		"deep.md":   "---\nname: deep\n---\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{filepath.Join(dir, "root.md")},
		{"-", "--base-dir", dir},
	} {
		cmd := NewParseCommand()
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader(files["root.md"]))
		var output bytes.Buffer
		cmd.SetOut(&output)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Name     string   `json:"name"`
			Imports  []string `json:"imports"`
			Resolved []string `json:"resolved-imports"`
		}
		if err := json.Unmarshal(output.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		resolved := strings.Join(got.Resolved, ",")
		if got.Name != "root" || strings.Join(got.Imports, ",") != "parent.md,leaf.md" ||
			(resolved != "leaf.md,deep.md,parent.md" && resolved != "deep.md,leaf.md,parent.md") {
			t.Fatalf("unexpected output for %v: %s", args, &output)
		}
	}
}

func TestParseCommandRepositoryImports(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\nname: shared\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		imports  string
		resolved string
	}{
		{"repository only", "[owner/repo@main]", `[]`},
		{"multiple repositories", "[owner/repo, other/project@v1]", `[]`},
		{"mixed imports", "[owner/repo@main, shared.md]", `["shared.md"]`},
		{"object form", "{aw: [owner/repo@main, shared.md]}", `["shared.md"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content := "---\nname: root\nimports: " + tt.imports + "\n---\n"
			file := filepath.Join(dir, "root.md")
			if err := os.WriteFile(file, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{file}, {"-", "--base-dir", dir}} {
				cmd := NewParseCommand()
				cmd.SetArgs(args)
				cmd.SetIn(strings.NewReader(content))
				var output bytes.Buffer
				cmd.SetOut(&output)
				if err := cmd.Execute(); err != nil {
					t.Fatalf("parse %v: %v", args, err)
				}
				var got map[string]json.RawMessage
				if err := json.Unmarshal(output.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				original, err := parser.ExtractFrontmatterFromContent(content)
				if err != nil {
					t.Fatal(err)
				}
				wantImports, err := json.Marshal(original.Frontmatter["imports"])
				if err != nil {
					t.Fatal(err)
				}
				if string(got["imports"]) != string(wantImports) || string(got["resolved-imports"]) != tt.resolved {
					t.Fatalf("parse %v: got %s", args, &output)
				}
			}
		})
	}
}

func TestParseCommandResolveRepositories(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\nname: shared\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const sha = "0123456789abcdef0123456789abcdef01234567"
	originalResolve := resolveRefToSHAForHost
	t.Cleanup(func() { resolveRefToSHAForHost = originalResolve })
	var calls []string
	resolveRefToSHAForHost = func(_ context.Context, owner, repo, ref, host string) (string, error) {
		calls = append(calls, owner+"/"+repo+"@"+ref+"|"+host)
		if ref == "missing" {
			return "", errors.New("ref not found")
		}
		return sha, nil
	}

	content := "---\nimports:\n  aw: [owner/repo, owner/repo@v1, owner/repo@" + sha + ", shared.md, other/project@feature/branch]\n---\n"
	file := filepath.Join(dir, "root.md")
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := NewParseCommand()
	cmd.SetArgs([]string{file})
	cmd.SetOut(&bytes.Buffer{})
	if err := cmd.Execute(); err != nil || len(calls) != 0 {
		t.Fatalf("default parse: error = %v, resolver calls = %v", err, calls)
	}
	for _, args := range [][]string{{file, "--resolve-repositories"}, {"-", "--base-dir", dir, "--resolve-repositories"}} {
		calls = nil
		cmd := NewParseCommand()
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader(content))
		var output bytes.Buffer
		cmd.SetOut(&output)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("parse %v: %v", args, err)
		}
		var got struct {
			Imports  map[string][]string `json:"imports"`
			Resolved []string            `json:"resolved-imports"`
		}
		if err := json.Unmarshal(output.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := "shared.md,owner/repo@" + sha + ",other/project@" + sha
		if strings.Join(got.Resolved, ",") != want || len(got.Imports["aw"]) != 5 {
			t.Fatalf("parse %v: got %s, want resolved-imports %s", args, &output, want)
		}
		wantCalls := "owner/repo@main|,owner/repo@v1|,owner/repo@" + sha + "|,other/project@feature/branch|"
		if strings.Join(calls, ",") != wantCalls {
			t.Fatalf("resolver calls = %v, want %s", calls, wantCalls)
		}
	}

	for _, spec := range []string{"owner/repo@missing", "owner/repo@-bad", "owner/repo@", "bad!/repo@main"} {
		cmd := NewParseCommand()
		cmd.SetArgs([]string{"-", "--base-dir", dir, "--resolve-repositories"})
		cmd.SetIn(strings.NewReader("---\nimports: [" + spec + "]\n---\n"))
		cmd.SilenceErrors = true
		var output bytes.Buffer
		cmd.SetOut(&output)
		if err := cmd.Execute(); err == nil || output.Len() != 0 {
			t.Errorf("parse %q: error = %v, output = %s", spec, err, &output)
		}
	}
}

func TestParseRepositoryImportPinnedSHA(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	got, err := resolveParseRepositoryImport(context.Background(), "owner/repo@"+sha)
	if err != nil || got != "owner/repo@"+sha {
		t.Fatalf("got %q, error %v", got, err)
	}
}

func TestParseCommandImportErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cycle.md"), []byte("---\nimports: [cycle.md]\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.md"), []byte("---\nimports: [unclosed\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{
		"---\nimports: [missing.md]\n---\n",
		"---\nimports: [cycle.md]\n---\n",
		"---\nimports: [broken.md]\n---\n",
		"---\nimports: [owner/repo@main, missing.md]\n---\n",
		"---\nimports: []\nresolved-imports: keep\n---\n",
	} {
		cmd := NewParseCommand()
		cmd.SetArgs([]string{"-", "--base-dir", dir})
		cmd.SetIn(strings.NewReader(content))
		cmd.SilenceErrors = true
		var output bytes.Buffer
		cmd.SetOut(&output)
		if err := cmd.Execute(); err == nil || output.Len() != 0 {
			t.Fatalf("expected error and no output for %q: error = %v, output = %s", content, err, &output)
		}
	}
}

func TestParseCommandErrors(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{nil, {"-", "extra"}, {filepath.Join(t.TempDir(), "missing.md")}} {
		cmd := NewParseCommand()
		cmd.SetArgs(args)
		cmd.SilenceErrors = true
		var output bytes.Buffer
		cmd.SetOut(&output)
		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for arguments %v", args)
		}
		if output.Len() != 0 {
			t.Fatalf("unexpected output for arguments %v: %s", args, &output)
		}
	}

	sentinel := errors.New("I/O failure")
	t.Run("stdin read", func(t *testing.T) {
		cmd := NewParseCommand()
		cmd.SetArgs([]string{"-"})
		cmd.SetIn(parseFailingIO{sentinel})
		cmd.SilenceErrors = true
		var output bytes.Buffer
		cmd.SetOut(&output)
		if err := cmd.Execute(); !errors.Is(err, sentinel) || output.Len() != 0 {
			t.Fatalf("error = %v, output = %s", err, &output)
		}
	})
	t.Run("stdout write", func(t *testing.T) {
		cmd := NewParseCommand()
		cmd.SetArgs([]string{"-"})
		cmd.SetIn(strings.NewReader("# Body"))
		cmd.SetOut(parseFailingIO{sentinel})
		cmd.SilenceErrors = true
		if err := cmd.Execute(); !errors.Is(err, sentinel) {
			t.Fatalf("error = %v, want I/O failure", err)
		}
	})
}

func TestParseCommandSkipsRootHook(t *testing.T) {
	t.Parallel()

	root := &cobra.Command{
		Use: "gh-aw",
		PersistentPreRun: func(*cobra.Command, []string) {
			t.Fatal("parse must not run the project configuration hook")
		},
	}
	var stderr, stdout bytes.Buffer
	root.SetOut(&stderr)
	cmd := NewParseCommand()
	cmd.SetOut(&stdout)
	root.AddCommand(cmd)
	root.SetIn(strings.NewReader("---\nif: false\n---\n"))
	root.SetArgs([]string{"parse", "-"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "{\"if\":false}\n" || stderr.Len() != 0 {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

type parseFailingIO struct {
	err error
}

func (f parseFailingIO) Read([]byte) (int, error)  { return 0, f.err }
func (f parseFailingIO) Write([]byte) (int, error) { return 0, f.err }
