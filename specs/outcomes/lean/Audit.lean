import Outcome

open Outcome

-- Exact theorem types are checked independently of proof implementations.
example : ∀ o a b, classify o = a → classify o = b → a = b := determinism
example : ∀ o, ∃ s : Status, (classify o).status = s := exhaustiveness
example : ∀ o a b, (classify o).status = a → (classify o).status = b → a = b :=
  mutualExclusivity
example : ∀ o, (classify o).status = .accepted ↔ AcceptanceEvidence o := acceptanceIff
example : ∀ o, o.primary ≠ .ok → (classify o).status ≠ .accepted := primaryFailure
example : ∀ o, o.kind = .ready → (classify o).status = .accepted →
  o.engaged = true ∧ o.actor = "human" ∧ o.afterAction = true := readyHuman
example : ∀ o, (o.kind = .pr ∨ o.kind = .issue) → o.reference = true →
  o.primary = .ok → o.state = "open" → o.supplementary = "ok" →
  (classify o).status = .pending := openCreations
example : ∀ o, (classify o).signal = "deleted" → o.primary = .notFound :=
  deletionPrimary404
example : ∀ o, (classify o).zeroTouch = true ↔ o.kind = .pr ∧
  o.reference = true ∧ o.primary = .ok ∧ o.state = "merged" ∧
  o.effortKnown = true ∧ o.timestampKnown = true ∧ o.humanActivity = false :=
  zeroTouchIff
example : ∀ o, (classify o).zeroTouch = true → (classify o).status = .accepted :=
  zeroTouchAccepted

#print axioms Outcome.determinism
#print axioms Outcome.exhaustiveness
#print axioms Outcome.mutualExclusivity
#print axioms Outcome.acceptanceIff
#print axioms Outcome.primaryFailure
#print axioms Outcome.readyHuman
#print axioms Outcome.openCreations
#print axioms Outcome.deletionPrimary404
#print axioms Outcome.zeroTouchIff
#print axioms Outcome.zeroTouchAccepted
