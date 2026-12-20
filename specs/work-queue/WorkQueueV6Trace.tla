------------------------- MODULE WorkQueueV6Trace -------------------------
(***************************************************************************)
(* Simulation harness of WorkQueueV6 for spec-triangulation: the same      *)
(* behaviors, with a log naming the action of every step. TLC writes each  *)
(* simulated behavior to a file; the runner replays its ledger steps on    *)
(* the Go and JavaScript implementations.                                  *)
(***************************************************************************)
EXTENDS WorkQueueV6, Sequences

CONSTANT Mute   \* names of actions a scenario disables to steer the walk

VARIABLE log
traceVars == <<work, attempt, run, dispatcher, log>>

Actions == {"Submit", "CancelWork", "CollectGarbage", "Plan", "LaunchOK", "LaunchFail",
            "DispatcherEnd", "RunStart", "RunComplete", "Rerun", "Bind", "Complete",
            "Fail", "Terminate", "MaintainRelease"}

ASSUME Mute \subseteq Actions

\* The step is taken by an unmuted action and appended to the log.
Step(action, w, d) ==
    /\ action \notin Mute
    /\ log' = Append(log, [action |-> action, work |-> w, slot |-> d])

TraceInit == Init /\ log = <<>>

TraceNext ==
    \/ \E w \in Works : Submit(w) /\ Step("Submit", w, NoDispatch)
    \/ \E w \in Works : CancelWork(w) /\ Step("CancelWork", w, NoDispatch)
    \/ CollectGarbage /\ Step("CollectGarbage", NoWork, NoDispatch)
    \/ Plan /\ Step("Plan", NoWork, NoDispatch)
    \/ \E d \in D :
        \/ LaunchOK(d) /\ Step("LaunchOK", NoWork, d)
        \/ LaunchFail(d) /\ Step("LaunchFail", NoWork, d)
        \/ DispatcherEnd(d) /\ Step("DispatcherEnd", NoWork, d)
        \/ RunStart(d) /\ Step("RunStart", NoWork, d)
        \/ RunComplete(d) /\ Step("RunComplete", NoWork, d)
        \/ Rerun(d) /\ Step("Rerun", NoWork, d)
        \/ Bind(d) /\ Step("Bind", NoWork, d)
        \/ Complete(d) /\ Step("Complete", NoWork, d)
        \/ Fail(d) /\ Step("Fail", NoWork, d)
        \/ Terminate(d) /\ Step("Terminate", NoWork, d)
        \/ MaintainRelease(d) /\ Step("MaintainRelease", NoWork, d)

\* Every traced step is a step of WorkQueueV6.
TraceRefinesSpec == [][Next]_vars
=============================================================================
