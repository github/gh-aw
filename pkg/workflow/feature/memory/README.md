# memory Package

> Configuration, defaults, and validation for persistent agent memory tools.

## Overview

`memory` owns decoding, defaults, validation, and dry-run rules for the
persistent storage tools `cache-memory`, `drive-memory`, `comment-memory`,
`repo-memory`, and `ledger`. It centralizes field names, limits, and
configuration rules so the compiler and handlers interpret these features
consistently.

The package also provides cache and ledger identifiers, branch-name helpers,
and validation for embedded ledger configuration. Storage backends and
generated workflow steps remain outside this package.

The parent [`workflow` package specification](../../README.md) describes
compiler integration.
