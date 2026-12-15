# memory Package

The `memory` feature owns decoding, validation, and resolution of workflow
memory settings: cache, drive, comment, repository, and ledger memory.

`Section` carries raw authored values and presence information. `Decode`
produces a `Config`; `Resolve` applies workflow-dependent defaults and
cross-storage rules using `ResolveOptions`. `Config.DryRun` suppresses
cache and drive writes.

Repository memory uses `RepoConfig` and `RepoEntry`; `DecodeRepo`,
`ValidateBranchPrefix`, and `ValidateFileGlobPatterns` handle its input.
Ledger configuration is decoded with `DecodeLedger`; `LedgerBranchName`
and `ValidateLedgerSchema` support ledger setup and validation.
