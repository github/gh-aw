-------------------------- MODULE LspIntegration --------------------------
EXTENDS Naturals, FiniteSets

CONSTANTS Files, MaxSessions, Budget
ASSUME /\ Files # {}
       /\ MaxSessions \in Nat \ {0}
       /\ Budget \in Nat \ {0}

VARIABLES enabled, live, session, reads, evidence

vars == <<enabled, live, session, reads, evidence>>
Epochs == 1..MaxSessions
Ids == Epochs \X Files
NoId == <<0, CHOOSE file \in Files : TRUE>>
SnapshotValues == 0..1
Choices == {"mcp", "structural"}

EmptyReads == [indexed |-> {}, last |-> "none", id |-> NoId, reply |-> {}]
Report(origin, size, valid, clean) ==
    [origin |-> origin, size |-> size, valid |-> valid, clean |-> clean]
Reports == {Report("analysis", size, valid, clean) :
              size \in {0, Budget, Budget + 1}, valid \in BOOLEAN, clean \in BOOLEAN}
AgentClaim == Report("agent", Budget, TRUE, TRUE)
Inputs == Reports \cup {AgentClaim}
Accepted(r) == r.origin = "analysis" /\ r.size <= Budget /\ r.valid /\ r.clean
Evidence(status, report) == [status |-> status, report |-> report]
NoReport == Report("none", 0, FALSE, FALSE)
Pending == Evidence("pending", NoReport)
Unavailable == Evidence("unavailable", NoReport)

Init ==
    /\ enabled \in SUBSET Choices
    /\ live = 0
    /\ session = [epoch |-> 0, snapshot |-> 0]
    /\ reads = EmptyReads
    /\ evidence = Pending

EditWorktree ==
    /\ live' = 1 - live
    /\ UNCHANGED <<enabled, session, reads, evidence>>

StartSession(snapshot) ==
    /\ "mcp" \in enabled
    /\ session.epoch < MaxSessions
    /\ session' = [epoch |-> session.epoch + 1, snapshot |-> snapshot]
    /\ reads' = EmptyReads
    /\ UNCHANGED <<enabled, live, evidence>>

List(file) ==
    /\ session.epoch # 0
    /\ reads' = [indexed |-> reads.indexed \cup {file}, last |-> "list",
                 id |-> <<session.epoch, file>>, reply |-> {session.snapshot}]
    /\ UNCHANGED <<enabled, live, session, evidence>>

Resolves(id) == id[1] = session.epoch /\ id[2] \in reads.indexed

Get(id) ==
    /\ session.epoch # 0
    /\ reads' = [reads EXCEPT !.last = "get", !.id = id,
                             !.reply = IF Resolves(id) THEN {session.snapshot} ELSE {}]
    /\ UNCHANGED <<enabled, live, session, evidence>>

Intake(report) ==
    /\ IF report.origin = "agent"
       THEN UNCHANGED evidence
       ELSE /\ "structural" \in enabled
            /\ evidence = Pending
            /\ evidence' = IF Accepted(report) THEN Evidence("published", report)
                           ELSE Unavailable
    /\ UNCHANGED <<enabled, live, session, reads>>

Missing ==
    /\ "structural" \in enabled
    /\ evidence = Pending
    /\ evidence' = Unavailable
    /\ UNCHANGED <<enabled, live, session, reads>>

Next ==
    \/ EditWorktree
    \/ StartSession(live)
    \/ /\ session.epoch # 0
       /\ StartSession(session.snapshot)
    \/ \E file \in Files : List(file)
    \/ \E id \in Ids : Get(id)
    \/ \E report \in Inputs : Intake(report)
    \/ Missing

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ enabled \in SUBSET Choices
    /\ live \in SnapshotValues
    /\ session \in [epoch: 0..MaxSessions, snapshot: SnapshotValues]
    /\ reads \in [indexed: SUBSET Files, last: {"none", "get", "list"},
                  id: Ids \cup {NoId}, reply: SUBSET SnapshotValues]
    /\ evidence \in {Pending, Unavailable}
                   \cup {Evidence("published", r) : r \in Inputs}

ConsumerGates ==
    /\ session.epoch # 0 => "mcp" \in enabled
    /\ evidence # Pending => "structural" \in enabled

IdScope ==
    /\ reads.last = "none" => reads = EmptyReads
    /\ reads.last = "list" =>
          /\ reads.id \in Ids
          /\ Resolves(reads.id)
          /\ reads.reply = {session.snapshot}
    /\ reads.last = "get" =>
          /\ reads.id \in Ids
          /\ reads.reply = IF Resolves(reads.id) THEN {session.snapshot} ELSE {}

TrustedBoundedEvidence ==
    evidence.status = "published" => Accepted(evidence.report)

StableIdsAndSnapshot ==
    [][session'.epoch = session.epoch =>
          /\ session'.snapshot = session.snapshot
          /\ reads.indexed \subseteq reads'.indexed]_vars

IndependentConsumers ==
    [][/\ enabled' = enabled
       /\ <<session', reads'>> # <<session, reads>> => UNCHANGED evidence
       /\ evidence' # evidence => UNCHANGED <<session, reads>>]_vars
=============================================================================
