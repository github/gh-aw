import Lean

/-!
# Built-in grader model

This is a model of the ten dual-runtime graders, not a verification of either
source file or its parser. `Evidence` is the explicit projection boundary:
tools have already been correlated/deduplicated; retry flags represent canonical
eligible retry records; usage is the selected agent usage stream; fallback
durations are agent execution results in order; artifact flags include the
authoritative safe-output outcome suppression rule.

The two formulations use filter versus accumulation, adjacent pairs versus a
cursor, recursive deduplication versus a fold, and separate versus fused numeric
reductions. Their equivalence is kernel checked for every typed projected input.
Float operations remain opaque IEEE binary64 operations: proofs preserve their
order and never assume associativity, real arithmetic, or exact division.

Working-set is the one grader whose runtimes use different summation semantics.
JavaScript adds validated input tokens exactly as BigInt and rounds once with
`Number(sum)`; Go adds them left to right in float64, rounding after every
addition. Both are modelled over naturals: `round53` is binary64 round-to-nearest
ties-to-even on a natural (overflow to infinity is not modelled), and the peak is
the natural maximum. Exactness assumption: every validated token is a safe
integer, so its float64 value and float64 `max` agree with the natural ones, and
the float64 sum of two integer-valued doubles is `round53` of their exact sum.
`workingSetRebuildFactor_equivalent` proves the two runtime formulations equal
whenever the exact input sum is at most 2^53. Above that the runtimes may differ
by rounding (for inputs `[2^53-1, 2, 1]` Go yields 1.0000000000000002 and
JavaScript 1.0000000000000004). Graders are approximations, so such cases are
graded with the JavaScript value and accepted when the runtimes agree within the
recursive-summation bound: |goSum - exactSum| * 2^53 <= k * exactSum for k
usage records. The evaluator checks that bound exactly over naturals; it is a
checked runtime condition, not a theorem.

The trusted boundary includes Lean's Float/JSON runtime, the exactness assumption
above, and the external event-to-evidence projection; executable correspondence
tests, rather than these theorems, connect that boundary to Go and JavaScript.

Run with Lean 4.24.0:
`lean --run specs/graders/lean/Graders.lean`
stdin is one JSON array of cases. Each case has `id`, `evidence`, optional
`threshold` (number or null), and optional `direction` (string). Evidence keys:
`tools: [{name,key,failed,completed}]`, `retries: [bool]`,
`usage: [{input,output,duration}]`, `fallbackDurations: [number|null]`,
`artifacts: [bool]`. Numeric evidence fields are numbers or null. Missing lists
default to empty; malformed fields fail with a nonzero exit, not a grade.
stdout is an array of `{id,value,status,passed}`. Working-set cases outside the
exactness domain are still graded with the JavaScript value and add
`tolerance: {go, javascript, withinBound}`; a correspondence test should accept
either runtime value when `withinBound` is true.
-/

namespace Graders

structure Tool where
  name : String
  key : String
  failed : Bool
  completed : Bool

structure Usage where
  input : Option Float
  output : Option Float
  duration : Option Float

structure Evidence where
  tools : List Tool := []
  retries : List Bool := []
  usage : List Usage := []
  fallbackDurations : List (Option Float) := []
  artifacts : List Bool := []

def maxSafe : Float := 9007199254740991

def finite (x : Float) : Option Float :=
  if x.isFinite then some x else none

def nonnegative (x : Option Float) : Option Float :=
  x.bind fun n => if n.isFinite && decide (0 <= n) then some n else none

def token (x : Option Float) : Option Nat :=
  (nonnegative x).bind fun n =>
    if decide (n <= maxSafe) && (n.floor == n) then some n.toUInt64.toNat else none

