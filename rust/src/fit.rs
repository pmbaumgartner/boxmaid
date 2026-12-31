//! Select the graph orientation and wrapping. A source-backed preview
//! also checks whether the selected picture preserved the links.
use crate::graph::{Graph, Head, LineStyle, ROOT};
use crate::layout::Level;
use crate::{Direction, Error, Layout, Picture, Preview, RenderOptions, Role};

pub(crate) const WRAPS: [i64; 3] = [28, 20, 14];

fn layout_graph(g: &Graph, dir: &str, wrap: i64, opt: &RenderOptions) -> Result<Picture, Error> {
    let mut root = Level::new(g, ROOT, dir, false, wrap, opt.ascii);
    root.process();
    let mut cv = opt.canvas(root.w + 2, root.h + 2)?;
    root.draw(&mut cv, 0, 0);
    Ok(cv.picture())
}

/// Fit each axis at most once. A failed preference can still fall back to
/// the other axis. Preserve the narrowest attempt when neither fits.
pub(crate) fn fit_graph(mut g: Graph, opt: &RenderOptions, kind: &str) -> Result<Preview, Error> {
    let settings = opt.preview.unwrap_or_default();
    let directional = !matches!(kind, "architecture" | "c4");
    let check_links = matches!(kind, "flowchart" | "state");
    let edges = g.edges.len();
    if settings.max_edges > 0 && edges > settings.max_edges {
        return Err(Error::Parse("graph exceeds edge limit".into()));
    }
    let expected = if opt.preview.is_some() && check_links { Some(Links::from_graph(&g)?) } else { None };
    let dir = match (directional, settings.direction) {
        (true, Direction::Vertical) => "TB",
        (true, Direction::Horizontal) => "LR",
        _ => &g.dir,
    }
    .to_owned();
    let alt = if matches!(dir.as_str(), "LR" | "RL") { "TB" } else { "LR" };
    let mut best: Option<Picture> = None;
    let mut primary = None;
    let mut alternate = None;
    for axis in [dir.as_str(), alt] {
        let mut fit = if axis == "TB" && opt.layout != Layout::Standard { crate::layout::aligned::fit(&mut g, opt) } else { None };
        if fit.is_none() {
            for wrap in WRAPS {
                let Ok(p) = layout_graph(&g, axis, wrap, opt) else { continue };
                if opt.width == 0 || p.w <= opt.width {
                    fit = Some(p);
                    break;
                }
                if primary.is_none() && best.as_ref().is_none_or(|b| p.w < b.w) {
                    best = Some(p);
                }
            }
        }
        if let Some(p) = fit {
            if primary.is_some() {
                if expected.as_ref().is_none_or(|links| links.matches(&p)) {
                    alternate = Some(p);
                }
                break;
            }
            primary = Some(p);
            if !directional || !settings.alternate {
                break;
            }
        }
    }
    let primary = primary.or(best).ok_or_else(|| Error::Parse("drawing exceeds cell limit".into()))?;
    if expected.as_ref().is_some_and(|links| !links.matches(&primary)) {
        return Err(Error::Parse("drawing omits a transition or label".into()));
    }
    Ok(Preview { primary, alternate, edges })
}

// Count endpoints on nodes (links to a composite frame have no head)
// and the non-space label text that must survive wrapping and painting.
struct Links {
    heads: usize,
    letters: usize,
}

impl Links {
    fn from_graph(g: &Graph) -> Result<Self, Error> {
        let mut links = Self { heads: 0, letters: 0 };
        let mut loops = std::collections::HashSet::new();
        for e in &g.edges {
            if e.style == LineStyle::Invisible {
                continue;
            }
            if e.from == e.to && (!loops.insert(&e.from) || e.label.len() > 1 || e.head != Head::Arrow || e.tail != Head::None) {
                return Err(Error::Parse("unsupported self-loop".into()));
            }
            links.heads += usize::from(e.head != Head::None && g.nodes.contains_key(&e.to));
            links.heads += usize::from(e.tail != Head::None && g.nodes.contains_key(&e.from));
            links.letters += e.label.iter().map(|s| Self::letters(s)).sum::<usize>();
        }
        Ok(links)
    }

    fn letters(s: &str) -> usize {
        s.chars().filter(|c| !c.is_whitespace()).count()
    }

    fn matches(&self, p: &Picture) -> bool {
        let (mut heads, mut letters) = (0, 0);
        for cell in p.cells.iter().flatten() {
            match cell.role {
                Role::Arrow if !cell.s.trim().is_empty() => heads += 1,
                Role::EdgeLabel => letters += Self::letters(&cell.s),
                _ => (),
            }
        }
        heads >= self.heads && letters == self.letters
    }
}
