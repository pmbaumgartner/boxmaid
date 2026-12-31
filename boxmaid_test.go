package boxmaid

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shared corpus: testdata/cases/*.mmd, drawn in Unicode at width 100
// and in ASCII at width 80, must match testdata/golden exactly. The Rust
// crate checks the same files, so the two implementations can't drift.
//
//	go test -run Golden -update   rewrites the golden files

var update = flag.Bool("update", false, "rewrite the golden files")

// goldenText is what a golden file holds for one rendering.
func goldenText(src string, opt Options, layout Layout) string {
	p, err := RenderWithLayout(src, opt, layout)
	if err != nil {
		return "error: " + err.Error() + "\n"
	}
	return "kind: " + p.Kind + "\ntitle: " + p.Title + "\n\n" + p.String() + "\n"
}

func TestGolden(t *testing.T) {
	cases, _ := filepath.Glob("testdata/cases/*.mmd")
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		name := strings.TrimSuffix(filepath.Base(c), ".mmd")
		src, err := os.ReadFile(c)
		if err != nil {
			t.Fatal(err)
		}
		type variant struct {
			suffix string
			opt    Options
			layout Layout
		}
		variants := []variant{
			{".txt", Options{Width: 100}, LayoutStandard},
			{".ascii.txt", Options{Width: 80, ASCII: true}, LayoutStandard},
		}
		if name == "state-round-trip" || name == "flowchart-fan" {
			variants = append(variants,
				variant{".straight.txt", Options{Width: 80}, LayoutStraight},
				variant{".compact.txt", Options{Width: 80}, LayoutCompact})
		}
		for _, v := range variants {
			got := goldenText(string(src), v.opt, v.layout)
			path := filepath.Join("testdata/golden", name+v.suffix)
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Errorf("%s: no golden file (run go test -update)", path)
				continue
			}
			if got != string(want) {
				t.Errorf("%s differs from its golden file:\n--- got\n%s\n--- want\n%s", path, got, want)
			}
		}
	}
}

// ASCII mode is pure ASCII.
func TestASCIIGoldensArePureASCII(t *testing.T) {
	files, _ := filepath.Glob("testdata/golden/*.ascii.txt")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for i, r := range string(b) {
			if r > 127 {
				t.Errorf("%s: %q at byte %d", f, r, i)
				break
			}
		}
	}
}

// Exercise errors through the public boundary, including the concrete type
// used by clients with errors.As and the sentinel values used with errors.Is.
func TestPublicErrors(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   error
	}{{"", ErrEmpty}, {"flowchart LR\n\xff", ErrInvalidUTF8}} {
		if _, err := Render(tc.source, Options{}); !errors.Is(err, tc.want) {
			t.Fatalf("Render(%q): %v, want %v", tc.source, err, tc.want)
		}
	}
	_, err := Render("zenuml", Options{})
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) || unsupported.Kind != "zenuml" {
		t.Fatalf("unsupported error lost its public type: %v", err)
	}
}

func TestCellStylePrecedence(t *testing.T) {
	cell := Cell{Role: RoleNode, Color: "#123456", Bold: true}
	if got := NordTheme.CellStyle(cell); got != (Style{Color: "#123456", Bold: true}) {
		t.Fatalf("explicit colour and emphasis lost: %+v", got)
	}
	if got := DefaultTheme.CellStyle(cell); got.Color != "4" || !got.Bold {
		t.Fatalf("basic theme must ignore source true-colour but retain emphasis: %+v", got)
	}
}

func TestANSIRejectsInvalidPaletteNumbers(t *testing.T) {
	for _, color := range []string{"-1", "256", "999999", "not-a-colour"} {
		if got := sgr(Style{Color: color}, false); got != "" {
			t.Errorf("invalid palette entry %q produced %q", color, got)
		}
	}
}

func TestGitGraphBottomToTop(t *testing.T) {
	p, err := Render("gitGraph BT:\ncommit id: \"root\"\ncommit id: \"leaf\"", Options{})
	if err != nil {
		t.Fatal(err)
	}
	text := p.String()
	if root, leaf := strings.Index(text, "root"), strings.Index(text, "leaf"); root < 0 || leaf < 0 || leaf >= root {
		t.Fatalf("bottom-to-top commits must run from the last commit up to the first:\n%s", text)
	}
}

// Fuzz the public entry point; corpus paths stay alongside the shared goldens.
func FuzzFlowchartRender(f *testing.F) {
	for _, body := range []string{
		"A-->B-->C",
		"A{Ready?}-->|yes|B\nB-->A",
		"subgraph s[Group]\nA-->B\nend\nB-->s",
		"A[界👩‍💻]-->B[" + strings.Repeat("x", 40) + "]",
		"A-->",
		"A:::café --> B",
		"A[\u200b" + strings.Repeat("界", 30) + "]",
	} {
		f.Add(body)
	}
	f.Fuzz(func(t *testing.T, body string) {
		if len(body) > 256 {
			t.Skip()
		}
		pic, err := Render("flowchart LR\n"+body, Options{Width: 80})
		if err == nil && (pic.W < 0 || pic.H < 0 || len(pic.Cells) != pic.H) {
			t.Fatalf("invalid picture dimensions: %dx%d, %d rows", pic.W, pic.H, len(pic.Cells))
		}
	})
}

func TestLayoutPreference(t *testing.T) {
	const src = "---\ntitle: Save\n---\nstateDiagram-v2\nA --> B: Cancel\nB --> A: Continue editing"
	for _, layout := range []Layout{LayoutStraight, LayoutCompact} {
		p, err := RenderWithLayout(src, Options{Width: 60}, layout)
		if err != nil {
			t.Fatal(err)
		}
		text := p.String()
		if p.Title != "Save" || p.Kind != "state" || p.W > 60 || strings.ContainsAny(text, "┼┌┐└┘") ||
			!strings.Contains(text, "Cancel") || !strings.Contains(text, "Continue editing") || strings.Count(text, "▲") != 1 || strings.Count(text, "▼") != 1 {
			t.Errorf("layout %d lost a label or bent a return path:\n%s", layout, text)
		}
		for _, tc := range []struct {
			src string
			opt Options
		}{
			{src, Options{}}, {src, Options{Width: 60, ASCII: true}},
			{"flowchart LR\nA --> B\nB --> A", Options{Width: 60}},
			{"flowchart TD\nA --> B{Ready?}\nB --> A", Options{Width: 60}},
			{"stateDiagram-v2\nstate Outer {\nA --> B\nB --> A\n}", Options{Width: 60}},
		} {
			want, err := Render(tc.src, tc.opt)
			if err != nil {
				t.Fatal(err)
			}
			got, err := RenderWithLayout(tc.src, tc.opt, layout)
			if err != nil || got.String() != want.String() {
				t.Errorf("expected standard layout for %s, got %v (%v)", tc.src, got, err)
			}
		}
	}
}

func TestPreviewPreservesLabelsAndFitsEachAxis(t *testing.T) {
	opt := Options{Width: 79}
	src := "---\ntitle: Test\n---\nstateDiagram-v2\ndirection LR\nA --> B: Press --> to continue"
	settings := PreviewOptions{Layout: LayoutCompact, Alternate: true, MaxEdges: 1}
	preview, err := RenderPreview(src, opt, settings)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Edges != 1 || preview.Alternate == nil || preview.Alternate.Title != "Test" {
		t.Fatal("missing edge or alternate")
	}
	for _, p := range []*Picture{preview.Primary, preview.Alternate} {
		if !strings.Contains(p.String(), "Press --> to continue") {
			t.Fatal(p)
		}
	}
	if !strings.Contains(preview.Primary.String(), "►") || !strings.Contains(preview.Alternate.String(), "▼") {
		t.Fatal("wrong axes")
	}
	settings.Direction = DirectionVertical
	vertical, err := RenderPreview(src, opt, settings)
	if err != nil {
		t.Fatal(err)
	}
	if vertical.Alternate == nil || vertical.Primary.String() != preview.Alternate.String() || vertical.Alternate.String() != preview.Primary.String() {
		t.Fatal("changing preferred direction should exchange the two drawings")
	}
}

func TestPreviewRejectsPartialOrOversizedDrawings(t *testing.T) {
	opt := Options{Width: 79}
	settings := PreviewOptions{MaxEdges: 4}
	grouped, err := RenderPreview("flowchart TD\nA & B --> C & D", opt, settings)
	if err != nil || grouped.Edges != 4 {
		t.Fatalf("grouped link: %v, %v", grouped, err)
	}
	for _, src := range []string{
		"flowchart TD\nA & B --> C & D\nD --- E",
		"flowchart TD\nA --> B & C\nD -->|one| D\nD -->|two| D",
		"stateDiagram-v2\nA --> A: first<br/>second",
		"stateDiagram-v2\nA --> B\nB -->",
		"flowchart TD\nA --> B &",
		"flowchart TD\nA -->|what|",
		"pie\n\"OK\":1\nbad",
		"gitGraph\ncommit id: \"Edit\"",
	} {
		if _, err := RenderPreview(src, opt, settings); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
	settings.MaxCells = 8
	for _, layout := range []Layout{LayoutStraight, LayoutCompact, LayoutStandard} {
		settings.Layout = layout
		for _, src := range []string{"graph TD\nA --> B", "graph LR\nA --> B{Ready}", "sequenceDiagram\nA->>B: hi", "pie\n\"OK\":1"} {
			if _, err := RenderPreview(src, opt, settings); err == nil || !strings.Contains(err.Error(), "cell limit") {
				t.Errorf("%s: %v", src, err)
			}
		}
	}
}
