// Package toolconfig reads individual built-in tool values into workflow model
// types. Use GitHub, Bash or Playwright when inspecting a single declaration
// before compiler defaults, engine adjustments or installation. The caller
// distinguishes absent keys from explicit nulls and checks disabled tools.
//
// Imported MCP servers can shadow built-ins. A recognized MCP type or the
// presence of command, url or container identifies a server (model.HasMCPConfig).
// Playwright returns nil for such servers; GitHub retains extension fields and
// omits the built-in read-only default when no explicit setting was provided.
package toolconfig