/-- Round a nonnegative rational to binary64, once, with ties to even.
Lean's general Nat/decimal Float conversion first truncates to 64 mantissa bits,
which loses sticky bits for large exact input totals. -/
def rationalFloat (numerator denominator : Nat) (negative : Bool := false) : Float :=
  let infinity := 2047 * 2 ^ 52
  let bits := if numerator == 0 then 0 else Id.run do
    let estimate : Int := (Int.ofNat numerator.log2) - (Int.ofNat denominator.log2)
    let below := if estimate >= 0 then numerator < denominator * 2 ^ estimate.toNat
      else numerator * 2 ^ estimate.natAbs < denominator
    let power := if below then estimate - 1 else estimate
    if power < -1075 then return 0
    if power > 1023 then return infinity
    let quantum := max (power - 52) (-1074)
    let n := if quantum < 0 then numerator * 2 ^ quantum.natAbs else numerator
    let d := if quantum < 0 then denominator else denominator * 2 ^ quantum.toNat
    let quotient := n / d
    let remainder := n % d
    let up := 2 * remainder > d || (2 * remainder == d && quotient % 2 == 1)
    let rounded := quotient + if up then 1 else 0
    if power < -1022 then return rounded
    let carry := rounded >= 2 ^ 53
    let exponent := if carry then power + 1 else power
    let significand := if carry then rounded / 2 else rounded
    if exponent > 1023 then return infinity
    return (exponent + 1023).toNat * 2 ^ 52 + (significand - 2 ^ 52)
  Float.ofBits (UInt64.ofNat (bits + if negative then 2 ^ 63 else 0))

def natFloat (n : Nat) : Float := rationalFloat n 1

def floatToken (x : Option Float) : Option Float :=
  (token x).map natFloat

def addFloat (a b : Option Float) : Option Float := do
  return (← a) + (← b)

/-- Binary64 round-to-nearest, ties-to-even, of a natural (overflow not modelled). -/
def round53 (n : Nat) : Nat :=
  if n ≤ 2 ^ 53 then n else
  let shift := n.log2 - 52
  let quotient := n / 2 ^ shift
  let remainder := n % 2 ^ shift
  let half := 2 ^ (shift - 1)
  let up := remainder > half || (remainder == half && quotient % 2 == 1)
  (quotient + if up then 1 else 0) * 2 ^ shift

theorem round53_exact {n : Nat} (h : n ≤ 2 ^ 53) : round53 n = n := by
  simp [round53, h]

/-- One Go `inputTotal += n` step on validated tokens. -/
def addRounded (a b : Option Nat) : Option Nat := do
  return round53 ((← a) + (← b))

def peakStep (a : Nat) (u : Usage) : Nat :=
  match token u.input with
  | none => a
  | some n => max a n

def failed (t : Tool) : Bool := t.failed || !t.completed

def countFold (p : α → Bool) (xs : List α) (initial : Nat := 0) : Nat :=
  xs.foldl (fun n x => n + if p x then 1 else 0) initial

theorem countFold_eq (p : α → Bool) (xs : List α) (n : Nat) :
    countFold p xs n = n + (xs.filter p).length := by
  induction xs generalizing n with
  | nil => simp [countFold]
  | cons x xs ih =>
    simp only [countFold, List.foldl_cons]
    change countFold p xs (n + if p x then 1 else 0) = _
    rw [ih]
    cases h : p x <;> simp [h, Nat.add_comm, Nat.add_left_comm]

def loopPairs (keys : List String) : Nat :=
  ((keys.zip keys.tail).filter fun pair => pair.1 == pair.2).length

def loopCursor : Option String → List String → Nat
  | _, [] => 0
  | previous, key :: rest =>
    (if previous == some key then 1 else 0) + loopCursor (some key) rest

theorem loopCursor_cons (key : String) (rest : List String) :
    loopCursor (some key) rest = loopPairs (key :: rest) := by
  induction rest generalizing key with
  | nil => simp [loopCursor, loopPairs]
  | cons next rest ih =>
    rw [loopCursor, ih]
    simp only [loopPairs, List.tail_cons, List.zip_cons_cons, List.filter_cons]
    cases h : key == next <;> simp [h, Nat.add_comm]

def uniqueRecursive : List String → List String
  | [] => []
  | x :: xs =>
    let tail := uniqueRecursive xs
    if tail.contains x then tail else x :: tail

def uniqueFold (xs : List String) : List String :=
  xs.foldr (fun x seen => if seen.contains x then seen else x :: seen) []

