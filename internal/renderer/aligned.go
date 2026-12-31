package renderer

import (
	"slices"
	"sort"
)

// Layout selects a placement policy for small, flat graphs.
type Layout uint8

const (
	LayoutStandard Layout = iota
	LayoutStraight
	LayoutCompact
)

// fitAligned returns nil to let fitGraph use its normal fitting sequence.
func fitAligned(g *graph, opt Options) *Picture {
	if opt.Width <= 0 || opt.ASCII || len(g.root.children) != 0 || len(g.edges) == 0 || len(g.edges) > 16 || len(g.nodes) > 20 {
		return nil
	}
	for _, n := range g.nodes {
		switch n.shape {
		case shapeRound, shapeRect, shapeStart, shapeEnd:
		default:
			return nil
		}
	}
	for _, e := range g.edges {
		if e.head != headArrow || e.tail != headNone || e.style != lineSolid || e.minlen != 1 || g.nodes[e.from] == nil || g.nodes[e.to] == nil {
			return nil
		}
	}
	policies := []placement{straight}
	if opt.Layout == LayoutCompact {
		policies = []placement{narrow, natural, straight}
	}
	var best *Picture
	var bestScore [4]int
	// Keep node order and edge metadata intact. Only the local graph copy
	// refers to a different slice of edges during a placement attempt.
	trial := *g
	trial.edges = make([]*edge, len(g.edges))
	for _, order := range edgeOrders(g) {
		moved := 0
		for i, id := range order {
			trial.edges[i] = g.edges[id]
			if id != i {
				moved++
			}
		}
		for _, wrap := range graphWraps {
			root := &level{g: &trial, cl: g.root, dir: "TB", wrap: wrap}
			root.prepare(true)
			if len(root.items) > 45 || len(root.segs) > 60 {
				break
			}
			// Share ranks and chains across policies. Only placement
			// mutates the items. Shared stems need just one attempt.
			share := false
			widest := 0
			items := make([]item, len(root.items))
			for i, it := range root.items {
				items[i] = *it
				widest = max(widest, it.boxW)
				if opt.Layout == LayoutCompact && len(it.downs) > 4 && !slices.ContainsFunc(it.downs, func(s *seg) bool { return s.le.rev }) {
					share = true
				}
			}
			attempts := policies
			if share {
				attempts = policies[:1]
			}
			var seen [][]int
			fits := false
			for _, policy := range attempts {
				for i, it := range root.items {
					*it = items[i]
				}
				if share || !root.tryColumns(opt.Width, policy) {
					root.assignPorts()
					root.place()
				}
				if len(attempts) > 1 {
					positions := root.placementKey()
					if slices.ContainsFunc(seen, func(v []int) bool { return slices.Equal(v, positions) }) {
						continue
					}
					seen = append(seen, positions)
				}
				p, score := alignedCandidate(root, opt, widest, moved)
				if p == nil {
					continue
				}
				if best == nil || slices.Compare(score[:], bestScore[:]) < 0 {
					best, bestScore = p, score
				}
				fits = true
			}
			if fits {
				break
			}
		}
	}
	return best
}

// The same box positions and port offsets produce the same routes.
func (l *level) placementKey() []int {
	var positions []int
	for _, it := range l.items {
		positions = append(positions, it.pos, it.w)
		for _, side := range [][]*seg{it.ups, it.downs} {
			for _, s := range side {
				off, ok := it.ports[s]
				if !ok {
					off = -1
				}
				positions = append(positions, off)
			}
		}
	}
	return positions
}

// Start with declaration order and try swapping siblings and opposite
// directions of a round trip. Never enumerate all permutations.
func edgeOrders(g *graph) [][]int {
	const maxOrders = 24
	ids := make([]int, len(g.edges))
	for i := range ids {
		ids[i] = i
	}
	out := [][]int{ids}
	swap := func(order []int, i, j int) {
		next := slices.Clone(order)
		next[i], next[j] = next[j], next[i]
		for _, seen := range out {
			if slices.Equal(next, seen) {
				return
			}
		}
		out = append(out, next)
	}
	for i, x := range g.edges {
		if x.from == x.to || g.nodes[x.to].shape == shapeEnd {
			continue
		}
		for j := i + 1; j < len(ids); j++ {
			y := g.edges[j]
			if y.from == y.to || g.nodes[y.to].shape == shapeEnd {
				continue
			}
			if x.from == y.from || x.from == y.to && x.to == y.from {
				swap(ids, i, j)
				if len(out) == maxOrders {
					return out
				}
			}
		}
	}
	// Moving a branch may leave its return on the far side of another branch.
	for _, order := range out[1:] {
		for i, id := range order {
			x := g.edges[id]
			if x.from == x.to {
				continue
			}
			for j := i + 1; j < len(order); j++ {
				y := g.edges[order[j]]
				if x.from == y.to && x.to == y.from {
					swap(order, i, j)
					if len(out) == maxOrders {
						return out
					}
				}
			}
		}
	}
	return out
}

