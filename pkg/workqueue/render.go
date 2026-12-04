package workqueue

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Render bounds: the Mermaid graph and the kanban board stay readable and well
// inside GitHub's Issue body limit for any pool size.
const (
	// RenderGraphWorks bounds the Work nodes of one rendered graph.
	RenderGraphWorks = 60
	// RenderGraphEdges bounds the dependency edges of one rendered graph.
	RenderGraphEdges = 200
	// RenderBoardRows bounds the card rows of each kanban column.
	RenderBoardRows = 30
)

var renderClasses = map[string]string{"available": "pending", "claimed": "running", "completed": "completed", "cancelled": "cancelled"}

const renderClassDefs = "  classDef pending fill:#fff8c5,stroke:#9a6700,color:#1f2328\n" +
	"  classDef running fill:#ddf4ff,stroke:#0969da,color:#1f2328\n" +
	"  classDef completed fill:#dafbe1,stroke:#1a7f37,color:#1f2328\n" +
	"  classDef cancelled fill:#ffebe9,stroke:#cf222e,color:#1f2328\n" +
	"  classDef gate fill:#f6f8fa,stroke:#59636e,color:#1f2328\n"

// renderLabel keeps only ASCII letters, digits and `._:/-_`, then cuts to limit bytes.
// Rendered text is therefore ASCII and safe inside Mermaid labels and Markdown tables
// (work_queue_render.cjs label).
func renderLabel(text string, limit int) string {
	var builder strings.Builder
	for index := 0; index < len(text) && builder.Len() < limit; index++ {
		char := text[index]
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || strings.IndexByte("._:/-_", char) >= 0 {
			builder.WriteByte(char)
		}
	}
	return builder.String()
}

func renderID8(work *WorkState) string {
	return work.WorkID[:min(8, len(work.WorkID))]
}

// RenderPool renders one pool's dependency graph (Mermaid) and kanban board as
// Markdown. It is pure and byte-identical to work_queue_render.cjs renderPool.
func RenderPool(state Projection, pool string) string {
	works := make([]*WorkState, 0)
	for _, work := range state.Works {
		if work.Pool == pool {
			works = append(works, work)
		}
	}
	if len(works) == 0 {
		return "No tasks in pool `" + renderLabel(pool, 64) + "`.\n"
	}
	slices.SortFunc(works, func(a, b *WorkState) int {
		return cmp.Or(FIFOCompare(a.Position, b.Position), strings.Compare(a.WorkID, b.WorkID))
	})
	var out strings.Builder
	notes := renderGraph(&out, works)
	for _, note := range notes {
		out.WriteString("\n" + note + "\n")
	}
	out.WriteString("\n")
	renderBoard(&out, state, works)
	return out.String()
}

// renderGraph writes the fenced Mermaid block and returns the truncation notes.
func renderGraph(out *strings.Builder, works []*WorkState) []string {
	// Unfinished Work first, then terminal Work, each in FIFO order; render in FIFO order.
	selected := make([]*WorkState, 0, min(len(works), RenderGraphWorks))
	for _, terminal := range []bool{false, true} {
		for _, work := range works {
			if terminalWork(work) == terminal && len(selected) < RenderGraphWorks {
				selected = append(selected, work)
			}
		}
	}
	slices.SortFunc(selected, func(a, b *WorkState) int {
		return cmp.Or(FIFOCompare(a.Position, b.Position), strings.Compare(a.WorkID, b.WorkID))
	})
	nodes := make(map[string]string, len(selected))
	graphs := []string{}
	members := map[string][]*WorkState{}
	for index, work := range selected {
		nodes[work.WorkID] = "w" + strconv.Itoa(index)
		if _, seen := members[work.GraphID]; !seen {
			graphs = append(graphs, work.GraphID)
		}
		members[work.GraphID] = append(members[work.GraphID], work)
	}
	type edge struct{ from, to string }
	var edges []edge
	gates := map[string]string{}
	var gateLines []string
	total := 0
	for _, work := range selected {
		for _, dependency := range work.DependsOn {
			var from string
			if dependency.Kind == "work" {
				node, ok := nodes[dependency.WorkID]
				if !ok {
					continue
				}
				from = node
			}
			total++
			if len(edges) >= RenderGraphEdges {
				continue
			}
			if dependency.Kind != "work" {
				key := GateKey(*dependency.Resource, dependency.Condition)
				gate, ok := gates[key]
				if !ok {
					gate = "x" + strconv.Itoa(len(gateLines))
					gates[key] = gate
					text := renderLabel(dependency.Resource.Repository, 60) + "#" + renderLabel(dependency.Resource.Number, 20) + " " + dependency.Condition
					gateLines = append(gateLines, "  "+gate+"([\""+text+"\"]):::gate\n")
				}
				from = gate
			}
			edges = append(edges, edge{from, nodes[work.WorkID]})
		}
	}
	out.WriteString("```mermaid\nflowchart LR\n")
	out.WriteString(renderClassDefs)
	node := func(work *WorkState, indent string) {
		text := renderID8(work)
		if key := renderLabel(work.NodeKey, 28); key != "" {
			text += " " + key
		}
		out.WriteString(indent + nodes[work.WorkID] + "[\"" + text + "\"]:::" + renderClasses[work.State] + "\n")
	}
	subgraphs := 0
	for _, graph := range graphs {
		group := members[graph]
		if len(group) == 1 {
			node(group[0], "  ")
			continue
		}
		title := renderLabel(graph, 48)
		if title == "" {
			title = renderID8(group[0])
		}
		out.WriteString("  subgraph g" + strconv.Itoa(subgraphs) + "[\"" + title + "\"]\n")
		subgraphs++
		for _, work := range group {
			node(work, "    ")
		}
		out.WriteString("  end\n")
	}
	for _, line := range gateLines {
		out.WriteString(line)
	}
	for _, edge := range edges {
		arrow := " --> "
		if edge.from[0] == 'x' {
			arrow = " -.-> "
		}
		out.WriteString("  " + edge.from + arrow + edge.to + "\n")
	}
	out.WriteString("```\n")
	var notes []string
	if len(works) > RenderGraphWorks {
		notes = append(notes, "Graph shows "+strconv.Itoa(RenderGraphWorks)+" of "+strconv.Itoa(len(works))+" tasks (unfinished first).")
	}
	if total > RenderGraphEdges {
		notes = append(notes, "Graph shows "+strconv.Itoa(RenderGraphEdges)+" of "+strconv.Itoa(total)+" dependency edges.")
	}
	return notes
}

