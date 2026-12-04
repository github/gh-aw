package workqueue

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// RenderBoardRows bounds the card rows of each kanban column, keeping the board readable
// and well inside GitHub's Issue body limit for any pool size.
const RenderBoardRows = 30

// renderColumns are the board columns: the issue status of each Work state, in board order.
var renderColumns = [...][2]string{{"available", "Todo"}, {"claimed", "In progress"}, {"completed", "Done"}, {"cancelled", "Not planned"}}

// renderLabel keeps only ASCII letters, digits and `._:/-_`, then cuts to limit bytes.
// Rendered text is therefore ASCII and safe inside Markdown tables (work_queue_render.cjs label).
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

// RenderPool renders one pool's kanban board as a Markdown table whose columns are the
// issue statuses of task Issues. It is pure and byte-identical to work_queue_render.cjs renderPool.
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
	renderBoard(&out, state, works)
	return out.String()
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
	lanes := make([][]*WorkState, len(renderColumns))
	titles := make([]string, len(renderColumns))
	for column, entry := range renderColumns {
		for _, work := range works {
			if work.State == entry[0] {
				lanes[column] = append(lanes[column], work)
			}
		}
		titles[column] = entry[1] + " (" + strconv.Itoa(len(lanes[column])) + ")"
	}
	slices.SortStableFunc(lanes[0], func(a, b *WorkState) int { return cmp.Compare(a.Priority, b.Priority) })
	out.WriteString("| " + strings.Join(titles, " | ") + " |\n")
	out.WriteString("|" + strings.Repeat(" --- |", len(renderColumns)) + "\n")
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
}
