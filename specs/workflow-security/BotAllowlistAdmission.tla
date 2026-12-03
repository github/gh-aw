------------------------- MODULE BotAllowlistAdmission -------------------------
(***************************************************************************)
(* Bounded model of one pre-activation `on.bots` allowlist decision in     *)
(* actions/setup/js/check_membership.cjs and the allowlist fallback in     *)
(* compute_text.cjs. Both use isBotAccount() from check_permissions_utils. *)
(*                                                                         *)
(* Allowlist matching canonicalizes App slug and `[bot]` spellings, and    *)
(* the installation lookup reports the status of the canonical App slug,   *)
(* independent of which account triggered the event. The account type is  *)
(* therefore the only trustworthy distinction between an App and a User    *)
(* account whose login equals the App slug. GitHub reserves `[bot]` logins *)
(* for App accounts; plain logins may be Users or built-in Bot identities. *)
(*                                                                         *)
(* `pull_request` covers both `pull_request` and `pull_request_target`.    *)
(* On those events the runtime makes installation optional for an actor    *)
(* whose canonical login is a Copilot name (GH_AW_COPILOT_BOT_NAMES). The  *)
(* compiler emits that list only when on.bots names a Copilot identity,    *)
(* and BotPath still requires a matched, verified Bot account. The CTR-027 *)
(* confused-deputy guard that precedes this decision is not modeled.       *)
(***************************************************************************)
EXTENDS TLC

CONSTANT Fault
ASSUME Fault \in {"none", "type-check-bypass", "sender-mismatch-trust",
                  "lookup-fail-open", "install-optional-everywhere",
                  "pr-install-optional-any-actor"}

Surfaces == {"membership", "compute-text"}
Events == {"repository_dispatch", "pull_request", "other"}
Actors == {"my-app", "my-app[bot]", "copilot-swe-agent", "copilot-swe-agent[bot]", "other"}
Senders == Actors \cup {"github-actions[bot]", "absent"}
AllowEntries == {"my-app", "my-app[bot]", "copilot-swe-agent", "none"}
AccountTypes == {"Bot", "User"}
Lookups == {"found", "not-found", "error"}
InstallStatuses == {"active", "absent", "error"}
PermissionLookups == {"granted", "denied", "error"}

VARIABLES surface, event, actor, actorType, sender, senderType, allowEntry,
          lookup, install, roleOK, permissionLookup
vars == <<surface, event, actor, actorType, sender, senderType, allowEntry,
          lookup, install, roleOK, permissionLookup>>

Canon(login) ==
    CASE login = "my-app[bot]" -> "my-app"
      [] login = "copilot-swe-agent[bot]" -> "copilot-swe-agent"
      [] OTHER -> login
ReservedBotLogin(login) ==
    login \in {"my-app[bot]", "copilot-swe-agent[bot]", "github-actions[bot]"}
CopilotNames == {"copilot-swe-agent"}

Matched == allowEntry # "none" /\ Canon(actor) = Canon(allowEntry)

\* isBotAccount(): trust the webhook sender only when it is the actor;
\* otherwise require a successful users-API lookup; fail closed.
VerifiedBot ==
    IF Fault = "type-check-bypass" THEN TRUE
    ELSE IF sender = actor THEN senderType = "Bot"
    ELSE IF Fault = "sender-mismatch-trust" /\ sender # "absent"
         THEN senderType = "Bot"
    ELSE IF lookup = "found" THEN actorType = "Bot"
    ELSE Fault = "lookup-fail-open"

BotPath == Matched /\ VerifiedBot
\* isCopilotPullRequestActor(): a Copilot name on a pull_request event.
CopilotPullRequestActor ==
    event = "pull_request" /\
    (Canon(actor) \in CopilotNames \/ Fault = "pr-install-optional-any-actor")
InstallOptional ==
    \/ event = "repository_dispatch"
    \/ CopilotPullRequestActor
    \/ Fault = "install-optional-everywhere"

MembershipDecision ==
    IF BotPath /\ install = "active" THEN "authorized_bot"
    ELSE IF BotPath /\ install = "absent" /\ InstallOptional
         THEN "authorized_bot"
    \* Lookup errors deny; they never satisfy an install-optional exception.
    ELSE IF BotPath THEN "bot_not_active"
    ELSE IF roleOK THEN "authorized"
    ELSE "insufficient_permissions"

ComputeTextDecision ==
    IF permissionLookup = "granted" THEN "write"
    ELSE IF permissionLookup = "error" /\ BotPath THEN "bot-write"
    ELSE "none"

Init ==
    /\ surface \in Surfaces
    /\ event \in Events
    /\ actor \in Actors
    /\ actorType \in (IF ReservedBotLogin(actor) THEN {"Bot"} ELSE AccountTypes)
    /\ sender \in Senders
    \* Webhook sender metadata and the users API are trusted platform data.
    /\ senderType \in
         (IF sender = actor THEN {actorType}
          ELSE IF ReservedBotLogin(sender) THEN {"Bot"}
          ELSE AccountTypes)
    /\ allowEntry \in AllowEntries
    /\ lookup \in Lookups
    /\ install \in InstallStatuses
    /\ roleOK \in BOOLEAN
    /\ permissionLookup \in PermissionLookups
    /\ (permissionLookup = "granted") => roleOK

Next == UNCHANGED vars
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ surface \in Surfaces
    /\ event \in Events
    /\ actor \in Actors
    /\ actorType \in AccountTypes
    /\ sender \in Senders
    /\ senderType \in AccountTypes
    /\ allowEntry \in AllowEntries
    /\ lookup \in Lookups
    /\ install \in InstallStatuses
    /\ roleOK \in BOOLEAN
    /\ permissionLookup \in PermissionLookups

\* Only a matched account of type Bot can use the allowlist on either surface.
AllowlistRequiresBotAccount ==
    /\ (surface = "membership" /\ MembershipDecision \in {"authorized_bot", "bot_not_active"})
         => (Matched /\ actorType = "Bot")
    /\ (surface = "compute-text" /\ ComputeTextDecision = "bot-write")
         => (Matched /\ actorType = "Bot")

\* A User account is decided by on.roles alone, whatever its login.
NonBotUsesRoles ==
    (surface = "membership" /\ actorType = "User") =>
        MembershipDecision = IF roleOK THEN "authorized" ELSE "insufficient_permissions"

\* CTR-029: an uninstalled allowlisted Bot is admitted only when the lookup
\* conclusively reports it absent, and only on repository_dispatch or, for an
\* allowlisted Copilot identity, on pull_request events.
AllowlistAdmissionRequiresInstallation ==
    (surface = "membership" /\ MembershipDecision = "authorized_bot") =>
        \/ install = "active"
        \/ /\ install = "absent"
           /\ \/ event = "repository_dispatch"
              \/ event = "pull_request" /\ Canon(actor) \in CopilotNames

\* Completeness: an installed, allowlisted Bot that sent the event is admitted.
VerifiedSenderBotAdmitted ==
    (surface = "membership" /\ Matched /\ sender = actor /\ actorType = "Bot" /\
     install = "active") => MembershipDecision = "authorized_bot"

\* Completeness: the Copilot pull_request exception remains reachable for a
\* verified, allowlisted Copilot Bot whose installation is conclusively absent.
CopilotPullRequestBotAdmitted ==
    (surface = "membership" /\ event = "pull_request" /\ Matched /\
     Canon(actor) \in CopilotNames /\ sender = actor /\ actorType = "Bot" /\
     install = "absent") => MembershipDecision = "authorized_bot"

=====================================================================================
