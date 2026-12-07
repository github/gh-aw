import Lean

namespace Outcome

inductive Kind where
  | pr | issue | comment | close | labels | replace | update | milestone
  | ready | assignment | requested | submitted | push | dispatch
  | generic | unsupported | skipped
  deriving DecidableEq, Repr

inductive Status where
  | accepted | rejected | pending | ignored | unknown | error
  | lifecycle | lifecycle_close | skipped
  deriving DecidableEq, Repr

inductive Strength where
  | strong | medium | weak | none
  deriving DecidableEq, Repr

inductive Primary where
  | ok | notFound | error
  deriving DecidableEq, Repr

structure Facts where
  kind : Kind
  reference : Bool
  primary : Primary
  state : String
  actor : String
  execution : String
  mutation : String
  engaged : Bool
  reactions : Bool
  effortKnown : Bool
  humanActivity : Bool
  timestampKnown : Bool
  afterAction : Bool
  supplementary : String
  deriving Repr

structure Result where
  status : Status
  strength : Strength
  signal : String
  zeroTouch : Bool := false
  deriving DecidableEq, Repr

def result (status : Status) (strength : Strength) (signal : String) : Result :=
  ⟨status, strength, signal, false⟩

def classifyAction (o : Facts) : Result :=
  match o.kind with
  | .pr =>
    if o.state = "merged" then
      ⟨.accepted, .strong, "merged", o.effortKnown && o.timestampKnown && !o.humanActivity⟩
    else if o.state = "closed" then result .rejected .strong "closed_without_merge"
    else if o.state = "open" then result .pending .medium "open"
    else result .unknown .weak "unknown"
  | .issue =>
    if o.state = "completed" then result .accepted .strong "completed"
    else if o.state = "not_planned" then
      if o.actor = "unknown" then result .error .weak "evaluation_error"
      else if o.actor = "bot" then result .lifecycle .medium "lifecycle"
      else result .rejected .strong "closed_not_planned"
    else if o.state = "open" then
      if o.supplementary ≠ "ok" then result .error .weak "evaluation_error"
      else result .pending .medium (if o.engaged then "acted_on" else "open")
    else result .unknown .weak "unknown"
  | .comment =>
    if o.supplementary ≠ "ok" ∧ o.reactions = false then
      result .error .weak "evaluation_error"
    else if o.engaged || o.reactions then result .accepted .medium "acted_on"
    else result .pending .medium "pending"
  | .close =>
    if o.state = "open" then result .rejected .strong "reopened"
    else if o.state = "merged" then result .rejected .strong "closed_by_merge"
    else if o.actor = "unknown" then result .error .weak "evaluation_error"
    else if o.actor = "bot" then result .lifecycle_close .medium "lifecycle_close"
    else result .accepted .strong "closed"
  | .labels | .replace =>
    if o.mutation = "retained" then result .accepted .medium "state_retained"
    else if o.kind = .replace ∧ o.mutation = "reverted" then
      result .rejected .strong "state_reverted"
    else result .rejected .strong "state_replaced"
  | .update =>
    if o.execution = "empty" then result .unknown .none "no_state_delta"
    else if o.mutation = "retained" then
      if o.state = "merged" then result .accepted .strong "state_retained_and_merged"
      else result .accepted .medium "state_retained"
    else if o.mutation = "reverted" then result .rejected .strong "state_reverted"
    else result .rejected .strong "state_replaced"
  | .milestone =>
    if o.mutation = "retained" then result .accepted .medium "milestone_assigned"
    else result .rejected .medium "milestone_removed"
  | .ready =>
    if o.engaged = true ∧ o.actor = "human" ∧ o.afterAction = true then
      result .accepted .medium "reviewed"
    else if o.state = "open" then result .pending .medium "awaiting_review"
    else result .ignored .medium "ignored"
  | .assignment =>
    if o.execution ≠ "present" ∨ o.actor ≠ "agent" ∨ o.afterAction = false then
      result .unknown .none "missing_execution_state"
    else if o.state = "merged" then result .accepted .strong "merged"
    else if o.state = "closed" then result .rejected .strong "closed_without_merge"
    else result .pending .medium "open"
  | .requested =>
    if o.execution = "present" ∧ o.state = "approved" then
      result .accepted .strong "review_approved"
    else if o.execution = "present" ∧ o.state ≠ "absent" then
      result .accepted .medium "review_submitted"
    else if o.execution = "team" ∧ o.engaged = true then
      result .unknown .weak "team_membership_unverified"
    else if o.mutation = "pending" then result .pending .medium "awaiting_review"
    else if o.execution ≠ "missing" then result .rejected .strong "review_request_removed"
    else result .unknown .weak "unknown"
  | .submitted =>
    if o.execution ≠ "present" ∨ o.state = "absent" then
      result .unknown .weak "review_missing"
    else if o.state = "dismissed" then result .rejected .strong "review_dismissed"
    else if o.mutation = "merged" ∧ o.state = "approved" then
      result .accepted .strong "review_approved"
    else if o.mutation = "merged" ∧ o.state = "changes" ∧ o.engaged = true then
      result .accepted .medium "changes_requested_addressed"
    else if o.mutation = "closed" then result .rejected .medium "closed_without_merge_after_review"
    else if o.mutation = "open" ∧ o.engaged = true then
      result .pending .medium "latest_review_pending"
    else result .unknown .weak "unknown"
  | .push =>
    if o.state = "open" then result .pending .medium "open"
    else if o.state = "closed" then result .rejected .strong "closed_without_merge"
    else if o.execution = "missing" then result .unknown .none "missing_execution_state"
    else if o.mutation = "api_error" then result .error .weak "evaluation_error"
    else if o.mutation = "retained" then result .accepted .strong "merged"
    else result .unknown .weak "commit_retention_unknown"
  | .dispatch =>
    if o.state = "success" then result .accepted .strong "workflow_success"
    else if o.state = "failure" then result .rejected .strong "workflow_failed"
    else if o.state = "pending" then result .pending .medium "workflow_pending"
    else result .ignored .medium "workflow_no_effect"
  | .generic => result .unknown .weak "target_exists_only"
  | .unsupported => result .unknown .none "unsupported_evaluator"
  | .skipped => result .skipped .none "skipped"

