# conditions Package

> Parsing, constructing, simplifying, and validating GitHub Actions expressions.

## Overview

`conditions` builds, simplifies, and validates GitHub Actions expressions.
`ParseExpression` converts source text into a condition tree, while builders
and expression nodes support programmatic construction. The package also
provides reference and credential-expression checks used by workflow
validation.

Expression strings are parsed as Actions syntax; this package does not execute
them or resolve values from a workflow run. The parent
[`workflow` package specification](../README.md) describes compiler use.

## API areas

The public API includes `ConditionNode` implementations and builders,
`ParseExpression`, `OptimizeExpression`, formatting helpers such as
`BreakLongExpression`, and validators for expression references, syntax,
environment values, and credential policies.