type placement uint8

const (
	straight placement = iota // Allow boxes to grow to the available width.
	narrow                    // Limit growth and align the least crowded connections first.
	natural                   // Give boxes a little more room and align in rank order.
)

func alignedCandidate(root *level, opt Options, widest, moved int) (*Picture, [4]int) {
	maxBox := 0
	for _, it := range root.items {
		maxBox = max(maxBox, it.boxW)
	}
	if opt.Layout == LayoutCompact && maxBox > max(32, widest+5) {
		return nil, [4]int{}
	}
	root.route(true)
	root.finishSize()
	if root.W > opt.Width {
		return nil, [4]int{}
	}
	cv := opt.canvas(root.W+2, root.H+2)
	if cv == nil {
		return nil, [4]int{}
	}
	root.draw(cv, 0, 0)
	p := cv.picture()
	if p.W > opt.Width {
		return nil, [4]int{}
	}
	score, heads := alignmentScore(p, opt.Layout, maxBox, moved)
	if heads != len(root.g.edges) {
		return nil, [4]int{}
	}
	return p, score
}

// Lower wins, in order of crossings, layout cost, height and remaining ties.
func alignmentScore(p *Picture, layout Layout, maxBox, moved int) ([4]int, int) {
	var crossings, bends, heads, border, run int
	for y := 0; y < p.H; y++ {
		for x := 0; x < p.W; x++ {
			c := p.CellAt(x, y)
			switch c.Role {
			case RoleEdge:
				switch c.S {
				case "┼":
					crossings++
				case "┌", "┐", "└", "┘":
					bends++
				case "─":
					run++
				}
			case RoleArrow:
				switch c.S {
				case "▲", "▼", "►", "◄":
					heads++
				}
			case RoleNode:
				if c.S == "─" {
					border++
				}
			}
		}
	}
	cost := bends
	if layout == LayoutCompact {
		cost = 10*bends + 4*p.H + 3*maxBox + border/3 + run + p.W + 6*moved
	}
	return [4]int{crossings, cost, p.H, border + p.W + 10*moved}, heads
}

// A bound from a to b means b must be at least that far to the right
// of a. A reverse bound sets a maximum. Maintain transitive bounds so
// each attempted alignment can be checked without solving from scratch.
type columns [][]int

const far = 1_000_000

func newColumns(n int) columns {
	m := make(columns, n)
	data := make([]int, n*n)
	for i := range data {
		data[i] = -far
	}
	for i := range m {
		m[i] = data[i*n : (i+1)*n]
		m[i][i] = 0
	}
	return m
}

func (m columns) bound(a, b, gap int) bool {
	if m[a][b] >= gap {
		return true
	}
	if m[b][a] > -gap {
		return false
	}
	for _, row := range m {
		if row[a] == -far || row[b] >= row[a]+gap {
			continue
		}
		d := row[a] + gap
		for j, v := range m[b] {
			if v != -far {
				row[j] = max(row[j], v+d)
			}
		}
	}
	return true
}

// Fix the difference at the closest feasible value to gap.
func (m columns) pin(a, b, gap int) {
	d := max(m[a][b], min(gap, -m[b][a]))
	m.bound(a, b, d)
	m.bound(b, a, -d)
}

func (m columns) mid(i int) int { return (m[0][i] - m[i][0]) / 2 }

// Opposite arrows need half of each label, a three-column gap and two
// columns at each box edge.
func roundTripWidth(it *item) int {
	width := it.boxW
	for _, side := range [][]*seg{it.ups, it.downs} {
		if len(side) != 2 {
			continue
		}
		a, b := side[0].le, side[1].le
		if a.rev != b.rev && a.a == b.a && a.b == b.b && len(a.chain) == 3 {
			width = max(width, (a.chain[1].osize+1)/2+b.chain[1].osize/2+7)
		}
	}
	return width
}

