# Repository settings

`LoadRepoConfig(gitRoot)` reads `.github/workflows/aw.json`. A missing file or
unsupported filesystem returns defaults. `Parse(data)` accepts the same JSON
in memory. Both check version range syntax, work-queue settings, the schema
and setting values in that order. `json.Unmarshal` alone skips validation.

CLI startup uses `LoadForVersion(gitRoot, version)` to also enforce the range
against the running version. The compiler still owns caching, diagnostics,
effective overrides, pins and YAML rendering.

`CheckCompilerVersion` validates a version constraint and enforces it when a
version is supplied. `NormalizeUTCOffset` validates and normalizes a numeric
UTC offset. `ErrCompilerVersion` and `ErrWorkQueueConfig` identify version and
queue validation failures. `RepoConfigFileName` names the settings file, and
`DefaultActionFailureIssueExpiresHours` gives the default issue expiration.

The `workflow` package keeps its existing entry points and type aliases.
Go reflection now reports `github.com/github/gh-aw/pkg/workflow/repoconfig`
as the defining package of `RepoConfig`, `MaintenanceConfig`,
`MaintenanceCompileConfig`, `RepoProtectedFilesConfig`, `ContainerPinTarget`
and `RunsOnValue`. Values remain directly assignable across the two packages.
