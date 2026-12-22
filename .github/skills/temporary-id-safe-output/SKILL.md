---
name: temporary-id-safe-output
description: Add temporary ID support to built-in safe-output message handlers.
---

# Resolve temporary issue IDs

An agent can submit `create_issue` with `temporary_id: aw_child`, then
`link_sub_issue` with `sub_issue_number: aw_child` before GitHub assigns a
number. The handler manager shares the resolved repository and number within
the run. Do not add a job dependency, job output or environment variable.
See [Where compiler behavior belongs](../../../DEVGUIDE.md#1-where-compiler-behavior-belongs).

## Add a consumer

1. For a new built-in, follow the [safe-output agent](../../agents/create-safe-output-type.agent.md).
   For an existing handler, check its typed descriptor and decoder in
   `pkg/workflow/safeoutputs`. A message reference alone does not require
   a new workflow setting.
2. Update the message schema, tool input, TypeScript type and collection
   validation for the specific field. For issue numbers, follow
   `link_sub_issue` in `pkg/workflow/safeoutputs/validation.go`: set
   `IssueNumberOrTemporaryID` to preserve ordinary numeric targets too.
   Use `isTemporaryId` from `actions/setup/js/temporary_id.cjs` rather
   than copying a regular expression.
3. In `actions/setup/js/safe_output_handler_manager.cjs`, check how the
   target field is normalized before dispatch. Follow `link_sub_issue`
   for fields the handler must resolve itself. Do not accept a mapping
   supplied by the message.
4. In the handler, follow `actions/setup/js/link_sub_issue.cjs`. Convert
   `resolvedTemporaryIds` with `loadTemporaryIdMapFromResolved` and call
   `resolveRepoIssueTarget` with the validated owner and repository. Keep
   the resolved repository with the number and enforce configured target
   and repository restrictions. For text such as `#aw_child`, use
   `replaceTemporaryIdReferences` with the destination repository.
5. If a dependency is unresolved, return `success: false, deferred: true`
   with a useful error as `link_sub_issue` does. Do not issue a write or
   substitute the current issue. Report invalid or forbidden targets as
   failures, not deferrals. Never log the mapping.

## Verify

Add focused collection, handler and manager tests under `actions/setup/js`.
Use `link_sub_issue.test.cjs` and
`safe_output_handler_manager_bound_temporary_ids.test.cjs` as examples.
Cover numeric input, normalized IDs, a consumer before its producer, an ID
that never resolves, and a disallowed repository with the same issue number.
Assert no writes for unresolved, rejected or staged messages and one intended
write after resolution. Run the affected Vitest suites and document the
accepted field forms.
