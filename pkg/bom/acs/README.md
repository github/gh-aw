# ACS AgBOM schema pin

These unmodified ACS v0.1.0 schemas and upstream sample are pinned to
[`900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4`](https://github.com/GenAI-Security-Project/agent-control-standard/tree/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4).
See the pinned [Inspect specification](https://github.com/GenAI-Security-Project/agent-control-standard/blob/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4/docs/spec/inspect/README.md).
The schemas are under `specification/v0.1.0/`; the sample is under
`docs/spec/inspect/agbom-viewer/examples/` upstream. Validation is offline.

## Go reference conformance vectors

`testdata/jcs/` mirrors `reference-implementations/agt-go/internal/jcs/testdata/`
at the same ACS revision: six paired JSON inputs and canonical outputs, plus
`es6-numbers.txt.gz`, the first 5,000 binary64/ECMAScript number vectors.
These fixtures originate from Anders Rundgren's
[JSON Canonicalization reference implementation](https://github.com/cyberphone/json-canonicalization/tree/19d51d7fe467d4706a3ff08adf8a748f29fc21e0),
Copyright 2018 Anders Rundgren, licensed under Apache-2.0 (see [LICENSE](LICENSE)).
The package tests use the fixtures as data only; they do not run the upstream
Guardian, import its Go implementation, or fetch anything at test time.
