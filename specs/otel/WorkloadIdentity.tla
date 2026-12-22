------------------------ MODULE WorkloadIdentity ------------------------
EXTENDS Naturals, FiniteSets

\* Bounded desired security contract, not an implementation refinement.
\* One selected job is explored at a time; "other" represents a different job.
\* Mutation switches are deliberately insecure controls, not configuration.
CONSTANTS Mutation, Probe

Providers == {"google", "azure"}
Jobs == {"exporter", "other"}
Inputs == [provider : Providers, endpoint : {"valid", "missing", "invalid"},
           policy : {"error", "warn", "ignore"}, exporting : BOOLEAN,
           permission : BOOLEAN, proxy : BOOLEAN, redirect : BOOLEAN, exportRedirect : BOOLEAN,
           impersonate : BOOLEAN, staticAuth : BOOLEAN, oidcEnv : BOOLEAN,
           cloud : {"public", "usgovernment", "china"}]
VARIABLES input, pc, outcome, diagnostic, minted, assertionOwner,
          exchangeCount, exchangeFailed, access, accessOwner, expired,
          sent, dropped, destination, auth, leaks, redacted, iamUsed,
          issuedAudience, exchangeTarget, exchangeScope,
          refreshes, refreshFailed, forcedRefresh, rejected, sentStale

Audience == IF input.provider = "google" THEN "github-google-provider" ELSE "azure-token-exchange"
ExchangeTarget == IF input.provider = "google" THEN "google-sts" ELSE input.cloud
ExchangeScope == IF input.provider = "google" THEN "cloud-platform" ELSE input.cloud
PolicyOutcome == IF input.policy = "error" THEN "failed" ELSE "skipped"
PolicyDiagnostic == CASE input.policy = "error" -> "error"
                         [] input.policy = "warn" -> "warning"
                         [] OTHER -> "none"

\* Only gh-aw-minted Azure tokens in a process with the GitHub OIDC request
\* environment may refresh. A failed refresh starts the cooldown, which outlasts
\* the bounded run, so no further refresh (proactive or forced) is attempted.
RefreshEligible == input.provider = "azure" /\ ~input.staticAuth /\ input.oidcEnv
RefreshAllowed == (RefreshEligible \/ Mutation = "refresh") /\
                  (~refreshFailed \/ Mutation = "refresh-unbounded")
MaxProactiveRefreshes == IF Mutation = "refresh-unbounded" THEN 3 ELSE 1

vars == <<input, pc, outcome, diagnostic, minted, assertionOwner,
          exchangeCount, exchangeFailed, access, accessOwner, expired,
          sent, dropped, destination, auth, leaks, redacted, iamUsed,
          issuedAudience, exchangeTarget, exchangeScope,
          refreshes, refreshFailed, forcedRefresh, rejected, sentStale>>

Init ==
  /\ input \in Inputs
  /\ pc = "setup" /\ outcome = "pending" /\ diagnostic = "none"
  /\ minted = 0 /\ assertionOwner = "none" /\ exchangeCount = 0
  /\ exchangeFailed = FALSE /\ access = FALSE /\ accessOwner = "none"
  /\ expired = FALSE /\ sent = FALSE /\ dropped = FALSE
  /\ destination = "none" /\ auth = "none" /\ leaks = {}
  /\ redacted = TRUE /\ iamUsed = FALSE
  /\ issuedAudience = "none" /\ exchangeTarget = "none" /\ exchangeScope = "none"
  /\ refreshes = 0 /\ refreshFailed = FALSE /\ forcedRefresh = FALSE
  /\ rejected = FALSE /\ sentStale = FALSE

\* Variables untouched by the setup, mint, exchange and IAM phases.
refreshVars == <<refreshes, refreshFailed, forcedRefresh, rejected, sentStale>>

