//! boxmaid draws [Mermaid](https://mermaid.js.org) diagrams for the
//! terminal: boxes, lines and charts from Unicode box drawing (or plain
//! ASCII), with layered layout and best-effort width fitting.
//!
//! ```
//! let pic = boxmaid::render("flowchart LR\n  A --> B", &boxmaid::Options::default()).unwrap();
//! println!("{pic}");                                   // plain text
//! println!("{}", pic.ansi(&boxmaid::Theme::default())); // coloured
//! ```
//!
//! [`render`] returns a [`Picture`]: a grid of cells, each with a [`Role`]
//! (node border, edge, label…) so a TUI can colour it with its own theme.
//! With the `ratatui` feature, a picture is also a ratatui widget.
//!
//! The Go module `github.com/rickthegreatest/boxmaid` produces the same output for
//! the same input: both are checked against one shared set of golden files.

#![forbid(unsafe_code)]
#![warn(missing_docs)]

mod ansi;
mod asciitext;
mod block;
mod c4;
mod canvas;
mod charts;
mod class;
mod dates;
mod draw;
mod entities;
mod er;
mod fit;
mod flowchart;
mod flows;
mod gantt;
mod gitgraph;
mod graph;
mod journey;
mod kanban;
mod layout;
mod live;
mod markdown;
mod mindmap;
mod pie;
mod re;
mod requirement;
mod sequence;
mod state;
mod text;
mod timeline;
#[cfg(feature = "ratatui")]
mod widget;
mod width;

use std::collections::BTreeMap;
use std::fmt;
use std::sync::LazyLock;

pub use ansi::{Style, Theme};
pub use live::live_url;
pub use markdown::replace_mermaid;
#[cfg(feature = "ratatui")]
pub use widget::Diagram;
pub use width::{rune_width, string_width};

/// What shapes the drawing.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Options {
    /// The room available, in columns. Rendering picks the layout that
    /// fits: it wraps labels tighter and turns a wide left-to-right
    /// flowchart top to bottom. 0 means unlimited. If nothing fits, rendering
    /// returns the narrowest attempt; compare [`Picture::w`] with this width.
    pub width: usize,
    /// Draw with plain ASCII characters only.
    pub ascii: bool,
}

/// What a cell is part of, for colouring.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash, PartialOrd, Ord)]
#[allow(missing_docs)]
pub enum Role {
    #[default]
    None,
    /// The diagram's title.
    Title,
    /// A node's border.
    Node,
    /// The text inside a node.
    NodeText,
    /// A decision (rhombus) node's border.
    Decision,
    /// Start and end markers, fork bars.
    Start,
    /// A connecting line.
    Edge,
    /// An arrowhead.
    Arrow,
    /// Text on a line.
    EdgeLabel,
    /// A subgraph's, namespace's or boundary's frame.
    Cluster,
    /// Its title.
    ClusterTitle,
    /// A note's border and text.
    Note,
    /// A sequence participant's box.
    Actor,
    /// A sequence participant's lifeline.
    Lifeline,
    /// A sequence loop/alt/opt frame.
    Block,
    /// Its label.
    BlockTitle,
    /// A bar or point of a chart.
    Bar,
    /// Secondary text (descriptions, values, axes).
    Muted,
    /// Highlighted text (active tasks, critical paths).
    Accent,
    /// Warnings (critical tasks, low scores).
    Warn,
    /// Good things (done tasks, high scores).
    Good,
}

/// One character cell of a [`Picture`]. A wide character occupies its cell
/// and the next, whose `s` is empty.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Cell {
    /// The character drawn here ("" for the right half of a wide one).
    pub s: String,
    /// What the cell is part of.
    pub role: Role,
    /// "#rrggbb" from the diagram's own styling (classDef, style), or "".
    pub color: String,
    /// Whether the text is bold.
    pub bold: bool,
    pub(crate) wide: bool,
}

impl Cell {
    /// Whether this is the right half of a wide character.
    pub fn is_continuation(&self) -> bool {
        self.wide
    }
}

/// A drawn diagram.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Picture {
    /// flowchart, sequence, class, state, er, gantt, …
    pub kind: String,
    /// The title from the source, if any.
    pub title: String,
    /// Width in cells.
    pub w: usize,
    /// Height in cells.
    pub h: usize,
    /// The cells, row by row.
    pub cells: Vec<Vec<Cell>>,
}

impl Picture {
    /// The picture as plain text lines, without trailing spaces.
    pub fn lines(&self) -> Vec<String> {
        self.cells
            .iter()
            .map(|row| {
                let s: String = row.iter().filter(|c| !c.wide).map(|c| c.s.as_str()).collect();
                s.trim_end_matches(' ').to_string()
            })
            .collect()
    }
}

impl fmt::Display for Picture {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.lines().join("\n"))
    }
}

