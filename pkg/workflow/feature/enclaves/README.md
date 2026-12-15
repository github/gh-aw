# enclaves Package

The `enclaves` feature decodes and validates enclave executor configuration,
including repository entries, dynamic policy, and standalone HTTP servers.

`Decode` returns a `Config` containing `Entry` values. `DynamicPolicy`,
`ServerConfig`, and `ServerLimits` describe the corresponding settings.
`DefaultAgentGitHubTools` supplies the default GitHub tool selection.