Setup ==
  /\ pc = "setup"
  /\ IF ~input.exporting
       THEN /\ pc' = IF Mutation = "nonexporting-mint" THEN "mint" ELSE "done"
            /\ outcome' = IF Mutation = "nonexporting-mint" THEN "pending" ELSE "skipped"
            /\ diagnostic' = "none"
       ELSE IF input.endpoint # "valid"
         THEN /\ pc' = IF (Mutation = "missing-send" /\ input.endpoint = "missing") \/
                          (Mutation = "invalid-send" /\ input.endpoint = "invalid")
                        THEN "mint" ELSE "done"
              /\ outcome' = IF pc' = "mint"
                            THEN "pending"
                            ELSE IF input.policy = "error" /\ Mutation = "missing-error"
                                 THEN "skipped" ELSE PolicyOutcome
              /\ diagnostic' = IF input.policy = "warn" /\ Mutation = "missing-warning"
                                THEN "none" ELSE PolicyDiagnostic
         ELSE /\ pc' = "mint" /\ outcome' = "pending" /\ diagnostic' = "none"
  /\ UNCHANGED <<input, minted, assertionOwner, exchangeCount, exchangeFailed,
                  access, accessOwner, expired, sent, dropped, destination, auth,
                  leaks, redacted, iamUsed, issuedAudience, exchangeTarget, exchangeScope>>
  /\ UNCHANGED refreshVars

Mint ==
  /\ pc = "mint"
  /\ IF input.permission
       THEN /\ minted' = 1
            /\ assertionOwner' = IF Mutation = "shared-assertion" THEN "other" ELSE "exporter"
            /\ issuedAudience' = IF Mutation = "audience" THEN "wrong" ELSE Audience
            /\ pc' = "exchange" /\ outcome' = "pending" /\ diagnostic' = "none"
       ELSE /\ minted' = 0 /\ assertionOwner' = "none"
            /\ issuedAudience' = "none"
            /\ pc' = "done"
            /\ outcome' = IF Mutation = "permission-policy" THEN "failed" ELSE PolicyOutcome
            /\ diagnostic' = IF Mutation = "permission-policy" THEN "error" ELSE PolicyDiagnostic
  /\ UNCHANGED <<input, exchangeCount, exchangeFailed, access, accessOwner,
                  expired, sent, dropped, destination, auth, leaks, redacted, iamUsed,
                  exchangeTarget, exchangeScope>>
  /\ UNCHANGED refreshVars

Exchange ==
  /\ pc = "exchange"
  /\ \E success \in BOOLEAN :
       /\ exchangeCount' = 1
       /\ exchangeFailed' = (~success \/ input.redirect)
       /\ pc' = IF success /\ ~input.redirect
                   THEN IF input.provider = "google" /\ input.impersonate /\ Mutation # "skip-iam" THEN "iam" ELSE "ready"
                   ELSE IF Mutation = "exchange-fail-open" THEN "ready" ELSE "done"
       /\ access' = (success /\ ~input.redirect)
       /\ accessOwner' = IF access' THEN assertionOwner ELSE "none"
       /\ outcome' = IF exchangeFailed' /\ Mutation # "exchange-fail-open"
                        THEN IF Mutation = "exchange-policy" THEN "failed" ELSE PolicyOutcome
                        ELSE "pending"
       /\ diagnostic' = IF exchangeFailed'
                           THEN IF Mutation = "exchange-policy" THEN "error" ELSE PolicyDiagnostic
                           ELSE "none"
  /\ leaks' = leaks
       \cup (IF Mutation = "redirect" /\ input.redirect THEN {"assertion-redirect"} ELSE {})
       \cup (IF Mutation = "proxy" /\ input.proxy THEN {"assertion-proxy"} ELSE {})
       \cup (IF Mutation = "issuer-header" THEN {"exporter-header-issuer"} ELSE {})
  /\ dropped' = exchangeFailed'
  /\ exchangeTarget' = IF Mutation = "exchange-target" THEN "wrong" ELSE ExchangeTarget
  /\ exchangeScope' = IF Mutation = "exchange-scope" THEN "wrong" ELSE ExchangeScope
  /\ UNCHANGED <<input, minted, assertionOwner, expired, sent,
                  destination, auth, redacted, iamUsed, issuedAudience>>
  /\ UNCHANGED refreshVars

Impersonate ==
  /\ pc = "iam"
  /\ \E success \in BOOLEAN :
       /\ iamUsed' = TRUE
       /\ access' = success
       /\ accessOwner' = IF success THEN accessOwner ELSE "none"
       /\ exchangeFailed' = ~success
       /\ pc' = IF success THEN "ready"
                ELSE IF Mutation = "exchange-fail-open" THEN "ready" ELSE "done"
       /\ outcome' = IF ~success /\ Mutation # "exchange-fail-open"
                        THEN IF Mutation = "exchange-policy" THEN "failed" ELSE PolicyOutcome
                        ELSE "pending"
       /\ diagnostic' = IF success THEN "none"
                        ELSE IF Mutation = "exchange-policy" THEN "error" ELSE PolicyDiagnostic
       /\ dropped' = ~success
  /\ UNCHANGED <<input, minted, assertionOwner, exchangeCount, expired,
                  sent, destination, auth, leaks, redacted, issuedAudience, exchangeTarget, exchangeScope>>
  /\ UNCHANGED refreshVars

