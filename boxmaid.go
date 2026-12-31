// Package boxmaid renders a documented subset of Mermaid as terminal text.
// It provides Unicode/ASCII drawings, best-effort width fitting, semantic
// cell styling, Markdown transformation, and browser fallback links.
//
//	pic, err := boxmaid.Render(src, boxmaid.Options{Width: 80})
//	if err != nil {
//		return err
//	}
//	fmt.Println(pic)
//	fmt.Println(pic.ANSI(boxmaid.NordTheme))
//
// Parsing, layout, and drawing live in an internal package. Public types and
// styling remain here at github.com/rickthegreatest/boxmaid. The core has no
// third-party dependencies.
package boxmaid

import (
	"fmt"
	"strings"

	"github.com/rickthegreatest/boxmaid/internal/renderer"
)

// Options shape the drawing.
type Options struct {
	// Width is the room available, in columns. Render wraps labels and tries
	// alternate directions to fit. Zero means unlimited. If nothing fits,
	// it returns the narrowest attempt; compare Picture.W with Width.
	Width int
	// ASCII draws with plain ASCII characters only.
	ASCII bool
}

// Layout selects arrow placement for small, flat flowcharts and state diagrams.
type Layout uint8

const (
	// LayoutStandard uses the same layout as Render.
	LayoutStandard Layout = Layout(renderer.LayoutStandard)
	// LayoutStraight gives labels and their arrows a common column where space allows.
	LayoutStraight Layout = Layout(renderer.LayoutStraight)
	// LayoutCompact limits box growth, allowing some extra turns.
	LayoutCompact Layout = Layout(renderer.LayoutCompact)
)

// Role says what a cell is part of, for colouring.
type Role uint8

const (
	RoleNone         Role = iota
	RoleTitle             // the diagram's title
	RoleNode              // a node's border
	RoleNodeText          // the text inside a node
	RoleDecision          // a decision (rhombus) node's border
	RoleStart             // start and end markers, fork bars
	RoleEdge              // a connecting line
	RoleArrow             // an arrowhead
	RoleEdgeLabel         // text on a line
	RoleCluster           // a subgraph's, namespace's or boundary's frame
	RoleClusterTitle      // its title
	RoleNote              // a note's border and text
	RoleActor             // a sequence participant's box
	RoleLifeline          // a sequence participant's lifeline
	RoleBlock             // a sequence loop/alt/opt frame
	RoleBlockTitle        // its label
	RoleBar               // a bar or point of a chart
	RoleMuted             // secondary text (descriptions, values, axes)
	RoleAccent            // highlighted text (active tasks, critical paths)
	RoleWarn              // warnings (critical tasks, low scores)
	RoleGood              // good things (done tasks, high scores)
)

// Cell is one character cell of a Picture. A wide character occupies its
// cell and the next, whose S is empty.
type Cell struct {
	S     string
	Role  Role
	Color string // "#rrggbb" from classDef/style, or ""
	Bold  bool
	wide  bool
}

// Picture is a drawn diagram. Title is metadata, outside the cell grid.
type Picture struct {
	Kind  string
	Title string
	W, H  int
	Cells [][]Cell
}

// UnsupportedError is returned for kinds of diagram that aren't drawn.
type UnsupportedError struct{ Kind string }

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("%s diagrams can't be drawn in a terminal", e.Kind)
}

// ErrEmpty is returned for a diagram with nothing in it.
var ErrEmpty = renderer.ErrEmpty

// ErrInvalidUTF8 is returned for malformed source encoding.
var ErrInvalidUTF8 = renderer.ErrInvalidUTF8

// Direction is the preferred axis for a graph preview.
type Direction uint8

const (
	DirectionAuto       Direction = iota // Follow the diagram's direction.
	DirectionVertical                    // Prefer top to bottom.
	DirectionHorizontal                  // Prefer left to right.
)

// PreviewOptions configure a preview that can fall back to showing its source.
// Zero limits are unlimited.
type PreviewOptions struct {
	Layout    Layout
	Direction Direction
	Alternate bool // Include the other axis if both orientations fit.
	MaxEdges  int  // Graph edges after expanding grouped links.
	MaxCells  int  // Cells per canvas including margins.
}

// Preview carries the best fit and an optional other orientation.
type Preview struct {
	Primary   *Picture
	Alternate *Picture
	Edges     int // Number of expanded graph edges, zero for non-graph kinds.
}

