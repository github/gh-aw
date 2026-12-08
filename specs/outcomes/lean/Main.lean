import Lean
import Outcome

open Lean Outcome

def parseKind (value : String) : Except String Kind :=
  match value with
  | "pr" => .ok .pr
  | "issue" => .ok .issue
  | "comment" => .ok .comment
  | "close" => .ok .close
  | "labels" => .ok .labels
  | "replace" => .ok .replace
  | "update" => .ok .update
  | "milestone" => .ok .milestone
  | "ready" => .ok .ready
  | "assignment" => .ok .assignment
  | "requested" => .ok .requested
  | "submitted" => .ok .submitted
  | "push" => .ok .push
  | "dispatch" => .ok .dispatch
  | "generic" => .ok .generic
  | "unsupported" => .ok .unsupported
  | "skipped" => .ok .skipped
  | _ => .error s!"Unmapped kind: {value}"

def parsePrimary (value : String) : Except String Primary :=
  match value with
  | "ok" => .ok .ok
  | "404" => .ok .notFound
  | "error" => .ok .error
  | _ => .error s!"Unmapped primary response: {value}"

def readFacts (j : Json) : Except String Facts := do
  return {
    kind := ← parseKind (← j.getObjValAs? String "kind")
    reference := ← j.getObjValAs? Bool "reference"
    primary := ← parsePrimary (← j.getObjValAs? String "primary")
    state := ← j.getObjValAs? String "state"
    actor := ← j.getObjValAs? String "actor"
    execution := ← j.getObjValAs? String "execution"
    mutation := ← j.getObjValAs? String "mutation"
    engaged := ← j.getObjValAs? Bool "engaged"
    reactions := ← j.getObjValAs? Bool "reactions"
    effortKnown := ← j.getObjValAs? Bool "effortKnown"
    humanActivity := ← j.getObjValAs? Bool "humanActivity"
    timestampKnown := ← j.getObjValAs? Bool "timestampKnown"
    afterAction := ← j.getObjValAs? Bool "afterAction"
    supplementary := ← j.getObjValAs? String "supplementary"
  }

def statusName : Status → String
  | .accepted => "accepted"
  | .rejected => "rejected"
  | .pending => "pending"
  | .ignored => "ignored"
  | .unknown => "unknown"
  | .error => "error"
  | .lifecycle => "lifecycle"
  | .lifecycle_close => "lifecycle_close"
  | .skipped => "skipped"

def strengthName : Strength → String
  | .strong => "strong"
  | .medium => "medium"
  | .weak => "weak"
  | .none => "none"

def exportResult (r : Result) : Json :=
  Json.mkObj [
    ("status", toJson (statusName r.status)),
    ("strength", toJson (strengthName r.strength)),
    ("signal", toJson r.signal),
    ("zeroTouch", toJson r.zeroTouch)
  ]

def main : IO Unit := do
  let input ← IO.getStdin
  let output ← IO.getStdout
  repeat
    let line ← input.getLine
    if line.isEmpty then break
    match Json.parse line >>= readFacts with
    | .error message => throw (IO.userError message)
    | .ok facts => output.putStrLn (exportResult (classify facts)).compress
