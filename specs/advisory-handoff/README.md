# Advisory handoff protocol

This model describes the maintainer-driven handoff to a temporary private GitHub advisory fork. It does not run against GitHub or use real advisory data.

## Expected use

1. Run `gh aw advisory setup` once; it takes no arguments or flags and creates or reuses a personal private side repository without collaborators or pending invitations. Configure a trusted, manually dispatched workflow with an upstream-scoped read-only checkout credential.
2. Prepare and test a remediation at an exact base commit. Keep the patch and test notes in the side repository's artifact. Record the exact successful first-attempt run and artifact IDs with `gh aw advisory record <GHSA-ID> --repo OWNER/REPO --base SHA --base-branch BRANCH --run ID --artifact ID`. `--repo`, `--base`, `--base-branch`, `--run`, and `--artifact` are required; `--branch` is optional and defaults to `advisory/<lowercase-ghsa-id>`. Use `--create-fork` only if the advisory needs a temporary private fork.
3. Run `gh aw advisory inspect <GHSA-ID>` to inspect saved metadata and its approval digest. Add `--print-patch` in a private terminal and type `yes` to review the untrusted patch and destination; that flag requires terminal stdin and stdout. For direct inspection, the shared destination options are `--repo`, `--base`, `--base-branch`, and `--branch`, with either `--patch FILE` or the complete `--side-repo OWNER/REPO --run ID --artifact ID` source. The digest identifies the handoff; it does not attest that the fix passed tests.
4. Run `gh aw advisory transfer <GHSA-ID> --approve <digest>`. `--approve` is required. Transfer accepts the same destination and patch-source options as inspect, but not `--print-patch`; with no other options it reloads the saved handoff. It verifies the handoff again and attempts to create only the destination branch. Open the PR from the advisory page. If transfer warns about base drift, check whether the branch already exists before rebasing and retesting.

Recording requires an existing temporary private advisory fork unless `--create-fork` is supplied. If the fork is missing, the error hints to use `advisory record --create-fork` or create it in GitHub.

## Operator procedures

### Recover from base drift

A transfer has a pre-push check and a post-push check, but the destination branch
is protected only by a destination-only force-with-lease, not an atomic check
that covers the base ref. The base can move during the transfer. Treat a
post-push base-reconfirmation error as an ambiguous outcome:

1. Stop and check the temporary advisory fork for the requested destination
   branch before retrying or making another transfer.
2. If the branch exists, do not transfer again or use the same `--approve`
   digest as proof that the new base was tested. Keep the branch as the
   record of what was written and inspect it from GitHub.
3. If the branch must be replaced, first establish the intended new base,
   rebase or regenerate the remediation against that exact commit, run tests,
   and produce a new successful first-attempt run and artifact.
4. Use `gh aw advisory record <GHSA-ID>` with the new base, run, and artifact
   IDs and a new unused `--branch` destination; do not reuse a branch that
   already exists. The destination-only lease cannot overwrite an existing
   branch. Then inspect and approve the new digest before transferring.

Do not retry a transfer merely because the command reports base drift. The old
destination may already contain the reviewed patch at the old base, and the
digest from the earlier inspection is not approval for a new base or patch.

### Recover from a fork-creation stall

The CLI persists a local fork-request marker before the POST request and later
retries only by polling the advisory. It does not resend the POST while that
marker exists. After a timeout or an uncertain POST result:

1. Check the advisory in GitHub for its temporary private fork association.
   If the fork is present and private, rerun the same
   `gh aw advisory record` invocation with `--create-fork` to let the CLI verify
   and clear its marker. A different invocation does not need `--create-fork`
   once the fork exists.
2. If the fork is absent, first determine whether GitHub rejected the request
   or the result was ambiguous. For a definitive rejection, correct the rejection
   in GitHub, then create the temporary private advisory fork through GitHub.
   Preserve the local marker: rerun `record` to verify; do not issue another
   fork-creation POST because this protocol exposes no operation to do so.
   For an ambiguous result, reconcile the advisory in GitHub rather than
   repeating the POST blindly.
3. After creating or finding the fork, rerun `record` to verify it and save the
   handoff.

Do not automate retries against the POST endpoint. The marker intentionally
prevents duplicate POST attempts, and a retry that polls only is not evidence
that a fork was created. If the fork cannot be reconciled, stop the handoff;
do not transfer by patch or branch without the verified private-fork
association.

## Model boundary

`sideReady` represents the verified side repository. Each GHSA has independent fork, record, review, transfer, and branch state. `ClaimFork` persists the local marker; `SendForkRequest` and `ProvisionFork` separate requesting the fork from its appearance. Retrying an identical record is a stuttering step.

A plan stands for an immutable verified handoff: exact patch, source coordinates, tested base, and destination. The two-advisory configuration varies patch and base for one advisory and keeps the second advisory's plan fixed to bound the state space while still allowing interleaving. The model assumes artifact and digest verification, one stable verified private fork and destination ref per GHSA, and an atomic expected-absent lease on that destination. It does not verify those assumptions, credential selection, GitHub authorization or confidentiality, artifact retention, or patch parsing. It models the recorded-artifact path, not one-off local patches. Human PR creation and publication are outside the CLI protocol.

## Properties and results

| Configuration | Property | Result |
| --- | --- | --- |
| `AdvisoryHandoff.cfg` | Creation uses the checked approval and verified private fork; a branch is never overwritten; a success report follows a matching base check. Under weak fairness and without a lost request, a claimed fork eventually appears. | Recorded TLC 2.19 result, not independently verified here: 27,282 distinct states. |
| `BaseRace.cfg` | The tested base still matches at the instant the destination branch is created. | Counterexample: the base moves after the pre-push check. The post-push check can warn but cannot undo the write. The destination lease does not cover the base ref. |
| `ForkRetry.cfg` | Every claimed fork eventually appears. | Counterexample: the local claim persists but the request never reaches GitHub. Retries only poll, so progress requires an operator to create the fork in GitHub. Weak fairness cannot help once no submission is enabled. |

The base race is a consistency gap, not evidence of an unapproved or public push. Keep the warning explicit about the branch possibly existing. A strict guarantee would require an operation that checks the base and creates the destination atomically. For fork recovery, distinguish definitive rejection from an ambiguous result; an ambiguous result needs reconciliation or explicit recovery rather than an automatic repeat of the POST.

Other bottlenecks are outside the state model: fork polling can take up to five minutes, and `record`, `inspect`, and `transfer` separately download and verify the artifact. Measure those costs before changing the polling cadence or caching confidential patch bytes. An expired artifact requires a fresh run and a new review.

## Run with TLC

From this directory, set `TLA2TOOLS_JAR` to the official TLA+ Tools JAR:

```bash
for model in AdvisoryHandoff BaseRace ForkRetry; do
  java -cp "$TLA2TOOLS_JAR" tlc2.TLC \
    -metadir "$(mktemp -d "$TMPDIR/advisory-tlc.XXXXXX")" \
    -config "$model.cfg" AdvisoryHandoff.tla
done
```

The two witness configurations intentionally report violations. No live advisory validation is implied.
