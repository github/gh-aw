package workqueue

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRenderPool(t *testing.T) {
	require.Equal(t, "No tasks in pool `missing`.\n", RenderPool(NewProjection(), "missing"))

	log, works := pruningLedger(t)
	state, err := Replay(log)
	require.NoError(t, err)
	id := func(key string) string { return works[key].WorkID[:8] }
	expected := strings.Join([]string{
		"```mermaid",
		"flowchart LR",
		"  classDef pending fill:#fff8c5,stroke:#9a6700,color:#1f2328",
		"  classDef running fill:#ddf4ff,stroke:#0969da,color:#1f2328",
		"  classDef completed fill:#dafbe1,stroke:#1a7f37,color:#1f2328",
		"  classDef cancelled fill:#ffebe9,stroke:#cf222e,color:#1f2328",
		"  classDef gate fill:#f6f8fa,stroke:#59636e,color:#1f2328",
		`  subgraph g0["graph"]`,
		`    w0["` + id("x") + ` x"]:::completed`,
		`    w1["` + id("y") + ` y"]:::completed`,
		`    w2["` + id("z") + ` z"]:::pending`,
		`    w3["` + id("gated") + ` gated"]:::pending`,
		`    w4["` + id("lost") + ` lost"]:::cancelled`,
		`    w5["` + id("backed") + ` backed"]:::completed`,
		"  end",
		`  x0(["owner/repo#71 completed"]):::gate`,
		`  x1(["owner/repo#72 completed"]):::gate`,
		"  w0 --> w1",
		"  w1 --> w2",
		"  x0 -.-> w3",
		"  x1 -.-> w4",
		"```",
		"",
		"| Pending (2) | Running (0) | Completed (3) |",
		"| --- | --- | --- |",
		"| `" + id("z") + "` P3 |  | `" + id("x") + "` |",
		"| `" + id("gated") + "` P3 blocked |  | `" + id("y") + "` |",
		"|  |  | #73 `" + id("backed") + "` |",
		"",
		"Cancelled (1): `" + id("lost") + "` operator",
		"",
	}, "\n")
	require.Equal(t, expected, RenderPool(state, "default"))
}
