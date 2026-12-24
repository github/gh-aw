package uasdtw

import (
	"math"

	"github.com/github/gh-aw/pkg/uas"
)

var units = [...]string{"inputTokens", "outputTokens", "cacheReadInputTokens", "cacheCreationInputTokens", "aic", "requestMs", "toolMs", "contextFraction"}

type measurements struct {
	value, cumulative, share [len(units)]float64
	mask                     uint16
	inclusive                string
}

func numeric(v any) (float64, bool) {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int:
		n = float64(x)
	case int64:
		n = float64(x)
	default:
		return 0, false
	}
	return n, n >= 0 && n <= 1<<53-1
}

// Select one accounting stream, even when the collector and native agent
// both report the same requests.
var priority = map[string]int{
	"firewall:firewall.token_usage": 5,
	"agent:context.inference":       4,
	"usage:usage.report":            3,
	"agent:usage.report":            2,
	"agent:subagent.request":        1,
}

func tokenValues(e uas.Event) ([4]any, any) {
	usage, _ := e.Data["usage"].(map[string]any)
	if e.Type == "subagent.request" {
		usage = e.Data
	}
	var tokens [4]any
	for i, key := range units[:4] {
		tokens[i] = usage[key]
	}
	if e.Type == "subagent.request" {
		if tokens[2] == nil {
			tokens[2] = usage["cacheReadTokens"]
		}
		if tokens[3] == nil {
			tokens[3] = usage["cacheWriteTokens"]
		}
	}
	return tokens, usage["inputTokensIncludeCache"]
}

func resources(e uas.Event, s scope) []step {
	if s.phase != "agent" {
		return nil
	}
	m := new(measurements)
	put := func(i int, v any) {
		if n, ok := numeric(v); ok {
			m.mask |= 1 << i
			m.value[i] = n
		}
	}
	label := "request"
	source := s.component + ":" + e.Type
	switch {
	case s.component == "agent" && e.Type == "tool.execution_complete":
		put(6, e.Data["durationMs"])
		label = "tool"
	case priority[source] != 0:
		tokens, inclusive := tokenValues(e)
		for i, v := range tokens {
			put(i, v)
		}
		put(4, e.Data["aic"])
		put(5, e.Data["durationMs"])
		m.inclusive = tuple(inclusive)
		if window, ok := numeric(e.Data["contextWindowTokens"]); ok && window > 0 && m.mask&1 != 0 && inclusive == true {
			put(7, m.value[0]/window)
		}
	default:
		return nil
	}
	if m.mask == 0 {
		return nil
	}
	return []step{{label: label, identity: source, values: m}}
}

func (p *projection) finishResources(totals map[string]float64, best int) {
	seq := p.steps["resources"]
	if len(seq) == 0 {
		return
	}
	// Prefer protected request receipts to overlapping agent accounting.
	var sum [len(units)]float64
	kept := seq[:0]
	for _, s := range seq {
		if s.label != "tool" && priority[s.identity] != best {
			continue
		}
		for i, n := range s.values.value {
			if s.values.mask&(1<<i) == 0 {
				continue
			}
			sum[i] += n
			s.values.cumulative[i] = sum[i]
			if units[i] != "contextFraction" {
				totals[units[i]] += n
			}
		}
		kept = append(kept, s)
	}
	for _, s := range kept {
		for i, n := range sum {
			if n > 0 {
				s.values.share[i] = s.values.value[i] / n
			}
		}
	}
	p.steps["resources"] = kept
}

func compatibleResources(a, b []step) bool {
	var l, r uint16
	for _, s := range a {
		l |= s.values.mask
	}
	for _, s := range b {
		r |= s.values.mask
	}
	return l&r != 0
}

func relative(a, b float64) float64 {
	if a == b {
		return 0
	}
	return math.Abs(a-b) / max(a, b)
}

func resourceCost(a, b step) float64 {
	l, r := a.values, b.values
	if a.label != b.label {
		return 1
	}
	sum, count := 0.0, 0
	for i := range units {
		bit := uint16(1 << i)
		if (l.mask|r.mask)&bit == 0 {
			continue
		}
		count++
		if l.mask&r.mask&bit == 0 || i == 0 && l.inclusive != r.inclusive {
			sum++
		} else if units[i] == "contextFraction" {
			sum += relative(l.value[i], r.value[i])
		} else {
			sum += (relative(l.value[i], r.value[i]) + relative(l.cumulative[i], r.cumulative[i]) + relative(l.share[i], r.share[i])) / 3
		}
	}
	return sum / float64(count)
}
