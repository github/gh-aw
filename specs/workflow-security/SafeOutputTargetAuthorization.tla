------------------- MODULE SafeOutputTargetAuthorization -------------------
EXTENDS Naturals

CONSTANT Fault
ASSUME Fault \in {"none", "message-override", "ignored-temp-deferral",
                  "egress-context-bypass", "wildcard-number-omitted",
                  "raw-context", "live-context", "live-temporary",
                  "empty-allowlist", "wildcard-default", "context-default",
                  "case-sensitive", "lowercase-effect", "staged-write",
                  "artifact-warn-write", "artifact-unreadable-scan", "artifact-path-handoff",
                  "artifact-ignore-limit"}

VARIABLE s
vars == <<s>>
Discussions == {"update_discussion", "close_discussion"}
Repos == {"Acme/Service", "acme/service", "acme/other",
          "other/service", "other/other"}
Canonical(repo) == IF repo = "Acme/Service" THEN "acme/service" ELSE repo
FirstAllowed(policy) ==
    CASE policy = "exact" -> "Acme/Service"
      [] policy = "org" -> "acme/*"
      [] policy = "repo" -> "*/service"
      [] policy = "all" -> "*"
      [] OTHER -> ""
Matches(repo, policy) ==
    \/ policy = "all"
    \/ policy = "exact" /\ Canonical(repo) = "acme/service"
    \/ policy = "org" /\ Canonical(repo) \in {"acme/service", "acme/other"}
    \/ policy = "repo" /\ Canonical(repo) \in {"acme/service", "other/service"}
Allowed(repo, configured, policy) ==
    \/ configured \in Repos /\ Canonical(repo) = Canonical(configured)
    \/ Matches(repo, policy)

\* Numbers, slug validity and glob matching are finite equivalence classes.
InitDiscussion ==
    \E kind \in Discussions, selector \in {"triggering", "fixed", "*"},
       origin \in {"native", "routed", "missing"},
       ref \in {"missing", "numeric", "temporary"}, ready \in BOOLEAN,
       staged \in BOOLEAN:
      s = [kind |-> kind, stage |-> "egress", selector |-> selector,
           origin |-> origin, ref |-> ref, ready |-> ready, staged |-> staged,
           liveContext |-> IF origin = "missing" THEN 0 ELSE 1,
           liveTemporary |-> 2, prepared |-> 0, effect |-> 0,
           queued |-> FALSE, authorized |-> FALSE, rejected |-> FALSE,
           mutated |-> FALSE, retried |-> FALSE, lastEvent |-> "Init"]

InitDispatch ==
    \E configured \in {"", "*", "acme/*", "Acme/Service"},
       policy \in {"none", "exact", "org", "repo", "all"},
       message \in Repos \cup {"", "*"}, staged \in BOOLEAN:
      s = [kind |-> "dispatch_repository", stage |-> "prepare",
           configured |-> configured, policy |-> policy, message |-> message,
           staged |-> staged, prepared |-> "", effect |-> "",
           authorized |-> FALSE, rejected |-> FALSE, lastEvent |-> "Init"]

InitArtifact ==
    \E input \in {"inline", "file", "unsafe-file"}, readable \in BOOLEAN,
       verdict \in {"success", "warning", "failure", "skipped", "missing"},
       allowed \in BOOLEAN, staged \in BOOLEAN,
       guardrail \in {"within-limits", "count-exhausted", "body-too-large",
                      "sanitized-body-too-large", "type-not-allowed"}:
      s = [kind |-> "create_issue_artifact", stage |-> "egress",
           input |-> input, readable |-> readable, verdict |-> verdict,
           allowed |-> allowed, staged |-> staged, guardrail |-> guardrail, recorded |-> "",
           authorized |-> FALSE, rejected |-> FALSE, effect |-> "",
           lastEvent |-> "Init"]

Init == InitDiscussion \/ InitDispatch \/ InitArtifact

RecordArtifact ==
    /\ s.kind = "create_issue_artifact" /\ s.stage = "egress"
    /\ LET accept == s.input # "unsafe-file"
       IN s' = [s EXCEPT !.stage = IF accept THEN "prepare" ELSE "done",
            !.recorded = IF ~accept THEN "" ELSE
                         IF s.input = "file" /\ Fault = "artifact-path-handoff" THEN "path" ELSE "body",
            !.rejected = ~accept, !.lastEvent = "RecordArtifact"]

GateArtifact ==
    /\ s.kind = "create_issue_artifact" /\ s.stage = "prepare"
    /\ LET accept == (s.readable \/ Fault = "artifact-unreadable-scan")
                     /\ (s.verdict = "success" \/ (s.verdict = "warning" /\ Fault = "artifact-warn-write"))
       IN s' = [s EXCEPT !.stage = IF accept THEN "authority" ELSE "done",
            !.rejected = ~accept, !.lastEvent = "GateArtifact"]

AuthorizeArtifact ==
    /\ s.kind = "create_issue_artifact" /\ s.stage = "authority"
    /\ s' = [s EXCEPT !.stage = IF s.allowed THEN "execute" ELSE "done",
              !.authorized = s.allowed /\ ~s.staged, !.rejected = ~s.allowed,
              !.lastEvent = "AuthorizeArtifact"]

