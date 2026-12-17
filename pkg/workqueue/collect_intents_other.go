//go:build !unix && !js && !wasm

package workqueue

import (
	"os"
)

// Without O_NOFOLLOW every staged file is rejected.
func openIntentSource(string) (*os.File, error) {
	return nil, plainError("work_queue_collection_no_follow_unavailable")
}

func openIntentDestination(string) (*os.File, error) {
	return nil, plainError("work_queue_collection_no_follow_unavailable")
}

func intentFileLinks(os.FileInfo) uint64 { return 0 }
