# ADR-91564: Installation Steps Declare What They Install

**Date**: 2026-12-22
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**PR**: [#91564](https://github.com/github/gh-aw/pull/91564)
**Issue**: [#91548](https://github.com/github/gh-aw/issues/91548)

## Context

Engine and runtime installers return raw `[]GitHubActionStep` line slices. Code that needs to know what an installation contains has to rediscover it from text:

- Threat detection checks for an existing Node.js setup step by its display name (`Setup Node.js`) and for the AWF firewall binary by its script name (`install_awf_binary.sh`).
- The ARC/DinD runner path step follows Node.js setup and recovers that step's `if:` condition by parsing its YAML.

Because these checks depend on names and script text, renaming the Node.js step can make detection install Node.js a second time. Each consumer also keeps its own matcher, so the matchers can drift apart.

Forces:

- Lock files must stay unchanged for every engine, with and without detection, on standard and ARC runners (acceptance criterion of #91548).
- The public `GetInstallationSteps` method must keep its signature (non-goal of #91548).
- Engines that return finished steps, including imported ones, must keep working.

## Decision

Each installation step carries metadata, set at the point where the step is built:

- `installation` is a slice of `installStep{lines, kind, condition}`. `kind` is `installNode`, `installAWF`, or `installOther`.
- Internal `getInstallationSteps` methods return `installation`. The Node.js setup step is tagged `installNode` with its effective `condition`. The AWF binary step is tagged `installAWF`. Other steps stay `installOther`.
- The public `GetInstallationSteps` method returns `.actions()`, so its signature does not change.
- Threat detection and the ARC Node.js path step read `kind` and `condition` from the structure. They do not read display names or script text.
- `acceptInstallation` recognizes Node.js and AWF once for engines that implement only the public method and for finished actions passed to the public npm helper.
- Imported detector setup supplies its gate when building runtimes, the ARC redirect and the harness. `acceptConditionalAction` combines that gate with any existing condition when accepting finished installer actions. Bundled detector setup keeps its existing conditions.

## Alternatives Considered

1. **Keep text matching at each consumer (status quo).** Rejected. The issue shows that renaming a step or script changes behavior, and each consumer keeps its own matcher.
2. **Classify every step by text in one central classifier.** Rejected as the main mechanism. It removes the duplicated matchers, but behavior still depends on display names and script names. It is kept only as the adapter for finished steps that engines cannot tag.
3. **Change the public `GetInstallationSteps` to return structured installations.** Rejected. The issue lists public engine methods as a non-goal, and every external implementer would have to change.

## Consequences

Positive:

- Renaming the Node.js setup step no longer causes a second Node.js install during detection.
- The ARC path step uses the same condition as Node.js setup, so it no longer parses that condition from YAML.
- New engines declare what their installation includes, so contributors do not need to match names.

Negative:

- Two representations coexist: the typed `installation` internally, and `[]GitHubActionStep` at public and imported boundaries. The compatibility adapter still matches text for finished steps.
- Each engine must tag its own Node.js and AWF steps. An untagged step is treated as `installOther`, so a missed tag fails silently rather than loudly.

## Verification

All 24 compiled lock files matched their pre-change hashes: six built-in engines on standard and ARC/DinD runners, each with and without detection.

Drafted by Design Decision Gate and reviewed by the PR author.