theorem unique_equivalent (xs : List String) :
    uniqueRecursive xs = uniqueFold xs := by
  induction xs with
  | nil => rfl
  | cons x xs ih => simp only [uniqueRecursive, uniqueFold, List.foldr_cons, ih]

/- Separate reductions are the declarative formulation; the accumulator models a
single imperative traversal. These proofs apply even to overflow and NaN because
the operations and their left-to-right order, not arithmetic laws, are shared. -/
structure Totals where
  inputGo : Option Nat
  inputFloat : Option Float
  outputFloat : Option Float
  duration : Option Float
  peak : Nat

def initial : Totals := ⟨some 0, some 0, some 0, some 0, 0⟩

def totalsStep (a : Totals) (u : Usage) : Totals :=
  ⟨addRounded a.inputGo (token u.input),
   addFloat a.inputFloat (floatToken u.input),
   addFloat a.outputFloat (floatToken u.output),
   addFloat a.duration (nonnegative u.duration),
   peakStep a.peak u⟩

def separateTotals (xs : List Usage) : Totals :=
  ⟨xs.foldl (fun a u => addRounded a (token u.input)) (some 0),
   xs.foldl (fun a u => addFloat a (floatToken u.input)) (some 0),
   xs.foldl (fun a u => addFloat a (floatToken u.output)) (some 0),
   xs.foldl (fun a u => addFloat a (nonnegative u.duration)) (some 0),
   xs.foldl peakStep 0⟩

def fusedTotals (xs : List Usage) : Totals := xs.foldl totalsStep initial

theorem fold_projection (step : α → γ → α) (next : β → γ → β)
    (project : α → β) (commute : ∀ a x, project (step a x) = next (project a) x)
    (xs : List γ) (a : α) :
    project (xs.foldl step a) = xs.foldl next (project a) := by
  induction xs generalizing a with
  | nil => rfl
  | cons x xs ih => simp only [List.foldl_cons, ih, commute]

theorem totals_equivalent (xs : List Usage) :
    fusedTotals xs = separateTotals xs := by
  have h₁ := fold_projection totalsStep
    (fun a u => addRounded a (token u.input)) Totals.inputGo (by intros; rfl) xs initial
  have h₂ := fold_projection totalsStep
    (fun a u => addFloat a (floatToken u.input)) Totals.inputFloat (by intros; rfl) xs initial
  have h₃ := fold_projection totalsStep
    (fun a u => addFloat a (floatToken u.output)) Totals.outputFloat (by intros; rfl) xs initial
  have h₄ := fold_projection totalsStep
    (fun a u => addFloat a (nonnegative u.duration)) Totals.duration (by intros; rfl) xs initial
  have h₅ := fold_projection totalsStep peakStep Totals.peak (by intros; rfl) xs initial
  cases h : fusedTotals xs with
  | mk i f o d p =>
    change (fusedTotals xs).inputGo = _ at h₁
    change (fusedTotals xs).inputFloat = _ at h₂
    change (fusedTotals xs).outputFloat = _ at h₃
    change (fusedTotals xs).duration = _ at h₄
    change (fusedTotals xs).peak = _ at h₅
    simp only [h, initial] at h₁ h₂ h₃ h₄ h₅
    simp only [separateTotals, ← h₁, ← h₂, ← h₃, ← h₄, ← h₅]

def rate (numerator denominator : Nat) : Option Float :=
  finite (if denominator == 0 then 1 else natFloat numerator / natFloat denominator)

def stepValue (requests : Nat) : Option Float :=
  if requests == 0 then none else finite (natFloat requests)

def durationValue (usage : List Usage) (sum : Option Float)
    (fallback : List (Option Float)) : Option Float :=
  let validSum := if usage.isEmpty then none else
    sum.bind fun n => if n.isFinite && decide (n <= maxSafe) then some n else none
  validSum.orElse fun _ => fallback.findSome? nonnegative

def workingSetValue (sum peak : Nat) : Option Float :=
  if peak > 0 then finite (natFloat sum / natFloat peak) else none

