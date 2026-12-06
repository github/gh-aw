package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const sessionTestHeader = `{"type":"session.format","data":{"version":1},"provenance":{"component":"collector"}}` + "\n"
const sessionTestAgentEvent = `{"type":"assistant.message","data":{"content":"Session download works.\n"},"timestamp":"2026-10-02T00:00:01Z","id":"native-1","provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":0}}` + "\n"

func checkpointSessionForTest(prefix string) string {
	digest := sha256.Sum256([]byte(prefix))
	checkpoint := fmt.Sprintf(
		`{"type":"session.checkpoint","data":{"algorithm":"sha256","digest":%q,"eventCount":%d,"version":1},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl","index":%d}}`,
		hex.EncodeToString(digest[:]), strings.Count(prefix, "\n"), strings.Count(prefix, "\n"),
	)
	return prefix + checkpoint + "\n"
}
