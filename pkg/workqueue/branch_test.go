package workqueue

import (
	"context"
	"fmt"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"testing"

	"github.com/stretchr/testify/require"
)

func testBranch(store *memoryLedgerStore) Branch {
	return Branch{Remote: testRepository, Name: protocol.DefaultBranch, store: store}
}

func ledgerBytes(t *testing.T, log []protocol.QueueCommit) []byte {
	t.Helper()
	data, err := protocol.Serialize(log)
	require.NoError(t, err)
	return data
}

func submitOperations(t *testing.T, works ...protocol.WorkDefinition) (protocol.WorkIDsParameters, OperationsFor) {
	t.Helper()
	ids := []string{}
	values := []any{}
	for _, work := range works {
		ids = append(ids, work.WorkID)
		values = append(values, work)
	}
	operations := mustOps(t, values...)
	return protocol.WorkIDsParameters{WorkIDs: ids}, func(protocol.Projection, protocol.Request) ([]protocol.Operation, error) { return operations, nil }
}

func TestBranchReadsAbsentAndEmptyLedgerAsEmptyQueue(t *testing.T) {
	store := newMemoryLedgerStore()
	snapshot, err := testBranch(store).Read(context.Background())
	require.NoError(t, err)
	require.Empty(t, snapshot.Head)
	require.Empty(t, snapshot.State.Works)
	store.install(nil)
	snapshot, err = testBranch(store).Read(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, snapshot.Head)
	require.Empty(t, snapshot.State.Transactions)
}

func TestBranchRejectsLegacyHeadWithResetGuidance(t *testing.T) {
	for _, version := range []int{3, 4, 5} {
		store := newMemoryLedgerStore()
		store.install(fmt.Appendf(nil, `{"actor":{},"operations":[],"version":%d}`+"\n", version))
		_, err := testBranch(store).Read(context.Background())
		requireCode(t, err, "unsupported_protocol")
		require.Contains(t, err.Error(), "archive and delete the queue branch", "v%d", version)
	}
}

func TestBranchPublishCreatesAndExtendsTheLog(t *testing.T) {
	store := newMemoryLedgerStore()
	branch := testBranch(store)
	parameters, operationsFor := submitOperations(t, testWork(t, "a", nil))
	published, err := branch.Publish(context.Background(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.True(t, published.Committed)
	require.False(t, published.Recovered)
	require.Nil(t, published.Commit.Previous)
	parameters, operationsFor = submitOperations(t, testWork(t, "b", nil))
	published, err = branch.Publish(context.Background(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.True(t, published.Committed)
	snapshot, err := branch.Read(context.Background())
	require.NoError(t, err)
	require.Len(t, snapshot.State.Transactions, 2)
	require.Len(t, snapshot.State.Works, 2)
	// Republishing a committed request recovers it without a write.
	writes := store.writes
	again, err := branch.Publish(context.Background(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.True(t, again.Recovered)
	require.Equal(t, writes, store.writes)
}

func TestBranchPublishReplansAfterLostCompareAndSwap(t *testing.T) {
	store := newMemoryLedgerStore()
	store.install(ledgerBytes(t, testSubmit(t, nil, testWork(t, "a", nil), testWork(t, "b", nil))))
	branch := testBranch(store)
	concurrent := testDispatchParameters(func(parameters *protocol.DispatchParameters) { parameters.Concurrency = 1 })
	store.beforeWrite = func() {
		current, err := branch.Read(context.Background())
		require.NoError(t, err)
		log, _ := testDispatchNext(t, current.State.Transactions, testDispatchParameters(func(parameters *protocol.DispatchParameters) { parameters.Concurrency, parameters.MaxClaims = 1, 15 }))
		store.install(ledgerBytes(t, log))
	}
	plans := 0
	published, err := branch.Publish(context.Background(), testDispatcher, "dispatch_next", concurrent, func(state protocol.Projection, request protocol.Request) ([]protocol.Operation, error) {
		plans++
		decision, err := protocol.PlanDispatch(state, concurrent, request.ID)
		if err != nil {
			return nil, err
		}
		values := []any{}
		for _, operation := range decision.Operations {
			values = append(values, operation)
		}
		return mustOps(t, values...), nil
	})
	require.NoError(t, err)
	require.Equal(t, 2, plans)
	require.False(t, published.Committed, "the re-read head is at capacity")
}

func TestBranchPublishRecoversAmbiguousWriteAndExhaustsCompareAndSwap(t *testing.T) {
	store := newMemoryLedgerStore()
	store.ambiguousOnce = true
	branch := testBranch(store)
	parameters, operationsFor := submitOperations(t, testWork(t, "a", nil))
	published, err := branch.Publish(context.Background(), testAdministrator, "submit", parameters, operationsFor)
	require.NoError(t, err)
	require.True(t, published.Recovered)

	conflicts := 0
	parameters, operationsFor = submitOperations(t, testWork(t, "b", nil))
	_, err = branch.Publish(context.Background(), testAdministrator, "submit", parameters, func(state protocol.Projection, request protocol.Request) ([]protocol.Operation, error) {
		conflicts++
		store.beforeWrite = func() { store.install(store.commits[store.headSHA].data) }
		return operationsFor(state, request)
	})
	requireCode(t, err, "cas_exhausted")
	require.Equal(t, protocol.CasAttempts, conflicts)
}

func TestBranchPublishRejectsForeignActor(t *testing.T) {
	parameters, operationsFor := submitOperations(t, testWork(t, "a", nil))
	foreign := protocol.Actor{Role: "administrator", Repository: "other/repo"}
	_, err := testBranch(newMemoryLedgerStore()).Publish(context.Background(), foreign, "submit", parameters, operationsFor)
	requireCode(t, err, "actor_unauthorized")
}

func TestBranchCheckpointReplacesTheLog(t *testing.T) {
	store := newMemoryLedgerStore()
	log := testSubmit(t, nil, testWork(t, "a", nil))
	log, _ = testDispatchNext(t, log, testDispatchParameters(nil))
	store.install(ledgerBytes(t, log))
	branch := testBranch(store)
	skipped, err := branch.Checkpoint(context.Background(), testReconciler, 2)
	require.NoError(t, err)
	require.False(t, skipped.Checkpointed)
	result, err := branch.Checkpoint(context.Background(), testReconciler, 1)
	require.NoError(t, err)
	require.True(t, result.Checkpointed)
	require.Equal(t, 2, result.Lines)
	snapshot, err := branch.Read(context.Background())
	require.NoError(t, err)
	require.Len(t, snapshot.State.Transactions, 1)
	require.Equal(t, 3, snapshot.State.Commits)
	require.Len(t, snapshot.State.Works, 1)
	require.Equal(t, store.commits[result.Head].parent, store.commits[store.headSHA].parent)
}
