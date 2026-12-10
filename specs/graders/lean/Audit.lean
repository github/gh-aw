import Graders

open Lean Elab Command

example (id : String) (e : Graders.Evidence) (threshold : Option Float) (direction : String) :
    Graders.classify (Graders.specValue id e) threshold direction =
      Graders.classify (Graders.implValue id e) threshold direction :=
  Graders.evaluate_equivalent id e threshold direction

run_cmd do
  let audited := [
    ``Graders.toolSuccessRate_equivalent,
    ``Graders.toolFailureCount_equivalent,
    ``Graders.retries_equivalent,
    ``Graders.loops_equivalent,
    ``Graders.trajectoryEfficiency_equivalent,
    ``Graders.executionStepCount_equivalent,
    ``Graders.executionDuration_equivalent,
    ``Graders.workingSetRebuildFactor_equivalent,
    ``Graders.contextGrowth_equivalent,
    ``Graders.artifactProduction_equivalent,
    ``Graders.evaluate_equivalent
  ]
  let allowed := [``propext, ``Quot.sound, ``Classical.choice]
  for theoremName in audited do
    unless ((← getEnv).find? theoremName).any (fun info =>
      match info with
      | .thmInfo _ => true
      | _ => false) do
      throwError "{theoremName} is not a theorem"
    for dependency in ← collectAxioms theoremName do
      unless allowed.contains dependency do
        throwError "{theoremName} depends on an unexpected axiom: {dependency}"
