--------------------------- MODULE SandboxedRunStep ---------------------------
(***************************************************************************)
(* EXPERIMENTAL. Bounded threat model of sandboxed run steps              *)
(* (specs/sandboxed-run-step-spec.md). See README.md.                     *)
(*                                                                         *)
(* One agent job runs, in order:                                           *)
(*   compile     - the compiler accepts or rejects the workflow            *)
(*   preRun      - a sandboxed pre-step runs adversary code inside AWF     *)
(*   agentLaunch - the host launches the agent's AWF (holds secrets)       *)
(*   agentRun    - the agent runs inside AWF                               *)
(*   postStage   - the host shell stages a sandboxed post-step             *)
(*   postLaunch  - the host launches the post-step's AWF                   *)
(*   postRun     - the post-step runs adversary code inside AWF            *)
(*                                                                         *)
(* Adversaries are the code inside a sandboxed step ("step") and, when     *)
(* AgentAdversary holds, the agent ("agent"). A host launch that executes *)
(* adversary-controlled code is recorded in `compromised` as               *)
(* <<launch, adversary>>.                                                  *)
(***************************************************************************)
EXTENDS Naturals

CONSTANTS
    FixPlacement,   \* SRS-020/021: unsupported placements fail compilation
    FixInstall,     \* SRS-070..072: AWF outside sandbox-writable paths, absolute path, no dedup
    FixHome,        \* SRS-064: sandboxed steps run with --home
    FixStaging,     \* SRS-060: per-step staging dir unreachable from any sandbox
    FixHostPath,    \* SRS-067: host AWF launches resolve helpers from a fixed system PATH
    AgentAdversary, \* The agent is also adversarial
    Lingering       \* Adversary code can act after its own step ends

Adversaries == {"step", "agent"}
Owner == {"clean"} \cup Adversaries
Phases == {"compile", "preRun", "agentLaunch", "agentRun", "postStage",
           "postLaunch", "postRun", "done", "rejected"}
Launches == {"agentLaunch", "postLaunch"}

VARIABLES
    pc,               \* host program counter
    unsupported,      \* a sandboxed step is placed in an unsupported section
    isolationDropped, \* a step that requested AWF ran on the host
    homeBin,          \* who planted a helper (e.g. docker) in runner ~/.local/bin
    awfBin,           \* who tampered with the AWF install
    staging,          \* who overwrote the post-step's staged script or config
    ran,              \* adversaries that have executed code
    compromised       \* host launches that executed adversary code

vars == <<pc, unsupported, isolationDropped, homeBin, awfBin, staging, ran, compromised>>

TypeOK ==
    /\ pc \in Phases
    /\ unsupported \in BOOLEAN
    /\ isolationDropped \in BOOLEAN
    /\ homeBin \in Owner
    /\ awfBin \in Owner
    /\ staging \in Owner
    /\ ran \subseteq Adversaries
    /\ compromised \subseteq (Launches \X Adversaries)

Init ==
    /\ pc = "compile"
    /\ unsupported \in BOOLEAN
    /\ isolationDropped = FALSE
    /\ homeBin = "clean"
    /\ awfBin = "clean"
    /\ staging = "clean"
    /\ ran = {}
    /\ compromised = {}

-----------------------------------------------------------------------------
(* Host actions *)

Compile ==
    /\ pc = "compile"
    /\ IF unsupported /\ FixPlacement
         THEN /\ pc' = "rejected"
              /\ UNCHANGED isolationDropped
         \* Without the fix, network:/sandbox: is dropped and the step runs on the host.
         ELSE /\ pc' = "preRun"
              /\ isolationDropped' = unsupported
    /\ UNCHANGED <<unsupported, homeBin, awfBin, staging, ran, compromised>>

\* Adversary code a host launch executes: a tampered AWF install, a helper
\* planted on the host PATH (unless FixHostPath), and for the post-step a
\* poisoned staging directory.
Executed(l) ==
    (IF awfBin # "clean" THEN {awfBin} ELSE {})
    \cup (IF homeBin # "clean" /\ ~FixHostPath THEN {homeBin} ELSE {})
    \cup (IF l = "postLaunch" /\ staging # "clean" THEN {staging} ELSE {})

Launch(l, next) ==
    /\ pc = l
    /\ compromised' = compromised \cup ({l} \X Executed(l))
    /\ pc' = next
    /\ UNCHANGED <<unsupported, isolationDropped, homeBin, awfBin, staging, ran>>

Advance(from, to, newRan) ==
    /\ pc = from
    /\ pc' = to
    /\ ran' = ran \cup newRan
    /\ UNCHANGED <<unsupported, isolationDropped, homeBin, awfBin, staging, compromised>>

\* rm -rf, mkdir, cp and config write wipe anything planted earlier.
Stage ==
    /\ pc = "postStage"
    /\ pc' = "postLaunch"
    /\ staging' = "clean"
    /\ UNCHANGED <<unsupported, isolationDropped, homeBin, awfBin, ran, compromised>>

HostStep ==
    \/ Compile
    \/ Advance("preRun", "agentLaunch", {"step"})
    \/ Launch("agentLaunch", "agentRun")
    \/ Advance("agentRun", "postStage", IF AgentAdversary THEN {"agent"} ELSE {})
    \/ Stage
    \/ Launch("postLaunch", "postRun")
    \/ Advance("postRun", "done", {"step"})

-----------------------------------------------------------------------------
(* Adversary actions *)

Active(a) ==
    \/ a = "step" /\ pc \in {"preRun", "postRun"}
    \/ a = "agent" /\ AgentAdversary /\ pc = "agentRun"
    \/ Lingering /\ a \in ran /\ pc \notin {"done", "rejected"}

\* The agent's AWF always mounts the runner's home tool directories read-write.
\* A sandboxed step only does so without --home.
HomeWritable(a) == a = "agent" \/ ~FixHome

\* Before FixInstall, AWF lives in runner $HOME/.local and is shared.
AwfWritable(a) == HomeWritable(a) /\ ~FixInstall

\* Before FixStaging, the fixed staging path is under the live /tmp/gh-aw share.
StagingWritable == ~FixStaging

PlantHelper(a) ==
    /\ Active(a) /\ HomeWritable(a) /\ homeBin = "clean"
    /\ homeBin' = a
    /\ UNCHANGED <<pc, unsupported, isolationDropped, awfBin, staging, ran, compromised>>

TamperAwf(a) ==
    /\ Active(a) /\ AwfWritable(a) /\ awfBin = "clean"
    /\ awfBin' = a
    /\ UNCHANGED <<pc, unsupported, isolationDropped, homeBin, staging, ran, compromised>>

\* Only effective between staging and launch; Stage wipes earlier writes.
PoisonStaging(a) ==
    /\ Active(a) /\ StagingWritable /\ pc = "postLaunch" /\ staging = "clean"
    /\ staging' = a
    /\ UNCHANGED <<pc, unsupported, isolationDropped, homeBin, awfBin, ran, compromised>>

AdversaryStep ==
    \E a \in Adversaries : PlantHelper(a) \/ TamperAwf(a) \/ PoisonStaging(a)

Next == HostStep \/ AdversaryStep

Spec == Init /\ [][Next]_vars /\ WF_vars(HostStep)

-----------------------------------------------------------------------------
(* Properties *)

\* SRS-021: a step that requested isolation never runs on the host.
IsolationHonored == ~isolationDropped

\* Design goal 3: code in a sandboxed step never executes on the host.
NoStepToHost == \A c \in compromised : c[2] # "step"

\* Residual R6: agent code never executes in a sandboxed step's host launch.
NoAgentToHost == \A c \in compromised : c /= <<"postLaunch", "agent">>

Terminates == <>(pc \in {"done", "rejected"})
=============================================================================
