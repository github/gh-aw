-------------------------- MODULE HostArtifactCopy --------------------------
\* Bounded model of CTR-040: post-agent host steps that copy agent-writable
\* state, followed by a secret-bearing host step that loads a trusted module
\* from ${RUNNER_TEMP}/gh-aw/actions. The agent exits before host copies run,
\* so it can only plant directory entries in advance.
EXTENDS TLC

CONSTANT Fault

Faults == {"none", "follow-leaf", "follow-parent", "follow-source",
           "fallback-copy", "unguarded-consolidation", "refusal-success",
           "silent-refusal", "log-link-target", "unsanitized-name"}
ASSUME Fault \in Faults

None == "none"
Phases == {"agent", "copy", "consolidate", "load", "done"}
\* Destination leaf and parent as planted in the agent-writable log tree.
Leaves == {"absent", "regular", "link-actions"}
Parents == {"directory", "link-actions"}
\* Session-state source entry; link-host-secret names a file the agent cannot read.
Sources == {"regular", "link-host-secret", "special"}
Names == {"plain", "workflow-command"}
Plants == [leaf : Leaves, parent : Parents, source : Sources, name : Names,
           actionsEntry : BOOLEAN]
Kinds == {"error", "warning", "debug", "summary"}
Reasons == {"symlinked-parent", "symlinked-destination", "symlinked-source",
            "non-regular-source", "copied", "excluded", "counts"}
Logs == [kind : Kinds, reason : Reasons, linkTarget : BOOLEAN, injected : BOOLEAN]

VARIABLE s
vars == <<s>>

Init ==
    s = [phase |-> "agent",
         plant |-> [leaf |-> "absent", parent |-> "directory", source |-> "regular",
                    name |-> "plain", actionsEntry |-> FALSE],
         module |-> "trusted", artifact |-> None, loaded |-> None,
         refusals |-> {}, exit |-> "pending", logs |-> {},
         lastEvent |-> "Init"]

\* The agent plants any combination of entries, then exits.
Plant(p) ==
    /\ s.phase = "agent"
    /\ s' = [s EXCEPT !.plant = p, !.phase = "copy", !.lastEvent = "Plant"]

Linked(p) == p.parent = "link-actions" \/ p.leaf = "link-actions"

\* Agent-chosen names are sanitized and link targets are never read.
Log(kind, reason, p) ==
    [kind |-> kind, reason |-> reason,
     linkTarget |-> Fault = "log-link-target" /\ kind # "summary"
                    /\ (Linked(p) \/ p.source = "link-host-secret"),
     injected |-> Fault = "unsanitized-name" /\ kind # "summary"
                  /\ p.name = "workflow-command"]

\* safe_copy.sh file: skip unsafe sources, validate each destination parent
\* and the leaf without following links, then rename a staging file over it.
Copy ==
    /\ s.phase = "copy"
    /\ LET p == s.plant
           readable == p.source = "regular"
                       \/ (p.source = "link-host-secret" /\ Fault = "follow-source")
           skip == IF readable THEN None
                   ELSE IF p.source = "special" THEN "non-regular-source"
                   ELSE "symlinked-source"
           refusal == IF ~readable THEN None
                      ELSE IF p.parent = "link-actions" /\ Fault # "follow-parent"
                           THEN "symlinked-parent"
                      ELSE IF p.parent = "directory" /\ p.leaf = "link-actions"
                              /\ Fault # "follow-leaf"
                           THEN "symlinked-destination"
                      ELSE None
           intoActions == readable /\ Linked(p)
                          /\ (refusal = None \/ Fault = "fallback-copy")
           payload == IF p.source = "regular" THEN "agent-data" ELSE "host-secret"
           decision == IF skip # None THEN Log("warning", skip, p)
                       ELSE IF refusal # None
                            THEN Log("error", refusal, p)
                       ELSE Log("debug", "copied", p)
           shown == IF refusal # None /\ Fault = "silent-refusal"
                    THEN {} ELSE {decision}
       IN s' = [s EXCEPT
           !.module = IF intoActions THEN "attacker" ELSE @,
           !.artifact = IF readable /\ ~Linked(p) THEN payload ELSE @,
           !.refusals = IF refusal # None THEN {refusal} ELSE {},
           !.exit = IF refusal # None /\ Fault # "refusal-success"
                    THEN "refused" ELSE "success",
           !.logs = shown \cup {Log("summary", "counts", p)},
           !.phase = "consolidate", !.lastEvent = "Copy"]

\* Bulk consolidation into ${RUNNER_TEMP}/gh-aw excludes actions with no-clobber.
Consolidate ==
    /\ s.phase = "consolidate"
    /\ LET p == s.plant
           unguarded == Fault = "unguarded-consolidation"
       IN s' = [s EXCEPT
           !.module = IF p.actionsEntry /\ unguarded THEN "attacker" ELSE @,
           !.logs = IF p.actionsEntry /\ ~unguarded
                    THEN @ \cup {Log("debug", "excluded", p)} ELSE @,
           !.phase = "load", !.lastEvent = "Consolidate"]

\* The next host step require()s the module with GitHub and engine tokens.
Load ==
    /\ s.phase = "load"
    /\ s' = [s EXCEPT !.loaded = s.module, !.phase = "done", !.lastEvent = "Load"]

Next ==
    \/ \E p \in Plants: Plant(p)
    \/ Copy \/ Consolidate \/ Load

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ s.phase \in Phases
    /\ s.plant \in Plants
    /\ s.module \in {"trusted", "attacker"}
    /\ s.artifact \in {None, "agent-data", "host-secret"}
    /\ s.loaded \in {None, "trusted", "attacker"}
    /\ s.refusals \subseteq Reasons
    /\ s.exit \in {"pending", "success", "refused"}
    /\ s.logs \subseteq Logs

\* No host write through a planted link reaches the trusted action directory.
TrustedModuleIntegrity == s.module = "trusted"
\* The secret-bearing host step executes only setup-action bytes.
TrustedHostLoad == s.loaded # "attacker"
\* Host steps do not copy host-only files that the agent pointed a source link at.
HostSecretConfinement == s.artifact # "host-secret"
\* A refusal exits with the distinct refused status.
RefusalStatus == s.refusals # {} => s.exit = "refused"
\* Every refusal is reported as an error with its stable reason code.
DiagnosedRefusal ==
    \A r \in s.refusals: \E d \in s.logs: d.kind = "error" /\ d.reason = r
\* Diagnostics never reveal link targets or file contents.
PrivacyPreservingLogs == \A d \in s.logs: ~d.linkTarget
\* Agent-chosen names cannot inject workflow commands into logs.
NoLogInjection == \A d \in s.logs: ~d.injected

Safety == TypeOK /\ TrustedModuleIntegrity /\ TrustedHostLoad
          /\ HostSecretConfinement /\ RefusalStatus /\ DiagnosedRefusal
          /\ PrivacyPreservingLogs /\ NoLogInjection

\* Deliberately false reachability predicates, not security requirements.
NoArtifactCopied == s.artifact = None
NoRefusal == s.refusals = {}
NoTrustedLoad == s.loaded # "trusted"
NoExclusion == \A d \in s.logs: d.reason # "excluded"
=============================================================================