ExecuteArtifact ==
    /\ s.kind = "create_issue_artifact" /\ s.stage = "execute"
    /\ LET withinLimits == s.guardrail = "within-limits" \/ Fault = "artifact-ignore-limit"
       IN s' = [s EXCEPT !.stage = "done",
                !.effect = IF ~s.staged /\ withinLimits THEN "body" ELSE @,
                !.rejected = ~withinLimits, !.lastEvent = "ExecuteArtifact"]

Egress ==
    /\ s.kind \in Discussions /\ s.stage = "egress"
    /\ LET contextOK == s.selector # "triggering" \/ s.origin # "missing"
                        \/ (Fault = "egress-context-bypass" /\ s.ref # "missing")
           numberOK == s.selector # "*" \/ s.ref # "missing"
                       \/ Fault = "wildcard-number-omitted"
           accept == contextOK /\ numberOK
       IN s' = [s EXCEPT !.stage = IF accept THEN "prepare" ELSE "done",
                        !.queued = accept, !.rejected = ~accept,
                        !.lastEvent = "Egress"]

PrepareDiscussion ==
    /\ s.kind \in Discussions /\ s.stage = "prepare"
    /\ LET defer == s.ref = "temporary" /\ ~s.ready
                    /\ (s.selector = "*" \/ Fault = "ignored-temp-deferral")
           number == IF s.selector = "*" \/ (Fault = "message-override" /\ s.ref # "missing")
                     THEN IF s.ref = "missing" THEN 0 ELSE s.liveTemporary
                     ELSE IF s.selector = "fixed" THEN 1
                     ELSE IF Fault = "raw-context" /\ s.origin = "routed"
                          THEN 0 ELSE s.liveContext
       IN s' = [s EXCEPT
           !.stage = IF defer THEN "deferred" ELSE IF number = 0 THEN "done" ELSE "authority",
           !.prepared = IF defer THEN 0 ELSE number,
           !.rejected = ~defer /\ number = 0, !.lastEvent = "Prepare"]

Retry ==
    /\ s.kind \in Discussions /\ s.stage = "deferred"
    /\ s' = [s EXCEPT !.stage = "prepare", !.ready = TRUE,
                      !.retried = TRUE, !.lastEvent = "Retry"]

\* Model mutation during the authority wait, not an authorized context refresh.
Mutate ==
    /\ s.kind \in Discussions /\ s.stage = "authority" /\ ~s.mutated
    /\ s' = [s EXCEPT !.liveContext = 2, !.liveTemporary = 1,
                      !.mutated = TRUE, !.lastEvent = "MutateLiveInputs"]

AuthorizeDiscussion ==
    /\ s.kind \in Discussions /\ s.stage = "authority"
    /\ s' = [s EXCEPT !.stage = "execute", !.authorized = TRUE,
                      !.lastEvent = "Authorize"]

PrepareDispatch ==
    /\ s.kind = "dispatch_repository" /\ s.stage = "prepare"
    /\ LET repo == IF s.message # "" THEN s.message
                   ELSE IF s.configured # "" THEN s.configured
                   ELSE FirstAllowed(s.policy)
           allowed == Allowed(repo, s.configured, s.policy)
                      \/ (Fault = "empty-allowlist" /\ s.policy = "none")
                      \/ (Fault = "wildcard-default" /\ s.configured = "*")
                      \/ (Fault = "context-default" /\ repo = "other/other")
           accept == repo \in Repos /\ allowed
                     /\ ~(Fault = "case-sensitive" /\ repo = "acme/service"
                          /\ s.configured = "Acme/Service" /\ s.policy = "none")
       IN s' = [s EXCEPT !.prepared = repo,
                        !.stage = IF accept THEN "execute" ELSE "done",
                        !.authorized = accept, !.rejected = ~accept,
                        !.lastEvent = "ValidateDispatch"]

Execute ==
    /\ s.stage = "execute"
    /\ s.kind # "create_issue_artifact"
    /\ LET target == IF s.kind \in Discussions
                     THEN IF Fault = "live-context" /\ s.selector = "triggering"
                          THEN s.liveContext
                          ELSE IF Fault = "live-temporary" /\ s.selector = "*" /\ s.ref = "temporary"
                               THEN s.liveTemporary ELSE s.prepared
                     ELSE IF Fault = "lowercase-effect" THEN Canonical(s.prepared) ELSE s.prepared
       IN s' = [s EXCEPT !.stage = "done",
                        !.effect = IF ~s.staged \/ Fault = "staged-write" THEN target ELSE @,
                        !.lastEvent = "Execute"]

Next == Egress \/ PrepareDiscussion \/ Retry \/ Mutate \/
        AuthorizeDiscussion \/ PrepareDispatch \/ Execute \/
        RecordArtifact \/ GateArtifact \/ AuthorizeArtifact \/ ExecuteArtifact
Spec == Init /\ [][Next]_vars

