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

`RepoConfig.IsAutoUpgradeEnabled` is opt-in. `IsHelpCommandEnabled` and
`IsLockFileLogoEnabled` default to enabled. `ActionFailureIssueExpiresHours`
returns the configured positive expiration or the default of 168 hours;
`IsActionFailureIssueExpiresExplicit` reports whether it was explicitly set.
`MaintenanceConfig.IsLabelTriggerEnabled` is opt-in, while `IsJobDisabled`
compares job names ignoring case, surrounding whitespace, and the difference
between underscores and hyphens.

`RepoConfig.UnmarshalJSON` handles the polymorphic maintenance and auto-upgrade
settings but does not perform the validation provided by `Parse`.
`RunsOnValue.UnmarshalJSON` accepts a runner string or an array of strings.

The `workflow` package keeps its existing entry points and type aliases.
Go reflection now reports `github.com/github/gh-aw/pkg/workflow/repoconfig`
as the defining package of `RepoConfig`, `MaintenanceConfig`,
`MaintenanceCompileConfig`, `RepoProtectedFilesConfig`, `ContainerPinTarget`
and `RunsOnValue`. Values remain directly assignable across the two packages.