def contextValue (usage : List Usage) (a : Totals) : Option Float := do
  let head ← usage.head?
  let firstInput ← floatToken head.input
  let firstOutput ← floatToken head.output
  let inputs ← a.inputFloat
  let outputs ← a.outputFloat
  if inputs <= maxSafe && outputs <= maxSafe && firstInput + firstOutput > 0 then
    finite ((inputs + outputs) / (firstInput + firstOutput))
  else none

def toolSuccessRateSpec (e : Evidence) : Option Float :=
  rate (e.tools.length - (e.tools.filter failed).length) e.tools.length
def toolSuccessRateImpl (e : Evidence) : Option Float :=
  rate (e.tools.length - countFold failed e.tools) e.tools.length

theorem toolSuccessRate_equivalent (e : Evidence) :
    toolSuccessRateSpec e = toolSuccessRateImpl e := by
  simp [toolSuccessRateSpec, toolSuccessRateImpl, countFold_eq]

def toolFailureCountSpec (e : Evidence) : Option Float :=
  finite (natFloat (e.tools.filter failed).length)
def toolFailureCountImpl (e : Evidence) : Option Float :=
  finite (natFloat (countFold failed e.tools))

theorem toolFailureCount_equivalent (e : Evidence) :
    toolFailureCountSpec e = toolFailureCountImpl e := by
  simp [toolFailureCountSpec, toolFailureCountImpl, countFold_eq]

def retriesSpec (e : Evidence) : Option Float :=
  finite (natFloat (e.retries.filter id).length)
def retriesImpl (e : Evidence) : Option Float :=
  finite (natFloat (countFold id e.retries))

theorem retries_equivalent (e : Evidence) : retriesSpec e = retriesImpl e := by
  simp [retriesSpec, retriesImpl, countFold_eq]

def loopsSpec (e : Evidence) : Option Float :=
  finite (natFloat (loopPairs (e.tools.map Tool.key)))
def loopsImpl (e : Evidence) : Option Float :=
  finite (natFloat (loopCursor none (e.tools.map Tool.key)))

theorem loops_equivalent (e : Evidence) : loopsSpec e = loopsImpl e := by
  unfold loopsSpec loopsImpl
  cases h : e.tools.map Tool.key with
  | nil => rfl
  | cons key rest =>
    change finite (natFloat (loopPairs (key :: rest))) =
      finite (natFloat (0 + loopCursor (some key) rest))
    rw [Nat.zero_add, loopCursor_cons]

def trajectoryEfficiencySpec (e : Evidence) : Option Float :=
  rate (uniqueRecursive (e.tools.map Tool.name)).length e.tools.length
def trajectoryEfficiencyImpl (e : Evidence) : Option Float :=
  rate (uniqueFold (e.tools.map Tool.name)).length e.tools.length

theorem trajectoryEfficiency_equivalent (e : Evidence) :
    trajectoryEfficiencySpec e = trajectoryEfficiencyImpl e := by
  simp only [trajectoryEfficiencySpec, trajectoryEfficiencyImpl, unique_equivalent]

def executionStepCountSpec (e : Evidence) : Option Float := stepValue e.usage.length
def executionStepCountImpl (e : Evidence) : Option Float :=
  stepValue (countFold (fun _ => true) e.usage)

theorem executionStepCount_equivalent (e : Evidence) :
    executionStepCountSpec e = executionStepCountImpl e := by
  simp only [executionStepCountSpec, executionStepCountImpl, countFold_eq, Nat.zero_add]
  rw [List.filter_eq_self.mpr (by intros; rfl)]

def executionDurationSpec (e : Evidence) : Option Float :=
  durationValue e.usage (separateTotals e.usage).duration e.fallbackDurations
def executionDurationImpl (e : Evidence) : Option Float :=
  durationValue e.usage (fusedTotals e.usage).duration e.fallbackDurations

theorem executionDuration_equivalent (e : Evidence) :
    executionDurationSpec e = executionDurationImpl e := by
  simp only [executionDurationSpec, executionDurationImpl, totals_equivalent]

def inputTokens (usage : List Usage) : Option (List Nat) :=
  usage.mapM fun u => token u.input

