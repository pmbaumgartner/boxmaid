//! Optional alignment for small, flat graphs. Work on parsed edges
//! so changing their order cannot detach labels or change the source.
use super::{Graph, Item, Kind, Level, Shape};
use crate::fit::WRAPS;
use crate::graph::{Head, LineStyle, ROOT};
use crate::{Layout, Picture, RenderOptions, Role};

const MAX_ORDERS: usize = 24;

pub(crate) fn fit(g: &mut Graph, opt: &RenderOptions) -> Option<Picture> {
    let layout = opt.layout;
    // Only move attachment points on plain boxes. Keep composite states,
    // decorative shapes, complex links and large graphs on the standard path.
    if opt.width == 0
        || opt.ascii
        || g.cl.len() != 1
        || g.edges.is_empty()
        || g.edges.len() > 16
        || g.nodes.len() > 20
        || !g.nodes.values().all(|n| matches!(n.shape, Shape::Round | Shape::Rect | Shape::Start | Shape::End))
        || !g.edges.iter().all(|e| e.head == Head::Arrow && e.tail == Head::None && e.style == LineStyle::Solid && e.minlen == 1)
        || g.edges.iter().any(|e| !g.nodes.contains_key(&e.from) || !g.nodes.contains_key(&e.to))
    {
        return None;
    }
    let policies: &[Policy] = match layout {
        Layout::Compact => &[Policy::Narrow, Policy::Natural, Policy::Straight],
        _ => &[Policy::Straight],
    };
    let mut best: Option<(Picture, Score)> = None;
    let original = g.edges.clone();
    for order in orders(g) {
        for (edge, &id) in g.edges.iter_mut().zip(&order) {
            edge.clone_from(&original[id]);
        }
        let moved = order.iter().enumerate().filter(|(i, id)| *i != **id).count();
        for wrap in WRAPS {
            let mut root = Level::new(g, ROOT, "TB", false, wrap, false);
            root.prepare(true);
            if root.items.len() > 45 || root.segs.len() > 60 {
                break;
            }
            let widest = root.items.iter().map(|it| it.box_w).max().unwrap_or(0);
            let share =
                layout == Layout::Compact && root.items.iter().any(|it| it.downs.len() > 4 && it.downs.iter().all(|&s| !root.edges[root.segs[s].le].rev));
            // Policies share ranks and chains. Reset only the dimensions
            // changed by placement. Shared stems need just one attempt.
            let policies = if share { &policies[..1] } else { policies };
            let sizes: Vec<_> = root.items.iter().map(|it| (it.w, it.osize, it.box_w)).collect();
            let mut seen = Vec::new();
            let mut fits = false;
            for &policy in policies {
                for (it, &size) in root.items.iter_mut().zip(&sizes) {
                    (it.w, it.osize, it.box_w) = size;
                    it.ports.clear();
                    it.pos = 0;
                }
                if share || root.try_columns(opt.width, policy).is_none() {
                    root.assign_ports();
                    root.place();
                }
                if policies.len() > 1 {
                    let positions = root.placement_key();
                    if seen.contains(&positions) {
                        continue;
                    }
                    seen.push(positions);
                }
                let Some((p, score)) = candidate(&mut root, opt, widest, moved) else { continue };
                if best.as_ref().is_none_or(|(_, s)| score < *s) {
                    best = Some((p, score));
                }
                fits = true;
            }
            if fits {
                break;
            }
        }
    }
    g.edges = original;
    best.map(|(p, _)| p)
}