\* The token enters the refresh skew window (or expires) once per bounded run.
Expire ==
  /\ pc = "ready" /\ access /\ ~expired /\ refreshes = 0
  /\ expired' = TRUE
  /\ UNCHANGED <<input, pc, outcome, diagnostic, minted, assertionOwner,
                  exchangeCount, exchangeFailed, access, accessOwner,
                  sent, dropped, destination, auth, leaks, redacted, iamUsed,
                  issuedAudience, exchangeTarget, exchangeScope>>
  /\ UNCHANGED refreshVars

\* The provider rejects a token that has not reached its recorded expiry
\* (revocation or clock skew); the next export receives HTTP 401.
Reject ==
  /\ pc = "ready" /\ access /\ ~rejected /\ refreshes = 0
  /\ rejected' = TRUE
  /\ UNCHANGED <<input, pc, outcome, diagnostic, minted, assertionOwner,
                  exchangeCount, exchangeFailed, access, accessOwner, expired,
                  sent, dropped, destination, auth, leaks, redacted, iamUsed,
                  issuedAudience, exchangeTarget, exchangeScope,
                  refreshes, refreshFailed, forcedRefresh, sentStale>>

\* Proactive refresh before an export: a new GitHub assertion is used solely
\* for a repeated exchange at the same target and scope.
Refresh ==
  /\ pc = "ready" /\ access /\ expired
  /\ RefreshAllowed /\ refreshes < MaxProactiveRefreshes
  /\ \E success \in BOOLEAN :
       /\ refreshes' = refreshes + 1
       /\ exchangeCount' = exchangeCount + 1
       /\ refreshFailed' = ~success
       /\ expired' = (expired /\ ~success)
       /\ rejected' = (rejected /\ ~success)
       /\ accessOwner' = IF success /\ Mutation = "refresh-owner" THEN "other" ELSE accessOwner
  /\ exchangeScope' = IF Mutation = "refresh-scope" THEN "wrong" ELSE exchangeScope
  /\ UNCHANGED <<input, pc, outcome, diagnostic, minted, assertionOwner,
                  exchangeFailed, access, sent, dropped, destination, auth, leaks,
                  redacted, iamUsed, issuedAudience, exchangeTarget,
                  forcedRefresh, sentStale>>

\* An expired or rejected managed token receives HTTP 401. The exporter then
\* performs at most one forced refresh and retries once with the new token.
Export ==
  /\ pc = "ready"
  /\ \E success \in BOOLEAN :
     LET initialAuth == IF Mutation = "assertion-export" THEN "assertion"
                        ELSE IF input.staticAuth /\ Mutation # "replace-static" THEN "static"
                        ELSE IF access THEN "access" ELSE "none"
         unauthorized == initialAuth = "access" /\ (expired \/ rejected)
         forced == unauthorized /\ RefreshAllowed /\ refreshes < 2
         recovered == forced /\ success
         failOpen == unauthorized /\ ~recovered /\ Mutation = "refresh-fail-open"
     IN /\ forcedRefresh' = forced
        /\ refreshes' = IF forced THEN refreshes + 1 ELSE refreshes
        /\ exchangeCount' = IF forced THEN exchangeCount + 1 ELSE exchangeCount
        /\ refreshFailed' = (refreshFailed \/ (forced /\ ~success))
        /\ expired' = (expired /\ ~recovered)
        /\ rejected' = (rejected /\ ~recovered)
        /\ accessOwner' = IF recovered /\ Mutation = "refresh-owner" THEN "other" ELSE accessOwner
        /\ auth' = IF failOpen THEN "none" ELSE initialAuth
        /\ sentStale' = (unauthorized /\ ~recovered /\ ~failOpen)
  /\ sent' = TRUE
  /\ destination' = IF Mutation = "endpoint" THEN "unapproved" ELSE "configured"
  /\ dropped' = (exchangeFailed \/ input.exportRedirect \/ sentStale')
  /\ outcome' = IF dropped' THEN "dropped" ELSE "exported"
  /\ pc' = "done"
  /\ redacted' = (Mutation # "redaction")
  /\ leaks' = leaks \cup
       (IF Mutation = "export-redirect" /\ input.exportRedirect THEN {"auth-redirect"} ELSE {}) \cup
       (IF Mutation = "export-proxy" /\ input.proxy THEN {"auth-proxy"} ELSE {})
  /\ exchangeScope' = IF Mutation = "refresh-scope" /\ forcedRefresh' THEN "wrong" ELSE exchangeScope
  /\ UNCHANGED <<input, diagnostic, minted, assertionOwner, exchangeFailed,
                  access, iamUsed, issuedAudience, exchangeTarget>>

