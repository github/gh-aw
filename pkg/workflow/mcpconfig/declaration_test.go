//go:build !integration

package mcpconfig

import (
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
)

func TestDeclarationAndConnection(t *testing.T) {
	raw := map[string]any{"command": "npx", "args": []any{"example", "--stdio"}}
	conn, err := DecodeConnection(raw, "example")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example", "--stdio"}
	if conn.Container != constants.DefaultNodeAlpineLTSImage || conn.Entrypoint != "npx" ||
		conn.Command != "" || len(conn.Args) != 0 || !slices.Equal(conn.EntrypointArgs, want) {
		t.Fatalf("unexpected container settings: %+v", conn)
	}
	if decl := ReadDeclaration(raw); decl.Command != "npx" || decl.Container != "" || !slices.Equal(decl.Args, want) {
		t.Fatalf("changed declaration: %+v", decl)
	}

	remote := map[string]any{"url": "https://example.org/mcp"}
	http, err := DecodeConnection(remote, "github")
	if err != nil || http.Type != "http" || http.URL != remote["url"] {
		t.Fatalf("URL inference: %+v, %v", http, err)
	}
	remote["extension"] = true
	inventory := DecodeInventory(map[string]any{"github": remote})
	if decl := inventory["github"]; decl == nil || decl.Type != "" || decl.CustomFields["extension"] != true {
		t.Fatalf("lost custom declaration: %+v", decl)
	}
	if _, err := DecodeConnection(remote, "github"); err == nil {
		t.Fatal("connection accepted unknown property")
	}
}
