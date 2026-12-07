import Outcome

open Outcome

-- Exact theorem types are checked independently of proof implementations.
def reviewedAcceptanceEvidence (o : Facts) : Prop :=
  o.reference = true ∧ o.primary = .ok ∧
  match o.kind with
  | .pr => o.state = "merged"
  | .issue => o.state = "completed"
  | .comment =>
    (o.supplementary = "ok" ∨ o.reactions = true) ∧
    (o.engaged = true ∨ o.reactions = true)
  | .close =>
    o.state ≠ "open" ∧ o.state ≠ "merged" ∧ o.actor ≠ "unknown" ∧ o.actor ≠ "bot"
  | .labels | .replace => o.execution = "present" ∧ o.mutation = "retained"
  | .update =>
    o.execution ≠ "missing" ∧ o.execution ≠ "empty" ∧ o.mutation = "retained"
  | .milestone => o.execution ≠ "missing" ∧ o.mutation = "retained"
  | .ready => o.engaged = true ∧ o.actor = "human" ∧ o.afterAction = true
  | .assignment =>
    o.execution = "present" ∧ o.actor = "agent" ∧ o.afterAction = true ∧ o.state = "merged"
  | .requested => o.execution = "present" ∧ o.state ≠ "absent"
  | .submitted =>
    o.execution = "present" ∧ o.mutation = "merged" ∧
    (o.state = "approved" ∨ (o.state = "changes" ∧ o.engaged = true))
  | .push =>
    o.state ≠ "open" ∧ o.state ≠ "closed" ∧ o.execution ≠ "missing" ∧ o.mutation = "retained"
  | .dispatch => o.execution ≠ "missing" ∧ o.state = "success"
  | .generic | .unsupported | .skipped => False

theorem acceptanceEvidenceMatchesReviewedContract (o : Facts) :
    AcceptanceEvidence o = reviewedAcceptanceEvidence o := rfl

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

#print axioms acceptanceEvidenceMatchesReviewedContract
#print axioms Outcome.acceptanceIff
#print axioms Outcome.primaryFailure
#print axioms Outcome.readyHuman
#print axioms Outcome.openCreations
#print axioms Outcome.deletionPrimary404
#print axioms Outcome.zeroTouchIff
#print axioms Outcome.zeroTouchAccepted