/// Why a diagram couldn't be drawn.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Error {
    /// The diagram is empty.
    Empty,
    /// This kind of diagram can't be drawn in a terminal.
    Unsupported(String),
    /// The source couldn't be read as this kind of diagram.
    Parse(String),
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Empty => f.write_str("the diagram is empty"),
            Error::Unsupported(k) => write!(f, "{k} diagrams can't be drawn in a terminal"),
            Error::Parse(m) => f.write_str(m),
        }
    }
}

impl std::error::Error for Error {}

/// What a renderer gives back: the picture and a title found in the source.
pub(crate) type Drawn = Result<(Picture, String), Error>;

/// Preferred direction for a graph preview. Width fitting may turn the graph.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Direction {
    /// Start in the direction declared by the diagram.
    #[default]
    Auto,
    /// Prefer top to bottom.
    Vertical,
    /// Prefer left to right.
    Horizontal,
}

/// Extra settings for a preview that can fall back to showing its source.
#[derive(Clone, Copy, Debug, Default)]
pub struct PreviewOptions {
    /// Placement policy for small flowcharts and state diagrams.
    pub layout: Layout,
    /// Preferred direction for flowcharts, states, class, ER and requirement diagrams.
    pub direction: Direction,
    /// Include the other axis when both orientations fit.
    pub alternate: bool,
    /// Maximum parsed graph edges, including grouped links. Zero means unlimited.
    pub max_edges: usize,
    /// Maximum cells per canvas, including margins. Zero means unlimited.
    pub max_cells: usize,
}

/// The selected drawing and, when requested and available, another orientation.
#[derive(Debug)]
pub struct Preview {
    /// Best fit, which may be wider than requested.
    pub primary: Picture,
    /// Other orientation if it fits.
    pub alternate: Option<Picture>,
    /// Number of edges after expanding graph syntax. Zero for non-graph kinds.
    pub edges: usize,
}

pub(crate) struct RenderOptions {
    width: usize,
    ascii: bool,
    layout: Layout,
    preview: Option<PreviewOptions>,
}

type Parsed = Result<(graph::Graph, String), Error>;

#[derive(Clone, Copy)]
enum Renderer {
    Graph(fn(&str, &str, &RenderOptions) -> Parsed),
    Chart(fn(&str, &str, &RenderOptions) -> Drawn),
}

static KINDS: LazyLock<BTreeMap<&'static str, (&'static str, Renderer)>> = LazyLock::new(|| {
    let mut m: BTreeMap<&'static str, (&'static str, Renderer)> = BTreeMap::new();
    let mut reg = |name: &'static str, r: Renderer, headers: &[&'static str]| {
        for h in headers {
            m.insert(h, (name, r));
        }
    };
    reg("flowchart", Renderer::Graph(flowchart::parse), &["flowchart", "graph", "flowchart-elk"]);
    reg("state", Renderer::Graph(state::parse), &["stateDiagram", "stateDiagram-v2"]);
    reg("c4", Renderer::Graph(c4::parse), &["C4Context", "C4Container", "C4Component", "C4Dynamic", "C4Deployment"]);
    reg("sequence", Renderer::Chart(sequence::render), &["sequenceDiagram"]);
    reg("class", Renderer::Graph(class::parse), &["classDiagram", "classDiagram-v2"]);
    reg("er", Renderer::Graph(er::parse), &["erDiagram"]);
    reg("gantt", Renderer::Chart(gantt::render), &["gantt"]);
    reg("journey", Renderer::Chart(journey::render), &["journey"]);
    reg("timeline", Renderer::Chart(timeline::render), &["timeline"]);
    reg("mindmap", Renderer::Chart(mindmap::render), &["mindmap"]);
    reg("gitgraph", Renderer::Chart(gitgraph::render), &["gitGraph"]);
    reg("quadrant", Renderer::Chart(charts::render_quadrant), &["quadrantChart"]);
    reg("xychart", Renderer::Chart(charts::render_xychart), &["xychart-beta", "xychart"]);
    reg("kanban", Renderer::Chart(kanban::render_kanban), &["kanban"]);
    reg("packet", Renderer::Chart(kanban::render_packet), &["packet-beta", "packet"]);
    reg("sankey", Renderer::Chart(flows::render_sankey), &["sankey-beta", "sankey"]);
    reg("radar", Renderer::Chart(flows::render_radar), &["radar-beta", "radar"]);
    reg("treemap", Renderer::Chart(flows::render_treemap), &["treemap-beta", "treemap"]);
    reg("requirement", Renderer::Graph(requirement::parse_requirement), &["requirementDiagram"]);
    reg("architecture", Renderer::Graph(requirement::parse_architecture), &["architecture-beta", "architecture"]);
    reg("block", Renderer::Chart(block::render), &["block-beta", "block"]);
    reg("pie", Renderer::Chart(pie::render), &["pie"]);
    m
});

