//go:build !unix && !js && !wasm

package workqueue

import (
	"os"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Without O_NOFOLLOW every staged file is rejected.
func openIntentSource(string) (*os.File, error) {
	return nil, protocol.PlainError("work_queue_collection_no_follow_unavailable")
}

func openIntentDestination(string) (*os.File, error) {
	return nil, protocol.PlainError("work_queue_collection_no_follow_unavailable")
}

func intentFileLinks(os.FileInfo) uint64 { return 0 }
