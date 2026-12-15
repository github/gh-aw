# observability Package

The `observability` feature decodes OTLP configuration, merges imported
settings, resolves metadata references, and validates effective endpoints.

`Decode` reads authored settings into a `Config`; `Resolve` produces
`Resolved` settings with defaults and import precedence applied.
`ResolvedEndpoint` represents an effective collector endpoint.
`NormalizeHeadersForEndpoint`, `EncodeEndpoints`, `AllHeaders`,
`EncodeAttributes`, and `GoogleWIFAudiences` prepare resolved values for
runtime configuration. `Resolved.DryRun` suppresses telemetry.