/// Preserve the original order as the first candidate. Try swapping siblings
/// and opposite directions of a round trip, never an unbounded permutation.
fn orders(g: &Graph) -> Vec<Vec<usize>> {
    let ids: Vec<_> = (0..g.edges.len()).collect();
    let mut out = vec![ids.clone()];
    for (i, x) in g.edges.iter().enumerate() {
        if x.from == x.to || g.nodes[&x.to].shape == Shape::End {
            continue;
        }
        for (j, y) in g.edges.iter().enumerate().skip(i + 1) {
            if y.from == y.to || g.nodes[&y.to].shape == Shape::End {
                continue;
            }
            if !(x.from == y.from || x.from == y.to && x.to == y.from) {
                continue;
            }
            let mut order = ids.clone();
            order.swap(i, j);
            out.push(order);
            if out.len() == MAX_ORDERS {
                return out;
            }
        }
    }
    // Moving a branch can leave its return on the far side of another
    // branch. Also consider switching the two directions in that order.
    for idx in 1..out.len() {
        for i in 0..g.edges.len() {
            let x = &g.edges[out[idx][i]];
            if x.from == x.to {
                continue;
            }
            for j in i + 1..g.edges.len() {
                let y = &g.edges[out[idx][j]];
                if x.from != y.to || x.to != y.from {
                    continue;
                }
                let mut next = out[idx].clone();
                next.swap(i, j);
                if !out.contains(&next) {
                    out.push(next);
                    if out.len() == MAX_ORDERS {
                        return out;
                    }
                }
            }
        }
    }
    out
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Policy {
    // Let the available width set the limit.
    Straight,
    // Limit growth and align the least crowded connections first.
    Narrow,
    // Give boxes a little more room and align connections in rank order.
    Natural,
}

// Lower wins, in order of crossings, layout cost, height and remaining ties.
type Score = (usize, usize, usize, usize);

fn candidate(root: &mut Level<'_>, opt: &RenderOptions, widest: i64, moved: usize) -> Option<(Picture, Score)> {
    let layout = opt.layout;
    let width = opt.width;
    let max_box = root.items.iter().map(|it| it.box_w).max().unwrap_or(0);
    if layout == Layout::Compact && max_box > 32.max(widest + 5) {
        return None;
    }
    root.route(true);
    root.finish_size();
    if root.w as usize > width {
        return None;
    }
    let mut cv = opt.canvas(root.w + 2, root.h + 2).ok()?;
    root.draw(&mut cv, 0, 0);
    let p = cv.picture();
    if p.w > width {
        return None;
    }
    let score = score(&p, root.g.edges.len(), layout, max_box as usize, moved)?;
    Some((p, score))
}

fn score(p: &Picture, arrows: usize, layout: Layout, max_box: usize, moved: usize) -> Option<Score> {
    let (mut crossings, mut bends, mut heads, mut border, mut run) = (0, 0, 0, 0, 0);
    for cell in p.cells.iter().flatten() {
        match (cell.role, cell.s.as_str()) {
            (Role::Edge, "┼") => crossings += 1,
            (Role::Edge, "┌" | "┐" | "└" | "┘") => bends += 1,
            (Role::Arrow, "▲" | "▼" | "►" | "◄") => heads += 1,
            (Role::Node, "─") => border += 1,
            (Role::Edge, "─") => run += 1,
            _ => (),
        }
    }
    if heads != arrows {
        return None;
    }
    // Straight favors uninterrupted runs. Compact also charges for
    // height and oversized boxes when choosing between valid drawings.
    let cost = match layout {
        Layout::Compact => 10 * bends + 4 * p.h + 3 * max_box + border / 3 + run + p.w + 6 * moved,
        _ => bends,
    };
    Some((crossings, cost, p.h, border + p.w + 10 * moved))
}

const FAR: i64 = 1_000_000;

// A lower bound for each column difference. If a -> b has value k,
// b must be at least k columns to the right of a. A reverse bound sets
// a maximum. Keep the transitive bounds so alignment attempts are cheap.
struct Columns(Vec<Vec<i64>>);
impl Columns {
    fn new(n: usize) -> Self {
        let mut v = vec![vec![-FAR; n]; n];
        for (i, row) in v.iter_mut().enumerate() {
            row[i] = 0;
        }
        Self(v)
    }
    fn bound(&mut self, a: usize, b: usize, gap: i64) -> Option<()> {
        if self.0[a][b] >= gap {
            return Some(());
        }
        if self.0[b][a] > -gap {
            return None;
        }
        let row = self.0[b].clone();
        for r in self.0.iter_mut() {
            if r[a] == -FAR || r[b] >= r[a] + gap {
                continue;
            }
            let d = r[a] + gap;
            for (x, &v) in r.iter_mut().zip(&row) {
                if v != -FAR {
                    *x = (*x).max(v + d);
                }
            }
        }
        Some(())
    }
    // Fix the difference at the closest feasible value to gap.
    fn pin(&mut self, a: usize, b: usize, gap: i64) -> Option<()> {
        let d = gap.clamp(self.0[a][b], -self.0[b][a]);
        self.bound(a, b, d)?;
        self.bound(b, a, -d)
    }
    fn mid(&self, i: usize) -> i64 {
        (self.0[0][i] - self.0[i][0]) / 2
    }
}

impl Level<'_> {
    // The same box positions and port offsets produce the same routes.
    fn placement_key(&self) -> Vec<i64> {
        let mut positions = Vec::with_capacity(2 * (self.items.len() + self.segs.len()));
        for it in &self.items {
            positions.extend([it.pos, it.w]);
            for s in it.ups.iter().chain(&it.downs) {
                positions.push(it.ports.get(s).copied().unwrap_or(-1));
            }
        }
        positions
    }

    // Opposite arrows joining the same two boxes need space for half of
    // each label, a three-column gap and two columns at each box edge.
    fn round_trip_width(&self, it: &Item<'_>) -> i64 {
        let mut width = it.box_w;
        for side in [&it.ups, &it.downs] {
            let &[a, b] = side.as_slice() else { continue };
            let a = &self.edges[self.segs[a].le];
            let b = &self.edges[self.segs[b].le];
            if a.rev != b.rev && a.a == b.a && a.b == b.b && a.chain.len() == 3 {
                let x = self.items[a.chain[1]].osize;
                let y = self.items[b.chain[1]].osize;
                width = width.max((x + 1) / 2 + y / 2 + 7);
            }
        }
        width
    }

    fn try_columns(&mut self, limit: usize, policy: Policy) -> Option<()> {
        // Keep even usize::MAX inside the solver's finite range.
        let cols = limit.min(FAR as usize) as i64;
        let growth = match policy {
            Policy::Straight => cols,
            Policy::Narrow => 10,
            Policy::Natural => 12,
        };
        // Column 0 is the canvas origin, 1 is its last occupied column.
        let left = |i: usize| 2 + 2 * i;
        let right = |i: usize| left(i) + 1;
        let mut n = left(self.items.len());
        let mut anchors = vec![[0; 2]; self.segs.len()];
        for (s, seg) in self.segs.iter().enumerate() {
            for (end, i) in [seg.a, seg.b].into_iter().enumerate() {
                let it = &self.items[i];
                anchors[s][end] = if it.kind == Kind::Node && it.box_w == 1 {
                    left(i)
                } else {
                    n += 1;
                    n - 1
                };
            }
        }
        let mut m = Columns::new(n);
        m.bound(1, 0, 1 - cols)?;
        let mut sides = vec![];
        for r in self.lo..=self.hi {
            let rank = self.rank_items(r);
            for pair in rank.windows(2) {
                let (a, b) = (pair[0], pair[1]);
                let space =
                    if self.edges.len() > 4 && (self.items[a].kind == Kind::Label || self.items[b].kind == Kind::Label) { 3 } else { self.sep(a, b).max(2) };
                m.bound(right(a), left(b), space + 1)?;
            }
            for &i in rank {
                let it = &self.items[i];
                let node = it.kind == Kind::Node && it.box_w > 1;
                let extra = if node { growth + self.round_trip_width(it) - it.box_w } else { 0 };
                m.bound(0, left(i), 0)?;
                m.bound(right(i), 1, 0)?;
                m.bound(left(i), right(i), it.osize - 1)?;
                m.bound(right(i), left(i), 1 - it.osize - extra)?;
                for (end, side) in [&it.downs, &it.ups].into_iter().enumerate() {
                    if side.is_empty() {
                        continue;
                    }
                    let mut order = side.clone();
                    order.sort_by_key(|&s| self.items[self.other(s, i)].order);
                    let taps: Vec<_> = order.iter().map(|&s| anchors[s][end]).collect();
                    if !node {
                        for &c in &taps {
                            m.pin(left(i), c, it.osize / 2)?;
                        }
                        continue;
                    }
                    let tail = it.osize - it.box_w;
                    m.bound(left(i), taps[0], 2)?;
                    m.bound(*taps.last()?, right(i), tail + 2)?;
                    for pair in taps.windows(2) {
                        m.bound(pair[0], pair[1], 3)?;
                    }
                    sides.push((i, taps));
                }
            }
        }
        let mut order: Vec<usize> = (0..self.segs.len()).collect();
        order.sort_by_key(|&s| {
            let e = &self.segs[s];
            let (a, b) = (&self.items[e.a], &self.items[e.b]);
            let tier = if a.kind != Kind::Node && b.kind != Kind::Node { 0 } else { 1 };
            (tier, if policy == Policy::Natural { 0 } else { a.downs.len().max(b.ups.len()) })
        });
        // First align what can be straight. Only then shorten any remaining turns.
        for &s in &order {
            let [a, b] = anchors[s];
            if m.0[a][b] <= 0 && m.0[b][a] <= 0 {
                m.pin(a, b, 0)?;
            }
        }
        for i in 0..self.items.len() {
            m.pin(left(i), right(i), 0)?;
        }
        for &s in &order {
            let [a, b] = anchors[s];
            m.pin(a, b, 0)?;
        }
        // Centre runs of attachment points rather than packing them into a corner.
        for (i, taps) in &sides {
            let it = &self.items[*i];
            let w = m.0[left(*i)][right(*i)] + 1 - (it.osize - it.box_w);
            let span = m.0[taps[0]][*taps.last()?];
            m.pin(left(*i), taps[0], (w - 1 - span + i64::from(taps.len() == 1)) / 2)?;
        }
        m.pin(0, 1, 0)?;
        // Keep the near and far ends of a one-in/one-out node in the same column.
        for it in &self.items {
            if it.kind == Kind::Node && it.ups.len() == 1 && it.downs.len() == 1 {
                m.pin(anchors[it.ups[0]][1], anchors[it.downs[0]][0], 0)?;
            }
        }
        for (i, it) in self.items.iter_mut().enumerate() {
            it.pos = m.mid(left(i));
            let w = m.mid(right(i)) - it.pos + 1;
            if it.kind == Kind::Node {
                it.box_w += w - it.osize;
                it.osize = w;
                it.w = w;
                for (end, side) in [&it.downs, &it.ups].into_iter().enumerate() {
                    for &s in side {
                        it.ports.insert(s, m.mid(anchors[s][end]) - it.pos);
                    }
                }
            }
        }
        Some(())
    }
}
