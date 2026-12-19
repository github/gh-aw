"gh-aw": major

Version operational-value attribution rules while preserving version-1 recipe behavior.

**⚠️ Breaking Change**: Unversioned `gh aw value` reports now use window-policy version 2: changed-file overlap and acceptance by a verified human or automation. The serialized reason `native_human_adoption_missing` is renamed to `adoption_missing`.

**Migration guide:**
- Existing version-1 recipes keep human-only adoption and the previous `workflow` overlap default. Keep the recipe at version 1 to reproduce its prior attribution.
- To opt a recipe into the new rules, set its top-level `version` to `2`. Set `window.overlap` to `workflow` if the broader workflow-wide isolation rule is required.
- A version-2 recipe may use exact-time GitHub merge metadata when no lifecycle record exists only if it pins the PR producer with `author_login`. An existing non-accepted or ambiguous lifecycle record is never overridden; delivery fallbacks do not count.
- Update consumers that match `native_human_adoption_missing` to match `adoption_missing`.