/-- JavaScript: exact BigInt sum and maximum, then a single rounding. -/
def workingSetRebuildFactorSpec (e : Evidence) : Option Float := do
  let xs ← inputTokens e.usage
  workingSetValue (round53 xs.sum) (xs.foldl max 0)

/-- Go: one fused float64 traversal that rounds after every addition. -/
def workingSetRebuildFactorImpl (e : Evidence) : Option Float := do
  let totals := fusedTotals e.usage
  workingSetValue (← totals.inputGo) totals.peak

def inWorkingSetDomain (e : Evidence) : Bool :=
  match inputTokens e.usage with
  | some xs => decide (xs.sum ≤ 2 ^ 53)
  | none => true

theorem roundedFold_none (us : List Usage) :
    us.foldl (fun a u => addRounded a (token u.input)) none = none := by
  induction us with
  | nil => rfl
  | cons u us ih => exact ih

theorem roundedFold_invalid (us : List Usage) (b : Option Nat)
    (h : inputTokens us = none) :
    us.foldl (fun a u => addRounded a (token u.input)) b = none := by
  induction us generalizing b with
  | nil => simp [inputTokens] at h
  | cons u us ih =>
    simp only [List.foldl_cons]
    cases ht : token u.input with
    | none =>
      have : addRounded b none = none := by cases b <;> rfl
      rw [this, roundedFold_none]
    | some n =>
      apply ih
      cases hr : inputTokens us with
      | none => rfl
      | some xs => simp [inputTokens, List.mapM_cons, ht] at h hr; simp [hr] at h

theorem roundedFold_exact (us : List Usage) (xs : List Nat) (a : Nat)
    (h : inputTokens us = some xs) (bound : a + xs.sum ≤ 2 ^ 53) :
    us.foldl (fun a u => addRounded a (token u.input)) (some a) = some (a + xs.sum) := by
  induction us generalizing xs a with
  | nil => simp [inputTokens] at h; subst h; rfl
  | cons u us ih =>
    simp only [List.foldl_cons]
    cases ht : token u.input with
    | none => simp [inputTokens, List.mapM_cons, ht] at h
    | some n =>
      cases hr : inputTokens us with
      | none => simp [inputTokens, List.mapM_cons, ht] at h hr; simp [hr] at h
      | some ys =>
        simp [inputTokens, List.mapM_cons, ht] at h hr; simp [hr] at h; subst h
        simp only [List.sum_cons] at bound
        have step : addRounded (some a) (some n) = some (a + n) := by
          simp [addRounded, round53_exact (show a + n ≤ 2 ^ 53 by omega)]
        rw [step, ih ys (a + n) hr (by omega), List.sum_cons, Nat.add_assoc]

theorem peakFold_valid (us : List Usage) (xs : List Nat) (a : Nat)
    (h : inputTokens us = some xs) : us.foldl peakStep a = xs.foldl max a := by
  induction us generalizing xs a with
  | nil => simp [inputTokens] at h; subst h; rfl
  | cons u us ih =>
    simp only [List.foldl_cons]
    cases ht : token u.input with
    | none => simp [inputTokens, List.mapM_cons, ht] at h
    | some n =>
      cases hr : inputTokens us with
      | none => simp [inputTokens, List.mapM_cons, ht] at h hr; simp [hr] at h
      | some ys =>
        simp [inputTokens, List.mapM_cons, ht] at h hr; simp [hr] at h; subst h
        rw [List.foldl_cons, ← ih ys _ hr]
        simp [peakStep, ht]

/-- Go and JavaScript agree whenever the exact input sum is representable. -/
theorem workingSetRebuildFactor_equivalent (e : Evidence)
    (domain : inWorkingSetDomain e = true) :
    workingSetRebuildFactorSpec e = workingSetRebuildFactorImpl e := by
  simp only [workingSetRebuildFactorSpec, workingSetRebuildFactorImpl, totals_equivalent,
    separateTotals]
  cases hi : inputTokens e.usage with
  | none =>
    simp [roundedFold_invalid e.usage (some 0) hi]
  | some xs =>
    simp only [inWorkingSetDomain, hi, decide_eq_true_eq] at domain
    rw [roundedFold_exact e.usage xs 0 hi (by omega), peakFold_valid e.usage xs 0 hi]
    simp [round53_exact domain]