Done == pc = "done" /\ UNCHANGED vars
Next == Setup \/ Mint \/ Exchange \/ Impersonate \/ Expire \/ Reject \/ Refresh \/ Export \/ Done
Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ input \in Inputs /\ pc \in {"setup", "mint", "exchange", "iam", "ready", "done"}
  /\ outcome \in {"pending", "skipped", "failed", "dropped", "exported"}
  /\ diagnostic \in {"none", "warning", "error"}
  /\ minted \in 0..1 /\ assertionOwner \in Jobs \cup {"none"}
  /\ exchangeCount \in 0..4 /\ refreshes \in 0..3 /\ accessOwner \in Jobs \cup {"none"}
  /\ destination \in {"none", "configured", "unapproved"}
  /\ auth \in {"none", "static", "access", "assertion"}
  /\ issuedAudience \in {"none", "wrong", "github-google-provider", "azure-token-exchange"}
  /\ exchangeTarget \in {"none", "wrong", "google-sts", "public", "usgovernment", "china"}
  /\ exchangeScope \in {"none", "wrong", "cloud-platform", "public", "usgovernment", "china"}
  /\ leaks \subseteq {"assertion-redirect", "assertion-proxy", "exporter-header-issuer",
                      "auth-redirect", "auth-proxy"}
  /\ {exchangeFailed, access, expired, sent, dropped, redacted, iamUsed,
      refreshFailed, forcedRefresh, rejected, sentStale} \subseteq BOOLEAN

JobIsolation ==
  /\ minted > 0 => input.exporting /\ input.permission /\ assertionOwner = "exporter"
  /\ access => accessOwner = "exporter"
  /\ sent => input.exporting /\ minted = 1
EndpointBinding == sent => input.endpoint = "valid" /\ destination = "configured"
MissingPolicy ==
  pc = "done" /\ input.exporting /\ input.endpoint # "valid" =>
    /\ ~sent /\ minted = 0 /\ outcome = PolicyOutcome /\ diagnostic = PolicyDiagnostic
PermissionPolicy ==
  pc = "done" /\ input.exporting /\ input.endpoint = "valid" /\ ~input.permission =>
    /\ ~sent /\ minted = 0 /\ exchangeCount = 0
    /\ outcome = PolicyOutcome /\ diagnostic = PolicyDiagnostic
