# ADR-91656: Use Event Checkout and a Locked Pi Detector SDK for Threat Detection

- **Status**: Draft
- **Date**: 2026-12-22
- **Pull Request**: [#91656](https://github.com/github/gh-aw/pull/91656)

## Context

Threat detection replays the agent's recorded checkouts before the bundled Pi detector inspects the agent's Git bundles. Two patterns in this path produced new static findings in the Cracktro factory workflow (githubnext/cracktro#513):

- The default repository checkout used the agent checkout snapshot to select the repository, ref, and path. Replay therefore depended on recorded snapshot state rather than the workflow event.
- The Pi detector SDK was installed with an ad hoc `npm` command, which zizmor reports as an `adhoc-packages` finding.

Forces:

- The detector must keep inspecting bundles offline and must not switch the agent worktree.
- Explicit and dynamic checkout replay must keep its existing behavior.
- The detector's runtime depends on the setup action's assets, so compiler and action changes are coupled.

## Decision

1. **Default checkout binds to the event.** When the authored checkout has no repository, ref, path, wiki, or multi-repository override, detection checks out `github.repository` at the workflow event SHA. It does not take the repository or path from the snapshot. Missing recorded base objects are fetched by immutable SHA from that same repository, and the worktree is not switched.
2. **Explicit checkouts keep replay.** Explicit and dynamic checkout targets continue to replay the recorded checkout as before.
3. **Default Pi detector SDK is locked.** When the Pi version is the default, no command override is set, and no extensions are configured, the detector installs through `install_pi_detection.sh`. That script copies the setup action's `package.json` and `package-lock.json` into the runner temp directory, checks SHA-256 digests embedded in the compiled binary, and runs `npm ci --ignore-scripts`. Alternate Pi versions and configured extensions keep the engine's existing installation steps.

## Alternatives Considered

1. **Keep replaying snapshot repository, ref, and path.** Rejected. The default checkout would still depend on snapshot state. The PR reports nine poutine `untrusted_checkout_exec` findings on the factory workflow with this approach.
2. **Add a hand-written fetch and checkout step outside the shared checkout path.** Not chosen. It would duplicate the checkout inputs and token handling that `buildStaticDetectionCheckoutSteps` already shares.
3. **Keep the ad hoc `npm install` and suppress the scanner finding.** Rejected. It leaves an unpinned installation path, and the zizmor `adhoc-packages` finding is the reported symptom.

## Consequences

### Positive

- The default detection checkout is bound to the workflow event repository and SHA, so detection no longer depends on snapshot-selected repository or path. The PR reports poutine `untrusted_checkout_exec` findings falling from 9 to 0 on the factory workflow.
- The default SDK install is pinned by a lock file, verified by embedded digests, and run with lifecycle scripts disabled. The PR reports zizmor `adhoc-packages` findings falling from 1 to 0, with the existing agent finding unchanged.

### Negative

- Pi now has two installation paths. The locked path covers only the default version with no extensions or command override, so the engine's existing steps remain in use for everything else.
- The compiler and the matching `github/gh-aw-actions` setup assets must ship together. A mismatch breaks detector provisioning.
- `--ignore-scripts` could break a future SDK dependency that needs an install script. **Unverified**: the PR states that no live workflow was run, and two broader runtime tests were blocked by macOS Bash and Node differences.
- The lock file adds 1,536 lines that must be maintained through npm updates.
- Cracktro's location-specific scanner exceptions are unchanged and still apply.
