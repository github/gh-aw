# actioncache Package

> Caching and resolution helpers for GitHub Actions references and advisories.

## Overview

`actioncache` provides shared action metadata caching, reference resolution,
commit reachability checks, and advisory lookup support. `ActionCache` stores
repository-local resolution data; resolvers use it to avoid repeating
upstream lookups while preserving the distinction between cached metadata and
verified pins.

The package also exposes action advisory checkers and helpers for parsing
references and version constraints. Network clients and compiler policy are
provided by callers. See the parent
[`workflow` package specification](../README.md) for compiler usage.