func (l *level) tryColumns(limit int, policy placement) bool {
	limit = min(limit, far) // Keep width arithmetic inside the finite range.
	growth := limit
	switch policy {
	case narrow:
		growth = 10
	case natural:
		growth = 12
	}
	// Variables 0 and 1 are the two ends of the canvas. Each item has a
	// left and right boundary and each segment has two attachment points.
	left := make(map[*item]int, len(l.items))
	for i, it := range l.items {
		left[it] = 2 + 2*i
	}
	right := func(it *item) int { return left[it] + 1 }
	n := 2 + 2*len(l.items)
	anchors := make(map[*seg][2]int, len(l.segs))
	for _, s := range l.segs {
		var ends [2]int
		for end, it := range []*item{s.a, s.b} {
			if it.kind == kNode && it.boxW == 1 {
				ends[end] = left[it]
			} else {
				ends[end] = n
				n++
			}
		}
		anchors[s] = ends
	}
	m := newColumns(n)
	if !m.bound(1, 0, 1-limit) {
		return false
	}
	type sidePorts struct {
		it   *item
		taps []int
	}
	var sides []sidePorts
	for r := l.lo; r <= l.hi; r++ {
		rank := l.ranks[r]
		for i := 1; i < len(rank); i++ {
			a, b := rank[i-1], rank[i]
			space := max(2, l.sep(a, b))
			if len(l.edges) > 4 && (a.kind == kLabel || b.kind == kLabel) {
				space = 3
			}
			if !m.bound(right(a), left[b], space+1) {
				return false
			}
		}
		for _, it := range rank {
			node := it.kind == kNode && it.boxW > 1
			extra := 0
			if node {
				extra = growth + roundTripWidth(it) - it.boxW
			}
			if !m.bound(0, left[it], 0) || !m.bound(right(it), 1, 0) ||
				!m.bound(left[it], right(it), it.osize-1) || !m.bound(right(it), left[it], 1-it.osize-extra) {
				return false
			}
			for end, side := range [][]*seg{it.downs, it.ups} {
				if len(side) == 0 {
					continue
				}
				order := slices.Clone(side)
				sort.SliceStable(order, func(i, j int) bool { return other(order[i], it).order < other(order[j], it).order })
				taps := make([]int, len(order))
				for i, s := range order {
					taps[i] = anchors[s][end]
				}
				if !node {
					for _, c := range taps {
						m.pin(left[it], c, it.osize/2)
					}
					continue
				}
				tail := it.osize - it.boxW
				if !m.bound(left[it], taps[0], 2) || !m.bound(taps[len(taps)-1], right(it), tail+2) {
					return false
				}
				for i := 1; i < len(taps); i++ {
					if !m.bound(taps[i-1], taps[i], 3) {
						return false
					}
				}
				sides = append(sides, sidePorts{it, taps})
			}
		}
	}
	order := slices.Clone(l.segs)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		an, bn := a.a.kind == kNode || a.b.kind == kNode, b.a.kind == kNode || b.b.kind == kNode
		if an != bn {
			return !an
		}
		return policy != natural && max(len(a.a.downs), len(a.b.ups)) < max(len(b.a.downs), len(b.b.ups))
	})
	// Align the feasible runs before shortening the remaining turns.
	for _, s := range order {
		a, b := anchors[s][0], anchors[s][1]
		if m[a][b] <= 0 && m[b][a] <= 0 {
			m.pin(a, b, 0)
		}
	}
	for _, it := range l.items {
		m.pin(left[it], right(it), 0)
	}
	for _, s := range order {
		m.pin(anchors[s][0], anchors[s][1], 0)
	}
	for _, side := range sides {
		it, taps := side.it, side.taps
		w := m[left[it]][right(it)] + 1 - (it.osize - it.boxW)
		span := m[taps[0]][taps[len(taps)-1]]
		if len(taps) == 1 {
			w++
		}
		m.pin(left[it], taps[0], (w-1-span)/2)
	}
	m.pin(0, 1, 0)
	for _, it := range l.items {
		if it.kind == kNode && len(it.ups) == 1 && len(it.downs) == 1 {
			m.pin(anchors[it.ups[0]][1], anchors[it.downs[0]][0], 0)
		}
	}
	// Only change the level once a complete placement is available.
	for _, it := range l.items {
		it.pos = m.mid(left[it])
		w := m.mid(right(it)) - it.pos + 1
		if it.kind == kNode {
			it.boxW += w - it.osize
			it.osize, it.w = w, w
			it.ports = map[*seg]int{}
			for end, side := range [][]*seg{it.downs, it.ups} {
				for _, s := range side {
					it.ports[s] = m.mid(anchors[s][end]) - it.pos
				}
			}
		}
	}
	return true
}