def contextGrowthSpec (e : Evidence) : Option Float :=
  contextValue e.usage (separateTotals e.usage)
def contextGrowthImpl (e : Evidence) : Option Float :=
  contextValue e.usage (fusedTotals e.usage)

theorem contextGrowth_equivalent (e : Evidence) :
    contextGrowthSpec e = contextGrowthImpl e := by
  simp only [contextGrowthSpec, contextGrowthImpl, totals_equivalent]

def artifactProductionSpec (e : Evidence) : Option Float :=
  finite (natFloat (e.artifacts.filter id).length)
def artifactProductionImpl (e : Evidence) : Option Float :=
  finite (natFloat (countFold id e.artifacts))

theorem artifactProduction_equivalent (e : Evidence) :
    artifactProductionSpec e = artifactProductionImpl e := by
  simp [artifactProductionSpec, artifactProductionImpl, countFold_eq]

def specValue (id : String) (e : Evidence) : Option Float :=
  match id with
  | "tool-success-rate" => toolSuccessRateSpec e
  | "tool-failure-count" => toolFailureCountSpec e
  | "retries" => retriesSpec e
  | "loops" => loopsSpec e
  | "trajectory-efficiency" => trajectoryEfficiencySpec e
  | "execution-step-count" => executionStepCountSpec e
  | "execution-duration" => executionDurationSpec e
  | "working-set-rebuild-factor" => workingSetRebuildFactorSpec e
  | "context-growth" => contextGrowthSpec e
  | "artifact-production" => artifactProductionSpec e
  | _ => none

def implValue (id : String) (e : Evidence) : Option Float :=
  match id with
  | "tool-success-rate" => toolSuccessRateImpl e
  | "tool-failure-count" => toolFailureCountImpl e
  | "retries" => retriesImpl e
  | "loops" => loopsImpl e
  | "trajectory-efficiency" => trajectoryEfficiencyImpl e
  | "execution-step-count" => executionStepCountImpl e
  | "execution-duration" => executionDurationImpl e
  | "working-set-rebuild-factor" => workingSetRebuildFactorImpl e
  | "context-growth" => contextGrowthImpl e
  | "artifact-production" => artifactProductionImpl e
  | _ => none

/-- Working-set is only modelled inside its exactness domain; every other ID is total. -/
def modelDomain (id : String) (e : Evidence) : Bool :=
  id != "working-set-rebuild-factor" || inWorkingSetDomain e

theorem value_equivalent (id : String) (e : Evidence) (domain : modelDomain id e = true) :
    specValue id e = implValue id e := by
  by_cases hw : id = "working-set-rebuild-factor"
  · subst hw
    simp only [modelDomain, bne_self_eq_false, Bool.false_or] at domain
    exact workingSetRebuildFactor_equivalent e domain
  · unfold specValue implValue
    split <;> simp_all [toolSuccessRate_equivalent, toolFailureCount_equivalent,
      retries_equivalent, loops_equivalent, trajectoryEfficiency_equivalent,
      executionStepCount_equivalent, executionDuration_equivalent,
      contextGrowth_equivalent, artifactProduction_equivalent]

structure Result where
  value : Option Float
  status : String
  passed : Option Bool

def classify (value : Option Float) (threshold : Option Float) (direction : String) : Result :=
  match value with
  | none => ⟨none, "unavailable", none⟩
  | some n =>
    let passed := threshold.bind fun t =>
      if direction == "higher_is_better" then some (decide (n >= t))
      else if direction == "lower_is_better" then some (decide (n <= t))
      else none
    ⟨value, if passed == some false then "fail" else "pass", passed⟩

theorem evaluate_equivalent (id : String) (e : Evidence)
    (threshold : Option Float) (direction : String) (domain : modelDomain id e = true) :
    classify (specValue id e) threshold direction =
    classify (implValue id e) threshold direction := by
  rw [value_equivalent id e domain]

