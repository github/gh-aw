// Package toolconfig decodes tool declarations into workflow model types.
// Decode records disabled and invalid settings without applying defaults.
// The compiler checks engine support before adjusting tools, then decodes
// effective settings separately from feature-owned memory, work queue and LSP.
// Use GitHub, Bash or Playwright when inspecting a single declaration
// before compiler defaults, engine adjustments or installation. The caller
// distinguishes absent keys from explicit nulls and checks disabled tools.
//
// Imported MCP servers can shadow built-ins. A recognized MCP type or the
// presence of command, url or container identifies a server (model.HasMCPConfig).
// Playwright returns nil for such servers; GitHub retains extension fields and
// omits the built-in read-only default when no explicit setting was provided.
package toolconfig