HasEffect == IF s.kind \in Discussions THEN s.effect # 0 ELSE s.effect # ""
TypeOK ==
    /\ s.kind \in Discussions \cup {"dispatch_repository", "create_issue_artifact"}
    /\ s.stage \in {"egress", "prepare", "deferred", "authority", "execute", "done"}
    /\ s.staged \in BOOLEAN /\ s.authorized \in BOOLEAN /\ s.rejected \in BOOLEAN
    /\ IF s.kind \in Discussions
       THEN /\ s.selector \in {"triggering", "fixed", "*"}
            /\ s.origin \in {"native", "routed", "missing"}
            /\ s.ref \in {"missing", "numeric", "temporary"}
            /\ s.prepared \in 0..2 /\ s.effect \in 0..2
            /\ s.liveContext \in 0..2 /\ s.liveTemporary \in 1..2
            /\ s.ready \in BOOLEAN /\ s.queued \in BOOLEAN
            /\ s.mutated \in BOOLEAN /\ s.retried \in BOOLEAN
       ELSE IF s.kind = "create_issue_artifact"
       THEN /\ s.input \in {"inline", "file", "unsafe-file"}
            /\ s.readable \in BOOLEAN /\ s.allowed \in BOOLEAN
            /\ s.verdict \in {"success", "warning", "failure", "skipped", "missing"}
            /\ s.guardrail \in {"within-limits", "count-exhausted", "body-too-large",
                                "sanitized-body-too-large", "type-not-allowed"}
            /\ s.recorded \in {"", "body", "path"} /\ s.effect \in {"", "body"}
       ELSE /\ s.configured \in {"", "*", "acme/*", "Acme/Service"}
            /\ s.policy \in {"none", "exact", "org", "repo", "all"}
            /\ s.message \in Repos \cup {"", "*"}
            /\ s.prepared \in Repos \cup {"", "*", "acme/*", "*/service"}
            /\ s.effect \in Repos \cup {""}
EgressContextRequired ==
    s.kind \in Discussions =>
      (s.queued /\ s.selector = "triggering" => s.origin # "missing")
WildcardNumberRequired ==
    s.kind \in Discussions =>
      (s.queued /\ s.selector = "*" => s.ref # "missing")
TrustedDiscussion ==
    s.kind \in Discussions =>
      (s.prepared # 0 /\ s.selector # "*" => s.prepared = 1)
RoutedContextAvailable ==
    s.kind \in Discussions =>
      (s.origin = "routed" /\ s.selector = "triggering" => ~s.rejected)
EffectiveDeferralOnly ==
    s.kind \in Discussions =>
      (s.stage = "deferred" => s.selector = "*" /\ s.ref = "temporary")
DeferredBeforeAuthorization == s.stage = "deferred" => ~s.authorized /\ ~HasEffect
BoundEffect ==
    HasEffect => s.authorized /\
      (IF s.kind = "create_issue_artifact" THEN s.allowed ELSE s.effect = s.prepared)
ArtifactBodyOnly ==
    s.kind = "create_issue_artifact" =>
      (s.recorded # "" => s.recorded = "body" /\ s.input # "unsafe-file")
ArtifactCleanDetection ==
    s.kind = "create_issue_artifact" =>
      (s.authorized \/ HasEffect => s.readable /\ s.verdict = "success")
ArtifactGuardrails ==
    s.kind = "create_issue_artifact" /\ HasEffect => s.guardrail = "within-limits"
DispatchContainment ==
    s.kind = "dispatch_repository" =>
      (s.authorized => s.prepared \in Repos /\ Allowed(s.prepared, s.configured, s.policy))
DispatchAvailability ==
    s.kind = "dispatch_repository" /\ s.stage \in {"execute", "done"} =>
      (s.prepared \in Repos /\ Allowed(s.prepared, s.configured, s.policy) => s.authorized)
RejectedNoEffect == s.rejected => ~HasEffect
StagedNoEffect == s.staged => ~HasEffect

\* Deliberately false predicates establish secure-profile reachability.
NoUpdate == ~(s.kind = "update_discussion" /\ HasEffect)
NoFileArtifact == ~(s.kind = "create_issue_artifact" /\ s.input = "file" /\ HasEffect)
NoClose == ~(s.kind = "close_discussion" /\ HasEffect)
NoRoutedUpdate ==
    s.kind \in Discussions => ~(s.origin = "routed" /\ s.selector = "triggering" /\ HasEffect)
NoDeferredRetry == s.kind \in Discussions => ~(s.retried /\ HasEffect)
NoIgnoredTemporary ==
    s.kind \in Discussions => ~(s.selector # "*" /\ s.ref = "temporary" /\ ~s.ready /\ HasEffect)
NoFrozenContext ==
    s.kind \in Discussions => ~(s.selector = "triggering" /\ s.mutated /\ HasEffect)
NoDispatch == ~(s.kind = "dispatch_repository" /\ HasEffect)
NoWildcardDispatch ==
    s.kind = "dispatch_repository" => ~(s.policy = "all" /\ s.configured = "" /\ HasEffect)
NoRejectedDispatch == ~(s.kind = "dispatch_repository" /\ s.rejected)
=============================================================================