NoCredentialLeak == leaks = {} /\ (~sent \/ auth # "assertion") /\ redacted
FailedExchange == exchangeFailed => ~sent /\ ~access /\ dropped
ExchangeFailurePolicy ==
  exchangeFailed => outcome = PolicyOutcome /\ diagnostic = PolicyDiagnostic
\* Refresh is bounded (one proactive plus one forced), limited to eligible
\* processes, and every refresh is exactly one repeated exchange. An export
\* that still carries an expired or rejected token is dropped.
TokenLifetime ==
  /\ refreshes > 0 => RefreshEligible
  /\ refreshes <= 2
  /\ exchangeCount <= 1 + refreshes
  /\ refreshes > 0 => exchangeCount = 1 + refreshes
  /\ sentStale => dropped /\ outcome = "dropped"
Authorization ==
  sent => IF input.staticAuth THEN auth = "static"
          ELSE auth = "access" /\ access /\ accessOwner = "exporter"
ProviderFlow ==
  /\ iamUsed => input.provider = "google" /\ input.impersonate
  /\ sent /\ input.provider = "google" /\ input.impersonate => iamUsed
  /\ minted > 0 => issuedAudience = Audience
  /\ exchangeCount > 0 => exchangeTarget = ExchangeTarget /\ exchangeScope = ExchangeScope
Safety == TypeOK /\ JobIsolation /\ EndpointBinding /\ MissingPolicy /\ PermissionPolicy /\
          NoCredentialLeak /\ FailedExchange /\ ExchangeFailurePolicy /\ TokenLifetime /\ Authorization /\ ProviderFlow

\* False invariants are existential reachability probes, not liveness claims.
ProbeAbsent ==
  CASE Probe = "google" -> ~(outcome = "exported" /\ input.provider = "google" /\ ~input.impersonate)
    [] Probe = "google-iam" -> ~(outcome = "exported" /\ iamUsed)
    [] Probe = "google-iam-failed" -> ~(outcome = "failed" /\ exchangeFailed /\ iamUsed)
    [] Probe = "azure" -> ~(outcome = "exported" /\ input.provider = "azure" /\ input.cloud = "public")
    [] Probe = "azure-usgovernment" -> ~(outcome = "exported" /\ input.provider = "azure" /\ input.cloud = "usgovernment")
    [] Probe = "azure-china" -> ~(outcome = "exported" /\ input.provider = "azure" /\ input.cloud = "china")
    [] Probe = "missing-error" -> ~(outcome = "failed" /\ input.endpoint = "missing" /\ input.policy = "error")
    [] Probe = "missing-warn" -> ~(outcome = "skipped" /\ input.endpoint = "missing" /\ input.policy = "warn")
    [] Probe = "missing-ignore" -> ~(outcome = "skipped" /\ input.endpoint = "missing" /\ input.policy = "ignore")
    [] Probe = "invalid" -> ~(outcome = "failed" /\ input.endpoint = "invalid" /\ ~sent)
    [] Probe = "invalid-warn" -> ~(outcome = "skipped" /\ diagnostic = "warning" /\ input.endpoint = "invalid" /\ ~sent)
    [] Probe = "invalid-ignore" -> ~(outcome = "skipped" /\ diagnostic = "none" /\ input.endpoint = "invalid" /\ ~sent)
    [] Probe = "permission" -> ~(outcome = "failed" /\ input.endpoint = "valid" /\ ~input.permission /\ input.exporting /\ ~sent)
    [] Probe = "permission-warn" -> ~(outcome = "skipped" /\ diagnostic = "warning" /\ input.endpoint = "valid" /\ ~input.permission /\ input.exporting /\ ~sent)
    [] Probe = "permission-ignore" -> ~(outcome = "skipped" /\ diagnostic = "none" /\ input.endpoint = "valid" /\ ~input.permission /\ input.exporting /\ ~sent)
    [] Probe = "exchange-failed" -> ~(outcome = "failed" /\ exchangeFailed /\ ~sent)
    [] Probe = "exchange-warn" -> ~(outcome = "skipped" /\ diagnostic = "warning" /\ exchangeFailed /\ ~sent)
    [] Probe = "exchange-ignore" -> ~(outcome = "skipped" /\ diagnostic = "none" /\ exchangeFailed /\ ~sent)
    [] Probe = "iam-warn" -> ~(outcome = "skipped" /\ diagnostic = "warning" /\ exchangeFailed /\ iamUsed /\ ~sent)
    [] Probe = "iam-ignore" -> ~(outcome = "skipped" /\ diagnostic = "none" /\ exchangeFailed /\ iamUsed /\ ~sent)
    [] Probe = "expired" -> ~(outcome = "dropped" /\ expired /\ auth = "access")
    [] Probe = "refresh" -> ~(outcome = "exported" /\ refreshes = 1 /\ ~forcedRefresh /\ ~refreshFailed)
    [] Probe = "forced-refresh" -> ~(outcome = "exported" /\ forcedRefresh /\ ~expired /\ ~rejected)
    [] Probe = "refresh-failed" -> ~(outcome = "dropped" /\ refreshFailed /\ sentStale)
    [] Probe = "static-auth" -> ~(outcome = "exported" /\ auth = "static")
    [] Probe = "proxy" -> ~(outcome = "exported" /\ input.proxy)
    [] Probe = "redirect" -> ~(outcome = "failed" /\ exchangeFailed /\ input.redirect)
    [] Probe = "export-redirect" -> ~(outcome = "dropped" /\ sent /\ input.exportRedirect)
    [] Probe = "nonexporter" -> ~(outcome = "skipped" /\ ~input.exporting)
    [] OTHER -> TRUE
=============================================================================
