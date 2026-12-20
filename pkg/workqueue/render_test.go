package workqueue

import (
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRenderPool(t *testing.T) {
	require.Equal(t, "No tasks in pool `missing`.\n", renderPool(protocol.NewProjection(), "missing"))

	log, works := pruningLedger(t)
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	id := func(key string) string { return works[key].WorkID[:8] }
	expected := strings.Join([]string{
		"| Todo (2) | In progress (0) | Done (3) | Not planned (1) |",
		"| --- | --- | --- | --- |",
		"| `" + id("z") + "` P3 |  | `" + id("x") + "` | `" + id("lost") + "` operator |",
		"| `" + id("gated") + "` P3 blocked |  | `" + id("y") + "` |  |",
		"|  |  | #73 `" + id("backed") + "` |  |",
		"",
	}, "\n")
	require.Equal(t, expected, renderPool(state, "default"))
}
