package renderer

import (
	"errors"
	"strings"
	"unicode"
)

var graphWraps = [...]int{28, 20, 14}

var errEdges = errors.New("graph exceeds edge limit")

// Fit each axis at most once and keep the narrowest attempt when neither fits.
func fitGraph(g *graph, opt Options) (*Picture, error) {
	if opt.MaxEdges > 0 && len(g.edges) > opt.MaxEdges {
		return nil, errEdges
	}
	var expected links
	if opt.checkLinks {
		var err error
		expected, err = graphLinks(g)
		if err != nil {
			return nil, err
		}
	}
	dir := g.dir
	switch opt.Direction {
	case DirectionVertical:
		dir = "TB"
	case DirectionHorizontal:
		dir = "LR"
	}
	alt := "LR"
	if dir == "LR" || dir == "RL" {
		alt = "TB"
	}
	var primary, best *Picture
	for _, axis := range []string{dir, alt} {
		var fit *Picture
		if axis == "TB" && (opt.Layout == LayoutStraight || opt.Layout == LayoutCompact) {
			fit = fitAligned(g, opt)
		}
		if fit == nil {
			for _, wrap := range graphWraps {
				p := layoutGraph(g, axis, wrap, opt)
				if p == nil {
					continue
				}
				if opt.Width <= 0 || p.W <= opt.Width {
					fit = p
					break
				}
				if primary == nil && (best == nil || p.W < best.W) {
					best = p
				}
			}
		}
		if fit != nil {
			if primary != nil {
				if !opt.checkLinks || expected.matches(fit) {
					primary.Alternate = fit
				}
				break
			}
			primary = fit
			if !opt.Alternate {
				break
			}
		}
	}
	if primary == nil {
		primary = best
	}
	if primary == nil {
		return nil, errCells
	}
	if opt.checkLinks && !expected.matches(primary) {
		return nil, errors.New("drawing omits a transition or label")
	}
	primary.Edges = len(g.edges)
	return primary, nil
}

// Count endpoints on nodes (links to a frame need no head) and the
// non-space label text that must survive wrapping and painting.
type links struct{ heads, letters int }

func letters(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

func graphLinks(g *graph) (links, error) {
	var result links
	loops := map[string]bool{}
	for _, e := range g.edges {
		if e.style == lineInvisible {
			continue
		}
		if e.from == e.to {
			if loops[e.from] || len(e.label) > 1 || e.head != headArrow || e.tail != headNone {
				return links{}, errors.New("unsupported self-loop")
			}
			loops[e.from] = true
		}
		if e.head != headNone && g.nodes[e.to] != nil {
			result.heads++
		}
		if e.tail != headNone && g.nodes[e.from] != nil {
			result.heads++
		}
		for _, line := range e.label {
			result.letters += letters(line)
		}
	}
	return result, nil
}

func (want links) matches(p *Picture) bool {
	var got links
	for y := 0; y < p.H; y++ {
		for x := 0; x < p.W; x++ {
			cell := p.CellAt(x, y)
			switch cell.Role {
			case RoleArrow:
				if strings.TrimSpace(cell.S) != "" {
					got.heads++
				}
			case RoleEdgeLabel:
				got.letters += letters(cell.S)
			}
		}
	}
	return got.heads >= want.heads && got.letters == want.letters
}
