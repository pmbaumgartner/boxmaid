# boxmaid

**Render Mermaid as terminal text in Rust.** Unicode box drawing or ASCII, semantic cell styling, width-aware layout, and an optional Ratatui widget. No browser or JavaScript runtime required.

## How do I render a diagram?

```rust
let pic = boxmaid::render("flowchart LR\n  A --> B", &boxmaid::Options { width: 80, ascii: false })?;
println!("{pic}");
println!("{}", pic.ansi(&boxmaid::Theme::nord()));
```

`Picture` contains dimensions, title metadata, and a grid of `Cell`s. Each cell has a semantic `Role`, optional source colour, and emphasis. `Theme::cell_style` resolves those properties for custom adapters.

For small, top-to-bottom flowcharts and state diagrams, try `render_with_layout` with a positive width and Unicode output. `Layout::Straight` can widen boxes to reduce bends. `Layout::Compact` limits that growth. `Layout::Standard` gives the same drawing as `render`. Other diagram types use the standard layout.

```rust
let opt = boxmaid::Options { width: 80, ascii: false };
let pic = boxmaid::render_with_layout("stateDiagram-v2\nA --> B: Pause\nB --> A: Resume", &opt, boxmaid::Layout::Straight)?;
```

## How do I preview both directions?

`render_preview` parses the diagram once. Check `preview.primary.w` against the available width. Offer rotation when `preview.alternate` contains a different picture.

```rust
let opt = boxmaid::Options { width: 80, ascii: false };
let preview = boxmaid::render_preview(src, &opt, &boxmaid::PreviewOptions {
    direction: boxmaid::Direction::Vertical,
    layout: boxmaid::Layout::Straight,
    alternate: true,
    max_edges: 64,
    max_cells: 256 * 1024,
})?;
```

An error lets a reader show the source when a link is incomplete, a label would be lost or the drawing exceeds a limit. The edge limit counts expanded graph links. The cell limit applies to each canvas including its margins. Both limits default to zero for unrestricted rendering. Previews still support a subset of Mermaid.

## How do I use it in Ratatui?

Enable the `ratatui` feature and render `&Picture` as a widget, or use `Diagram::new(&pic).theme(...).scroll(x, y)`. Repeat rendering when the column budget changes. See the [viewer example](https://github.com/rickthegreatest/boxmaid/blob/main/rust/examples/ratatui_viewer.rs).

## Can I use a CLI or transform Markdown?

Install the Rust CLI with `cargo install boxmaid --locked`. Use `boxmaid -w 80 -color never -require-fit diagram.mmd` for predictable output. `replace_mermaid` transforms fenced Mermaid blocks into text; `live_url` constructs a browser fallback URL without making a network request.

## What are the compatibility limits?

Boxmaid supports 22 diagram families with selective syntax coverage. Unknown statements within supported diagrams are generally skipped. Some charts become terminal-friendly bars/lists. Fitting is best-effort: compare `pic.w` with the requested width, or use CLI `-require-fit`.

The crate requires Rust 1.88+ and depends on `regex`; Ratatui is optional. The [Go implementation](https://github.com/rickthegreatest/boxmaid) is checked against the same shared text fixtures.

## Where are the full docs?

[README](https://github.com/rickthegreatest/boxmaid#readme) · [Syntax coverage](https://github.com/rickthegreatest/boxmaid/blob/main/docs/syntax.md) · [Agent guide](https://github.com/rickthegreatest/boxmaid/blob/main/docs/agents.md) · [Architecture](https://github.com/rickthegreatest/boxmaid/blob/main/docs/architecture.md)

## What is the license?

MIT.