// RenderPreview parses once and fits both orientations on request. It
// rejects budget violations, incomplete flow and state links, lost heads
// or edge labels, skipped pie slices and git graphs with omitted IDs.
// This is not a syntax validator. Check Primary.W for overflow.
func RenderPreview(src string, opt Options, settings PreviewOptions) (*Preview, error) {
	p, err := renderer.Render(src, renderer.Options{Width: opt.Width, ASCII: opt.ASCII, Layout: renderer.Layout(settings.Layout),
		Preview: true, Direction: renderer.Direction(settings.Direction), Alternate: settings.Alternate, MaxCells: settings.MaxCells, MaxEdges: settings.MaxEdges})
	if err != nil {
		return nil, renderError(err)
	}
	result := &Preview{Primary: picture(p), Edges: p.Edges}
	if p.Alternate != nil {
		result.Alternate = picture(p.Alternate)
	}
	return result, nil
}

// Render parses and draws source. Fitting is best-effort: if no attempt
// fits, the narrowest drawing is returned. Unknown statements within a
// supported diagram may be skipped; success is not syntax validation.
func Render(src string, opt Options) (*Picture, error) {
	return RenderWithLayout(src, opt, LayoutStandard)
}

// RenderWithLayout selects a layout for top-to-bottom flowcharts and state diagrams.
// Straight and Compact need a positive width and Unicode output. Large graphs,
// nested groups, special shapes and other diagram kinds use the standard layout.
// Fitting is best-effort. Check Picture.W against the requested width.
func RenderWithLayout(src string, opt Options, layout Layout) (*Picture, error) {
	p, err := renderer.Render(src, renderer.Options{Width: opt.Width, ASCII: opt.ASCII, Layout: renderer.Layout(layout)})
	if err != nil {
		return nil, renderError(err)
	}
	return picture(p), nil
}

func renderError(err error) error {
	switch err {
	case renderer.ErrEmpty:
		return ErrEmpty
	case renderer.ErrInvalidUTF8:
		return ErrInvalidUTF8
	}
	if unsupported, ok := err.(*renderer.UnsupportedError); ok {
		return &UnsupportedError{Kind: unsupported.Kind}
	}
	return err
}

// picture adapts the internal result to the original public named types.
// Cells share one backing allocation and are read directly from the selected
// canvas, avoiding an intermediate exported grid for each fitting attempt.
func picture(p *renderer.Picture) *Picture {
	out := &Picture{Kind: p.Kind, Title: p.Title, W: p.W, H: p.H}
	if p.W == 0 || p.H == 0 {
		return out
	}
	out.Cells = make([][]Cell, p.H)
	cells := make([]Cell, p.W*p.H)
	for y := range out.Cells {
		out.Cells[y] = cells[y*p.W : (y+1)*p.W : (y+1)*p.W]
		for x := range out.Cells[y] {
			c := p.CellAt(x, y)
			out.Cells[y][x] = Cell{S: c.S, Role: Role(c.Role), Color: c.Color, Bold: c.Bold, wide: c.IsContinuation()}
		}
	}
	return out
}

// String returns plain text without trailing spaces. It excludes Title.
func (p *Picture) String() string { return strings.Join(p.Lines(), "\n") }

// Lines returns the picture as plain text lines, excluding Title.
func (p *Picture) Lines() []string {
	return renderer.PlainLines(p.Cells, func(c Cell) (string, bool) { return c.S, c.wide })
}

// Kinds lists accepted diagram headers in sorted order.
func Kinds() []string { return renderer.Kinds() }

// Supported recognizes a diagram header without validating its statements.
func Supported(src string) bool { return renderer.Supported(src) }

// Kind returns the diagram header, or an empty string for empty source.
func Kind(src string) string { return renderer.Kind(src) }

// Clean removes front matter, directives, and whole-line Mermaid comments.
// The second result is the title found in front matter.
func Clean(src string) (body, title string) { return renderer.Clean(src) }

// ReplaceMermaid replaces renderable fenced Mermaid blocks with fenced text.
// Other code blocks and diagrams that cannot render are preserved.
func ReplaceMermaid(md string, opt Options) string {
	return renderer.ReplaceMermaid(md, renderer.Options{Width: opt.Width, ASCII: opt.ASCII})
}

// LiveURL constructs a mermaid.live URL containing source in its fragment.
// It does not contact a service or open a browser.
func LiveURL(src string) string { return renderer.LiveURL(src) }

// RuneWidth measures a character as zero, one, or two terminal cells.
func RuneWidth(r rune) int { return renderer.RuneWidth(r) }

// StringWidth measures text using Boxmaid's grapheme and cell-width model.
func StringWidth(s string) int { return renderer.StringWidth(s) }
