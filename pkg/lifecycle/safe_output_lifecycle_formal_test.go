//go:build !integration

// Formal predicates from specs/safe-output-lifecycle.md ("Delivery", "Adoption
// registry", "Merge and survival"):
//
//	P1 identity is stable across snapshots; distinct invocations stay distinct
//	P2 delivery event time and observation time are kept separate
//	P3 target URLs must be exact HTTPS resources on the execution host
//	P4 unknown output types fail closed (unknown adoption, not value-eligible)
//	P5 non-value-eligible types are not_applicable, never accepted
//	P6 fallback delivery only for rules that explicitly allow it
//	P7 API failure records unavailable coverage and never fabricates reversal
//	P8 reversal requires an observed prior acceptance
//	P9 replay never rolls back a later provider observation
//	P10 equal-clock conflicting adoption evidence fails explicitly
//	P11 an observation can never precede delivery
package lifecycle_test

import (
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/lifecycle"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var formalDeliveredAt = time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)

func formalIdentity(outputType string) lifecycle.Identity {
	return lifecycle.Identity{
		Host: "github.com", Repository: "org/source", Workflow: "worker",
		RunID: 42, RunAttempt: 1, InvocationID: "worker:1", EvidenceID: "result:1",
		Type: outputType, TargetURL: "https://github.com/org/target/issues/7", TargetRepository: "org/target",
	}
}

func formalDelivery(t *testing.T, identity lifecycle.Identity) lifecycle.Record {
	t.Helper()
	record, err := lifecycle.Delivered(identity, formalDeliveredAt, formalDeliveredAt.Add(time.Minute), "safe-output-manifest")
	require.NoError(t, err)
	return record
}

func TestFormalP1IdentityIsStableAcrossSnapshotsAndDistinctForInvocations(t *testing.T) {
	first := formalDelivery(t, formalIdentity("add_labels"))
	again := formalDelivery(t, formalIdentity("add_labels"))
	assert.Equal(t, first.ID, again.ID, "repeated snapshots of one delivery must share an identity")

	other := formalIdentity("add_labels")
	other.InvocationID = "worker:2"
	assert.NotEqual(t, first.ID, formalDelivery(t, other).ID, "distinct invocations must remain distinct")

	otherAttempt := formalIdentity("add_labels")
	otherAttempt.RunAttempt = 2
	assert.NotEqual(t, first.ID, formalDelivery(t, otherAttempt).ID, "distinct run attempts must remain distinct")
}

func TestFormalP2DeliveryAndObservationClocksAreSeparate(t *testing.T) {
	observed := formalDeliveredAt.Add(time.Hour)
	record, err := lifecycle.Delivered(formalIdentity("create_issue"), formalDeliveredAt, observed, "safe-output-manifest")
	require.NoError(t, err)
	assert.True(t, record.Delivery.At.Equal(formalDeliveredAt), "delivery time must be the event time")
	assert.True(t, record.Delivery.ObservedAt.Equal(observed), "observation time must not replace the event time")

	_, err = lifecycle.Delivered(formalIdentity("create_issue"), time.Time{}, observed, "safe-output-manifest")
	assert.Error(t, err, "missing delivery event time must not be inferred from polling time")
}

func TestFormalP3TargetMustBeExactHTTPSOnExecutionHost(t *testing.T) {
	for name, target := range map[string]string{
		"other host":   "https://ghe.example.com/org/target/issues/7",
		"http scheme":  "http://github.com/org/target/issues/7",
		"query string": "https://github.com/org/target/issues/7?x=1",
		"userinfo":     "https://user@github.com/org/target/issues/7",
	} {
		t.Run(name, func(t *testing.T) {
			identity := formalIdentity("create_issue")
			identity.TargetURL = target
			_, err := lifecycle.Delivered(identity, formalDeliveredAt, formalDeliveredAt, "safe-output-manifest")
			assert.Error(t, err, "target %q must be rejected", target)
		})
	}
}

func TestFormalP4UnknownTypesFailClosed(t *testing.T) {
	record := formalDelivery(t, formalIdentity("connector_custom"))
	assert.Equal(t, "delivered", record.Delivery.State, "delivery is still established for custom types")
	assert.Equal(t, "unknown", record.Adoption.State, "unknown types must not claim adoption")
	assert.Equal(t, "unsupported", record.Adoption.Coverage, "unknown types must report unsupported coverage")

	_, registered := lifecycle.RuleFor("connector_custom")
	assert.False(t, registered, "unregistered type must have no rule")
}

func TestFormalP5NonValueEligibleTypesAreNotApplicable(t *testing.T) {
	rule, ok := lifecycle.RuleFor("noop")
	require.True(t, ok, "noop must be registered")
	assert.False(t, rule.ValueEligible, "noop must not be value-eligible")

	record := formalDelivery(t, formalIdentity("noop"))
	assert.Equal(t, "not_applicable", record.Adoption.State, "non-value-eligible types must be not_applicable")
	assert.NotEqual(t, "accepted", record.Adoption.State, "non-value-eligible types must never be accepted")

	observation := lifecycle.Observation{
		State: "accepted", At: formalDeliveredAt.Add(time.Minute), ObservedAt: formalDeliveredAt.Add(time.Minute),
		AcceptanceKind: "explicit_human", HumanVerified: true,
	}
	_, err := lifecycle.Observe(formalDelivery(t, formalIdentity("create_issue")), observation)
	require.NoError(t, err, "the same observation must be valid for a value-eligible type")
	_, err = lifecycle.Observe(record, observation)
	assert.ErrorContains(t, err, "adoption requires a registered value-eligible output type")
}

func TestFormalP6FallbackDeliveryOnlyWhereRuleAllowsIt(t *testing.T) {
	accepted := formalDelivery(t, formalIdentity("add_labels"))
	assert.Equal(t, "accepted", accepted.Adoption.State)
	assert.Equal(t, "fallback_delivery", accepted.Adoption.AcceptanceKind)
	assert.False(t, accepted.Adoption.HumanVerified, "fallback delivery must not claim human verification")

	pending := formalDelivery(t, formalIdentity("create_pull_request"))
	assert.Equal(t, "pending", pending.Adoption.State, "proposals must not be accepted at delivery")

	_, err := lifecycle.Observe(pending, lifecycle.Observation{
		State: "accepted", At: formalDeliveredAt, ObservedAt: formalDeliveredAt.Add(time.Minute),
		AcceptanceKind: "fallback_delivery",
	})
	assert.Error(t, err, "fallback acceptance must be rejected where the rule does not allow it")
}

func TestFormalP7APIFailureDoesNotFabricateReversal(t *testing.T) {
	record := formalDelivery(t, formalIdentity("add_labels"))
	observed := formalDeliveredAt.Add(time.Hour)
	failed, err := lifecycle.Observe(record, lifecycle.Observation{ObservedAt: observed, Error: "HTTP 404"})
	require.NoError(t, err)
	assert.Equal(t, "unavailable", failed.Adoption.Coverage, "API failure must record unavailable coverage")
	assert.Equal(t, "accepted", failed.Adoption.State, "API failure must not change the prior decision")
	assert.Equal(t, "unknown", failed.Survival.State, "API failure must not fabricate a reversal or survival")
	assert.Empty(t, failed.ReversalSignal, "API failure must not fabricate a reversal signal")
	assert.True(t, failed.ReversedAt.IsZero(), "API failure must not fabricate a reversal time")
}

func TestFormalP8ReversalRequiresPriorAcceptance(t *testing.T) {
	pending := formalDelivery(t, formalIdentity("create_pull_request"))
	closed, err := lifecycle.Observe(pending, lifecycle.Observation{
		State: "rejected", Signal: "closed_without_merge", At: formalDeliveredAt.Add(time.Minute),
		ObservedAt: formalDeliveredAt.Add(time.Hour),
	})
	require.NoError(t, err)
	assert.Equal(t, "rejected", closed.Adoption.State)
	assert.NotEqual(t, "reversed", closed.Survival.State, "a rejection without prior acceptance is not a reversal")
	assert.Empty(t, closed.ReversalSignal, "a rejection without prior acceptance must not set a reversal signal")
}

func TestFormalP9ReplayDoesNotRollBackLaterObservation(t *testing.T) {
	base := formalDelivery(t, formalIdentity("create_pull_request"))
	decided, err := lifecycle.Observe(base, lifecycle.Observation{
		State: "accepted", Signal: "merged", At: formalDeliveredAt.Add(time.Minute),
		ObservedAt: formalDeliveredAt.Add(2 * time.Hour), AcceptanceKind: "explicit_human", HumanVerified: true,
		Actor: lifecycle.Actor{Login: "maintainer", Type: "User"},
	})
	require.NoError(t, err)

	replay := formalDelivery(t, formalIdentity("create_pull_request"))
	merged, err := lifecycle.Merge(decided, replay)
	require.NoError(t, err)
	assert.Equal(t, "accepted", merged.Adoption.State, "replayed delivery must not roll back a later decision")
	assert.Equal(t, decided.Adoption.ObservedAt.UTC(), merged.Adoption.ObservedAt.UTC())
}

func TestFormalP10EqualClockConflictFailsExplicitly(t *testing.T) {
	clock := formalDeliveredAt.Add(time.Hour)
	base := formalDelivery(t, formalIdentity("create_pull_request"))
	first, err := lifecycle.Observe(base, lifecycle.Observation{
		State: "rejected", Signal: "closed_without_merge", ObservedAt: clock,
	})
	require.NoError(t, err)
	second, err := lifecycle.Observe(base, lifecycle.Observation{
		State: "pending", Signal: "reopened", ObservedAt: clock,
	})
	require.NoError(t, err)

	_, err = lifecycle.Merge(first, second)
	assert.ErrorContains(t, err, "conflicting equal-clock adoption evidence")
}

func TestFormalP11ObservationCannotPrecedeDelivery(t *testing.T) {
	record := formalDelivery(t, formalIdentity("create_pull_request"))
	_, err := lifecycle.Observe(record, lifecycle.Observation{
		State: "rejected", Signal: "closed_without_merge",
		At: formalDeliveredAt.Add(-time.Minute), ObservedAt: formalDeliveredAt.Add(time.Hour),
	})
	assert.ErrorContains(t, err, "precedes delivery")
}
