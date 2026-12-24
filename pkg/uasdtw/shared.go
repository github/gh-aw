package uasdtw

import "github.com/github/gh-aw/pkg/dtw"

// Attribute only unambiguous same-source relationships. A second observation
// for one anchor makes that group ambiguous; never zip by time or ordinal.
func attribute(primary, secondary []step) map[int]int {
	anchors := make(map[link]int)
	for i, s := range primary {
		for _, k := range s.links {
			if _, ok := anchors[k]; ok {
				anchors[k] = -1
			} else {
				anchors[k] = i
			}
		}
	}
	byAnchor := make(map[int]int)
	for i, s := range secondary {
		match := -1
		for _, k := range s.links {
			if j, ok := anchors[k]; ok && j >= 0 {
				if match >= 0 && match != j {
					match = -1
					break
				}
				match = j
			}
		}
		if match < 0 {
			continue
		}
		if _, ok := byAnchor[match]; ok {
			byAnchor[match] = -1
		} else {
			byAnchor[match] = i
		}
	}
	return byAnchor
}

func unpaired(seq []step, used []bool) []int {
	var indices []int
	for i, s := range seq {
		if !used[i] {
			indices = append(indices, s.index)
		}
	}
	return indices
}

func (c *Channel) shared(a, b, left, right []step, path []dtw.Pair, cost dtw.CostFunc[step]) {
	usedLeft, usedRight := make([]bool, len(a)), make([]bool, len(b))
	if len(a) == 0 || len(b) == 0 || len(path) == 0 {
		c.UnattributedLeft, c.UnattributedRight = unpaired(a, usedLeft), unpaired(b, usedRight)
		if observed(c.Status) && len(a)+len(b) > 0 {
			c.Status = Incompatible
		}
		return
	}
	l, r := attribute(left, a), attribute(right, b)
	sum := 0.0
	for _, p := range path {
		i, ok1 := l[p.Left]
		j, ok2 := r[p.Right]
		if !ok1 || !ok2 || i < 0 || j < 0 {
			if (ok1 || ok2) && c.Status == Available {
				c.Status = Partial
			}
			continue
		}
		usedLeft[i], usedRight[j] = true, true
		value := cost(a[i], b[j])
		sum += value
		c.explain(a[i], b[j], value)
	}
	c.UnattributedLeft, c.UnattributedRight = unpaired(a, usedLeft), unpaired(b, usedRight)
	if len(c.Path) == 0 {
		c.Status = Incompatible
		return
	}
	if len(c.UnattributedLeft)+len(c.UnattributedRight) > 0 {
		c.Status = Partial
	}
	c.PathLength = len(c.Path)
	c.RawCost = &sum
	c.Normalization = "shared-mean-v1"
	distance := sum / float64(c.PathLength)
	c.Distance = &distance
}
