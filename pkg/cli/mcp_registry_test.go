//go:build !integration

package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPRegistryClient_SearchServers(t *testing.T) {
	t.Parallel()
	// Create a test server that mocks the MCP registry API
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/servers" {
			t.Errorf("Expected path /servers, got %s", r.URL.Path)
		}

		// Return mock response with v0.1 structure based on official specification
		response := `{
			"servers": [
				{
					"server": {
						"name": "io.github.makenotion/notion-mcp-server",
						"description": "MCP server for Notion integration",
						"version": "1.0.0",
						"repository": {
							"url": "https://github.com/example/notion-mcp",
							"source": "github"
						},
						"packages": [
							{
								"registryType": "npm",
								"identifier": "notion-mcp",
								"version": "1.0.0",
								"runtimeHint": "node",
								"transport": {
									"type": "stdio"
								},
								"packageArguments": [
									{
										"type": "positional",
										"value": "notion-mcp"
									}
								],
								"environmentVariables": [
									{
										"name": "NOTION_TOKEN",
										"description": "Notion API token",
										"isRequired": true,
										"isSecret": true
									}
								]
							}
						]
					},
					"_meta": {
						"io.modelcontextprotocol.registry/official": {
							"status": "active",
							"publishedAt": "2025-01-01T10:30:00Z",
							"isLatest": true
						}
					}
				}
			]
		}`

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(response))
	}))
	defer testServer.Close()

	// Create client with test server URL
	client := NewMCPRegistryClient(testServer.URL)

	// Test search
	servers, err := client.SearchServers(context.Background(), "notion")
	if err != nil {
		t.Fatalf("SearchServers failed: %v", err)
	}

	if len(servers) != 1 {
		t.Fatalf("Expected 1 server, got %d", len(servers))
	}

	mcpServer := servers[0]
	if mcpServer.Name != "io.github.makenotion/notion-mcp-server" {
		t.Errorf("Expected server name 'io.github.makenotion/notion-mcp-server', got '%s'", mcpServer.Name)
	}

	if mcpServer.Transport != "stdio" {
		t.Errorf("Expected transport 'stdio', got '%s'", mcpServer.Transport)
	}

	if mcpServer.Command != "notion-mcp" {
		t.Errorf("Expected command 'notion-mcp', got '%s'", mcpServer.Command)
	}

	if len(mcpServer.Args) != 1 || mcpServer.Args[0] != "notion-mcp" {
		t.Errorf("Expected args ['notion-mcp'], got %v", mcpServer.Args)
	}
}

func TestNewMCPRegistryClient_DefaultURL(t *testing.T) {
	t.Parallel()
	client := NewMCPRegistryClient("")
	expectedURL := "https://api.mcp.github.com/v0.1"
	if client.registryURL != expectedURL {
		t.Errorf("Expected default registry URL '%s', got '%s'", expectedURL, client.registryURL)
	}
}

func TestMCPRegistryClient_SearchServers_RejectsOversizedResponse(t *testing.T) {
	t.Parallel()
	chunk := []byte(strings.Repeat(" ", 1<<20))
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		for written := 0; written <= mcpRegistryMaxResponseBytes; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer testServer.Close()

	client := NewMCPRegistryClient(testServer.URL)
	_, err := client.SearchServers(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for oversized registry response")
	}
	if !strings.Contains(err.Error(), "size limit") {
		t.Errorf("expected size limit error, got: %v", err)
	}
}

func TestMCPRegistryClient_SearchServers_TruncatesErrorBody(t *testing.T) {
	t.Parallel()
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("x", 1<<20)))
	}))
	defer testServer.Close()

	client := NewMCPRegistryClient(testServer.URL)
	_, err := client.SearchServers(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for non-200 registry response")
	}
	if len(err.Error()) > mcpRegistryMaxErrorBodyBytes+256 {
		t.Errorf("error message not truncated: %d bytes", len(err.Error()))
	}
}

func TestNewMCPRegistryClient_CustomURL(t *testing.T) {
	t.Parallel()
	customURL := "https://custom.registry.com/v1"
	client := NewMCPRegistryClient(customURL)
	if client.registryURL != customURL {
		t.Errorf("Expected custom registry URL '%s', got '%s'", customURL, client.registryURL)
	}
}