open Lean

def field (j : Json) (name : String) : Except String Json :=
  j.getObjVal? name

def optionalField (j : Json) (name : String) (default : Json := Json.null) :
    Except String Json := do
  let object ← j.getObj?
  return (object.get? name).getD default

def number (j : Json) : Except String (Option Float) :=
  match j with
  | .null => pure none
  | .num n => pure (some (rationalFloat n.mantissa.natAbs (10 ^ n.exponent)
      (decide (n.mantissa < 0))))
  | _ => throw "expected a number or null"

def listField (j : Json) (name : String) : Except String (List Json) := do
  let value ← optionalField j name (.arr #[])
  return (← value.getArr?).toList

def decodeTool (j : Json) : Except String Tool := do
  return ⟨← (← field j "name").getStr?, ← (← field j "key").getStr?,
    ← (← field j "failed").getBool?, ← (← field j "completed").getBool?⟩

def decodeUsage (j : Json) : Except String Usage := do
  return ⟨← number (← optionalField j "input"), ← number (← optionalField j "output"),
    ← number (← optionalField j "duration")⟩

def decodeEvidence (j : Json) : Except String Evidence := do
  return ⟨← (← listField j "tools").mapM decodeTool,
    ← (← listField j "retries").mapM Json.getBool?,
    ← (← listField j "usage").mapM decodeUsage,
    ← (← listField j "fallbackDurations").mapM number,
    ← (← listField j "artifacts").mapM Json.getBool?⟩

/-- Lean's default Float JSON printer rounds to six decimal places. Encode the
exact binary64 value as a decimal instead, including subnormal durations. -/
def exactFloatJson (value : Float) : Json :=
  let bits := value.toBits.toNat
  if bits % 2 ^ 63 == 0 then Json.num 0 else
  let exponent := bits / 2 ^ 52 % 2048
  let fraction := bits % 2 ^ 52
  let significand := if exponent == 0 then fraction else fraction + 2 ^ 52
  let power : Int := if exponent == 0 then -1074 else (Int.ofNat exponent) - 1075
  let magnitude := if power < 0 then significand * 5 ^ power.natAbs
    else significand * 2 ^ power.toNat
  let mantissa := if bits / 2 ^ 63 == 0 then Int.ofNat magnitude else -(Int.ofNat magnitude)
  Json.num ⟨mantissa, if power < 0 then power.natAbs else 0⟩

/-- Recursive-summation error bound for the Go working-set sum, checked exactly. -/
def withinSummationBound (e : Evidence) : Bool :=
  match inputTokens e.usage, (fusedTotals e.usage).inputGo with
  | some xs, some go =>
    let exact := xs.sum
    let error := if go ≥ exact then go - exact else exact - go
    decide (error * 2 ^ 53 ≤ xs.length * exact)
  | _, _ => true

def valueJson (value : Option Float) : Json :=
  (value.map exactFloatJson).getD Json.null

def runCase (j : Json) : Except String Json := do
  let id ← (← field j "id").getStr?
  let evidence ← decodeEvidence (← field j "evidence")
  let threshold ← number (← optionalField j "threshold")
  let direction ← (← optionalField j "direction" (.str "")).getStr?
  let result := classify (specValue id evidence) threshold direction
  let base := [("id", toJson id), ("value", valueJson result.value),
    ("status", toJson result.status), ("passed", toJson result.passed)]
  if modelDomain id evidence then return Json.mkObj base
  return Json.mkObj (base ++ [("tolerance", Json.mkObj [
    ("go", valueJson (implValue id evidence)),
    ("javascript", valueJson (specValue id evidence)),
    ("withinBound", toJson (withinSummationBound evidence))])])

def run (input : String) : Except String String := do
  let json ← Json.parse input
  let cases ← json.getArr?
  let results ← cases.mapM runCase
  return (Json.arr results).compress

end Graders

def main : IO Unit := do
  let input ← (← IO.getStdin).readToEnd
  match Graders.run input with
  | .ok output => (← IO.getStdout).putStrLn output
  | .error message => throw (IO.userError message)
