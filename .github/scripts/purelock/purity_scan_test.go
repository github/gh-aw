package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReportWriters(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		write func(string, Report) error
		want  string
	}{
		{name: "JSON", write: writeJSON, want: `"functions_analyzed": 3`},
		{name: "summary", write: writeSummary, want: "Analyzed 3 functions"},
	} {
		for _, existing := range []bool{false, true} {
			name := tt.name + "/new"
			if existing {
				name = tt.name + "/existing"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "nested", "report")
				if existing {
					if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte("old report"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				for _, count := range []int{1, 3} {
					if err := tt.write(path, Report{FunctionsAnalyzed: count}); err != nil {
						t.Fatal(err)
					}
				}
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(data), tt.want) || !strings.HasSuffix(string(data), "\n") {
					t.Fatalf("unexpected report content: %q", data)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
					t.Fatalf("report permissions %o allow access beyond the owner", info.Mode().Perm())
				}
			})
		}
		t.Run(tt.name+"/invalid-parent", func(t *testing.T) {
			t.Parallel()
			parent := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(parent, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := tt.write(filepath.Join(parent, "report"), Report{}); err == nil {
				t.Fatal("expected an error when the parent is not a directory")
			}
		})
	}
}

func TestWriteReportReplacesSymlinkWithoutChangingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary by Windows environment")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	report := filepath.Join(dir, "report")
	if err := os.WriteFile(target, []byte("target contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, report); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	if err := writeReport(report, []byte("report contents")); err != nil {
		t.Fatal(err)
	}
	targetContents, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(targetContents) != "target contents" {
		t.Fatalf("symlink target was changed: %q", targetContents)
	}
	targetInfo, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if targetInfo.Mode().Perm() != 0o644 {
		t.Fatalf("symlink target permissions %o, want 644", targetInfo.Mode().Perm())
	}
	reportInfo, err := os.Lstat(report)
	if err != nil {
		t.Fatal(err)
	}
	if reportInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatal("report path still points to a symlink")
	}
	if reportInfo.Mode().Perm() != 0o600 {
		t.Fatalf("report permissions %o, want 600", reportInfo.Mode().Perm())
	}
	reportContents, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if string(reportContents) != "report contents" {
		t.Fatalf("report contents %q, want %q", reportContents, "report contents")
	}
}