def classify (o : Facts) : Result :=
  if o.kind = .skipped then result .skipped .none "skipped"
  else if o.kind = .unsupported then result .unknown .none "unsupported_evaluator"
  else if o.reference = false then
    result .unknown .none
      (if o.kind = .replace ∨ o.kind = .update then "missing_execution_state"
       else "missing_reference")
  else if o.kind = .dispatch ∧ o.execution = "missing" then
    result .pending .none "missing_run_id"
  else if (o.kind = .labels ∨ o.kind = .replace) ∧ o.execution ≠ "present" then
    result .unknown .none
      (if o.execution = "empty" then "no_state_delta" else "missing_execution_state")
  else if (o.kind = .update ∨ o.kind = .milestone) ∧ o.execution = "missing" then
    result .unknown .none "missing_execution_state"
  else if o.primary ≠ .ok then
    if o.primary = .notFound ∧ (o.kind = .pr ∨ o.kind = .issue ∨ o.kind = .comment) then
      result .rejected .strong "deleted"
    else result .error .weak "evaluation_error"
  else classifyAction o

-- Independent evidence requirements, not a second call to the classifier.
def AcceptanceEvidence (o : Facts) : Prop :=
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

theorem determinism (o : Facts) (a b : Result)
    (ha : classify o = a) (hb : classify o = b) : a = b :=
  ha.symm.trans hb

theorem exhaustiveness (o : Facts) :
    ∃ s : Status, (classify o).status = s :=
  ⟨(classify o).status, rfl⟩

theorem mutualExclusivity (o : Facts) (a b : Status)
    (ha : (classify o).status = a) (hb : (classify o).status = b) : a = b :=
  ha.symm.trans hb

theorem acceptanceIff (o : Facts) :
    (classify o).status = .accepted ↔ AcceptanceEvidence o := by
  cases h : o.kind <;>
    simp [classify, classifyAction, AcceptanceEvidence, result, h] <;> grind

theorem primaryFailure (o : Facts) (h : o.primary ≠ .ok) :
    (classify o).status ≠ .accepted := by
  intro accepted
  exact h ((acceptanceIff o).mp accepted).2.1

theorem readyHuman (o : Facts) (hk : o.kind = .ready)
    (ha : (classify o).status = .accepted) :
    o.engaged = true ∧ o.actor = "human" ∧ o.afterAction = true := by
  have evidence := ((acceptanceIff o).mp ha).2.2
  simpa [AcceptanceEvidence, hk] using evidence

theorem openCreations (o : Facts) (hk : o.kind = .pr ∨ o.kind = .issue)
    (hr : o.reference = true) (hp : o.primary = .ok)
    (hs : o.state = "open") (he : o.supplementary = "ok") :
    (classify o).status = .pending := by
  rcases hk with hk | hk <;>
    simp [classify, classifyAction, result, hk, hr, hp, hs, he]

theorem deletionPrimary404 (o : Facts) (h : (classify o).signal = "deleted") :
    o.primary = .notFound := by
  cases hk : o.kind <;>
    simp [classify, classifyAction, result, hk] at h <;> grind

theorem zeroTouchIff (o : Facts) :
    (classify o).zeroTouch = true ↔
      o.kind = .pr ∧ o.reference = true ∧ o.primary = .ok ∧
      o.state = "merged" ∧ o.effortKnown = true ∧
      o.timestampKnown = true ∧ o.humanActivity = false := by
  cases hk : o.kind <;>
    simp [classify, classifyAction, result, hk] <;> grind

theorem zeroTouchAccepted (o : Facts) (h : (classify o).zeroTouch = true) :
    (classify o).status = .accepted := by
  rcases (zeroTouchIff o).mp h with ⟨hk, hr, hp, hs, _, _, _⟩
  simp [classify, classifyAction, result, hk, hr, hp, hs]

end Outcome
