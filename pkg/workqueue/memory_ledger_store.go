package workqueue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

// memoryLedgerStore is an in-memory queue branch (tests and the testing oracle).
// beforeWrite runs before the next write (a concurrent writer); conflicts fails
// that many next writes with errLedgerConflict; ambiguousOnce lands the next
// write but loses its response.
type memoryLedgerStore struct {
	commits       map[string]memoryCommit
	headSHA       string
	serial        int
	writes        int
	beforeWrite   func()
	conflicts     int
	ambiguousOnce bool
}

type memoryCommit struct {
	parent string
	data   []byte
}

func newMemoryLedgerStore() *memoryLedgerStore {
	return &memoryLedgerStore{commits: map[string]memoryCommit{}}
}

// install commits data on the head; identities are the first 40 hex digits of
// SHA-256 over "commit-<serial>".
func (s *memoryLedgerStore) install(data []byte) string {
	s.serial++
	sum := sha256.Sum256(fmt.Appendf(nil, "commit-%d", s.serial))
	sha := hex.EncodeToString(sum[:])[:40]
	s.commits[sha] = memoryCommit{parent: s.headSHA, data: data}
	s.headSHA = sha
	return sha
}

func (s *memoryLedgerStore) head(context.Context) (string, error) { return s.headSHA, nil }

func (s *memoryLedgerStore) read(_ context.Context, head string) ([]byte, string, error) {
	commit, ok := s.commits[head]
	if !ok {
		return nil, "", errors.New("missing commit")
	}
	return commit.data, "tree-" + head, nil
}

func (s *memoryLedgerStore) write(_ context.Context, parent, _ string, content []byte, _ string) (string, error) {
	if s.beforeWrite != nil {
		hook := s.beforeWrite
		s.beforeWrite = nil
		hook()
	}
	if s.conflicts > 0 {
		s.conflicts--
		return "", errLedgerConflict
	}
	if parent != s.headSHA {
		return "", errLedgerConflict
	}
	s.writes++
	sha := s.install(content)
	if s.ambiguousOnce {
		s.ambiguousOnce = false
		return "", errors.New("connection reset")
	}
	return sha, nil
}

func (s *memoryLedgerStore) close() {}

func (s *memoryLedgerStore) defaultBranch(context.Context) (string, error) { return "main", nil }

func (s *memoryLedgerStore) advertisedRef(context.Context, string) (string, error) { return "", nil }

func (s *memoryLedgerStore) deleteRef(context.Context, string, string) error {
	return errors.New("memory ledger store has no other refs")
}
