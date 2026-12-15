# sandbox Package

The `sandbox` feature decodes and validates sandbox configuration for the
agent and MCP gateway.

`Decode` and `DecodeImport` read authored and imported settings; `Resolve`
merges them into a `Config`. `IsSupportedType` and `IsSupportedRuntime`
identify supported profiles. Validation covers strict-mode restrictions,
mounts, memory limits, host ports, and gateway environment variables;
`ValidationError` and `ConfigError` describe invalid settings.