/// Layout for small, flat flowcharts and state diagrams.
#[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
pub enum Layout {
    /// Use the same layout as [`render`].
    #[default]
    Standard,
    /// Give labels and their arrows a common column where space allows.
    Straight,
    /// Limit box growth, allowing some extra turns.
    Compact,
}

/// Parses and draws a diagram.
pub fn render(src: &str, opt: &Options) -> Result<Picture, Error> {
    render_with_layout(src, opt, Layout::Standard)
}

/// Renders with a layout preference for top-to-bottom flowcharts and state diagrams.
///
/// Straight and Compact need a positive width and Unicode output. Large graphs,
/// nested groups, special shapes and other diagram kinds use the standard layout.
/// Fitting is best-effort. Check [`Picture::w`] against the requested width.
pub fn render_with_layout(src: &str, opt: &Options, layout: Layout) -> Result<Picture, Error> {
    Ok(render_inner(src, opt, layout, None)?.primary)
}

/// Parse once and fit a source-backed preview. Rejects budget violations,
/// incomplete flow and state links, lost arrowheads or edge labels, skipped
/// pie slices and git graphs with omitted IDs. This is not a syntax validator.
pub fn render_preview(src: &str, opt: &Options, preview: &PreviewOptions) -> Result<Preview, Error> {
    render_inner(src, opt, preview.layout, Some(*preview))
}

fn render_inner(src: &str, opt: &Options, layout: Layout, preview: Option<PreviewOptions>) -> Result<Preview, Error> {
    let (body, title) = clean(src);
    let (header, rest) = detect(&body);
    if header.is_empty() {
        return Err(Error::Empty);
    }
    let Some(&(name, draw)) = KINDS.get(header.as_str()) else {
        return Err(Error::Unsupported(header));
    };
    let aligned = matches!(name, "flowchart" | "state");
    let opt = RenderOptions { width: opt.width, ascii: opt.ascii, layout: if aligned { layout } else { Layout::Standard }, preview };
    let (mut result, t) = match draw {
        Renderer::Graph(parse) => {
            let (g, t) = parse(&body, &rest, &opt)?;
            (fit::fit_graph(g, &opt, name)?, t)
        }
        Renderer::Chart(render) => {
            if preview.is_some() && name == "gitgraph" {
                return Err(Error::Parse("git graph omits commit IDs".into()));
            }
            let (primary, t) = render(&body, &rest, &opt)?;
            (Preview { primary, alternate: None, edges: 0 }, t)
        }
    };
    let title = if title.is_empty() { t } else { title };
    for p in std::iter::once(&mut result.primary).chain(&mut result.alternate) {
        p.kind = name.to_string();
        p.title.clone_from(&title);
    }
    Ok(result)
}

/// The diagram headers boxmaid draws ("flowchart", "sequenceDiagram", …),
/// sorted.
pub fn kinds() -> Vec<&'static str> {
    KINDS.keys().copied().collect()
}

/// Whether src is a kind of diagram boxmaid draws.
pub fn supported(src: &str) -> bool {
    KINDS.contains_key(kind(src).as_str())
}

/// The diagram's header as its source names it ("flowchart",
/// "sequenceDiagram", "gantt"…), or "" for an empty one.
pub fn kind(src: &str) -> String {
    let (body, _) = clean(src);
    detect(&body).0
}

re::lazy_re!(FRONTMATTER, r"(?s)\A\s*---\s*\n(.*?)\n\s*---\s*\n");
re::lazy_re!(DIRECTIVE, r"(?s)%%\{.*?\}%%");
re::lazy_re!(FM_TITLE, r"(?m)^\s*title\s*:\s*(.+?)\s*$");

/// Drops front matter, %%{init}%% directives and %% comments, and returns
/// the front matter's title if it has one.
pub fn clean(src: &str) -> (String, String) {
    let mut s = src.replace("\r\n", "\n").replace('\t', "    ");
    let mut title = String::new();
    if let Some(c) = FRONTMATTER.captures(&s) {
        if let Some(t) = FM_TITLE.captures(&c[1]) {
            title = t[1].trim_matches(|c| c == '"' || c == '\'').to_string();
        }
        let end = c.get(0).unwrap().end();
        s = s[end..].to_string();
    }
    let s = DIRECTIVE.replace_all(&s, "");
    let lines: Vec<&str> = s.split('\n').filter(|l| !l.trim().starts_with("%%")).collect();
    (lines.join("\n"), title)
}

/// The diagram's header (its first word) and the text after the header
/// line.
pub(crate) fn detect(body: &str) -> (String, String) {
    let lines: Vec<&str> = body.split('\n').collect();
    for (i, l) in lines.iter().enumerate() {
        let t = l.trim();
        if t.is_empty() {
            continue;
        }
        let first = t.split_whitespace().next().unwrap_or("");
        let k = first.strip_suffix(';').unwrap_or(first);
        let k = k.strip_suffix(':').unwrap_or(k);
        return (k.to_string(), lines[i + 1..].join("\n"));
    }
    (String::new(), String::new())
}