// renderCard is one kanban card: Issue reference, short Work ID and column details.
func renderCard(state Projection, work *WorkState) string {
	parts := []string{}
	if issue := work.Tracker; issue != nil && issue.Kind == "issue" {
		ref := "#" + renderLabel(issue.Number, 20)
		if issue.Repository != state.Repository {
			ref = renderLabel(issue.Repository, 100) + ref
		}
		parts = append(parts, ref)
	}
	parts = append(parts, "`"+renderID8(work)+"`")
	switch work.State {
	case "available":
		parts = append(parts, "P"+strconv.Itoa(work.Priority))
		if ready, _ := state.DependencyStatus(work); !ready {
			parts = append(parts, "blocked")
		}
	case "claimed":
		parts = append(parts, "attempt "+strconv.Itoa(work.Attempts+1))
	case "cancelled":
		if work.CancellationReason != "" {
			parts = append(parts, work.CancellationReason)
		}
	}
	return strings.Join(parts, " ")
}

func renderBoard(out *strings.Builder, state Projection, works []*WorkState) {
	columns := map[string][]*WorkState{}
	for _, work := range works {
		columns[work.State] = append(columns[work.State], work)
	}
	pending := slices.Clone(columns["available"])
	slices.SortStableFunc(pending, func(a, b *WorkState) int { return cmp.Compare(a.Priority, b.Priority) })
	lanes := [][]*WorkState{pending, columns["claimed"], columns["completed"]}
	out.WriteString("| Pending (" + strconv.Itoa(len(lanes[0])) + ") | Running (" + strconv.Itoa(len(lanes[1])) + ") | Completed (" + strconv.Itoa(len(lanes[2])) + ") |\n")
	out.WriteString("| --- | --- | --- |\n")
	rows := 0
	for _, lane := range lanes {
		height := min(len(lane), RenderBoardRows)
		if len(lane) > RenderBoardRows {
			height++
		}
		rows = max(rows, height)
	}
	for row := range rows {
		cells := make([]string, len(lanes))
		for column, lane := range lanes {
			switch {
			case row < min(len(lane), RenderBoardRows):
				cells[column] = renderCard(state, lane[row])
			case row == RenderBoardRows && len(lane) > RenderBoardRows:
				cells[column] = "+" + strconv.Itoa(len(lane)-RenderBoardRows) + " more"
			}
		}
		out.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	cancelled := columns["cancelled"]
	if len(cancelled) == 0 {
		return
	}
	cards := make([]string, 0, min(len(cancelled), RenderBoardRows))
	for _, work := range cancelled[:min(len(cancelled), RenderBoardRows)] {
		cards = append(cards, renderCard(state, work))
	}
	line := "Cancelled (" + strconv.Itoa(len(cancelled)) + "): " + strings.Join(cards, ", ")
	if len(cancelled) > RenderBoardRows {
		line += ", +" + strconv.Itoa(len(cancelled)-RenderBoardRows) + " more"
	}
	out.WriteString("\n" + line + "\n")
}
