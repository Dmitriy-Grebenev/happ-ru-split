package gui

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

// Palette: deep indigo/violet background with turquoise and violet accents.
var (
	colText      = color.NRGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF}
	colTextSoft  = color.NRGBA{R: 0xE6, G: 0xEC, B: 0xF5, A: 0xDE}
	colTextMuted = color.NRGBA{R: 0xD5, G: 0xDB, B: 0xE8, A: 0xA8}

	colTeal       = color.NRGBA{R: 0x2D, G: 0xD4, B: 0xBF, A: 0xFF}
	colTealSoft   = color.NRGBA{R: 0x5E, G: 0xEA, B: 0xD4, A: 0xFF}
	colViolet     = color.NRGBA{R: 0x8B, G: 0x5C, B: 0xF6, A: 0xFF}
	colVioletSoft = color.NRGBA{R: 0xA7, G: 0x8B, B: 0xFA, A: 0xFF}
	colPink       = color.NRGBA{R: 0xE8, G: 0x79, B: 0xF9, A: 0xFF}
	colRose       = color.NRGBA{R: 0xFB, G: 0x71, B: 0x85, A: 0xFF}
	colCardGlass  = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x16}
	colCardBorder = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x3A}
	colInfoGlass  = color.NRGBA{R: 0x0B, G: 0x07, B: 0x22, A: 0x6E}
	colInfoBorder = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x24}
	colDivider    = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x1E}
	colOffTrack   = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x26}
	colOffKnob    = color.NRGBA{R: 0xEC, G: 0xEF, B: 0xF8, A: 0xFF}
)

func withAlpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}

func mixColor(a, b color.NRGBA, t float32) color.NRGBA {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	lerp := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*t + 0.5) }
	return color.NRGBA{R: lerp(a.R, b.R), G: lerp(a.G, b.G), B: lerp(a.B, b.B), A: lerp(a.A, b.A)}
}

func smoothstep(t float32) float32 {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return t * t * (3 - 2*t)
}

func fillRRect(gtx layout.Context, r image.Rectangle, radius int, c color.NRGBA) {
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return
	}
	paint.FillShape(gtx.Ops, c, clip.UniformRRect(r, radius).Op(gtx.Ops))
}

func strokeRRect(gtx layout.Context, r image.Rectangle, radius, width int, c color.NRGBA) {
	if r.Dx() <= 0 || r.Dy() <= 0 || width <= 0 {
		return
	}
	h := width / 2
	rr := clip.UniformRRect(image.Rect(r.Min.X+h, r.Min.Y+h, r.Max.X-h, r.Max.Y-h), maxInt(radius-h, 0))
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: rr.Path(gtx.Ops), Width: float32(width)}.Op())
}

func fillCircle(gtx layout.Context, center image.Point, radius int, c color.NRGBA) {
	fillRRect(gtx, image.Rect(center.X-radius, center.Y-radius, center.X+radius, center.Y+radius), radius, c)
}

// fillGradientRRect fills a rounded rectangle with a linear gradient from c1
// (left/top) to c2 (right/bottom depending on horizontal).
func fillGradientRRect(gtx layout.Context, r image.Rectangle, radius int, c1, c2 color.NRGBA, horizontal bool) {
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return
	}
	defer clip.UniformRRect(r, radius).Push(gtx.Ops).Pop()
	var p1, p2 f32.Point
	if horizontal {
		mid := float32(r.Min.Y+r.Max.Y) / 2
		p1 = f32.Pt(float32(r.Min.X), mid)
		p2 = f32.Pt(float32(r.Max.X), mid)
	} else {
		p1 = f32.Pt(float32(r.Min.X), float32(r.Min.Y))
		p2 = f32.Pt(float32(r.Max.X), float32(r.Max.Y))
	}
	paint.LinearGradientOp{Stop1: p1, Color1: c1, Stop2: p2, Color2: c2}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

type textOpts struct {
	size       unit.Sp
	weight     font.Weight
	color      color.NRGBA
	lines      int
	fullWidth  bool
	align      text.Alignment
	lineHeight float32
}

func drawText(gtx layout.Context, sh *text.Shaper, s string, o textOpts) layout.Dimensions {
	if o.size == 0 {
		o.size = unit.Sp(14)
	}
	if o.weight == 0 {
		o.weight = wRegular
	}
	if o.color.A == 0 {
		o.color = colText
	}
	if o.lines == 0 {
		o.lines = 1
	}
	if o.align == 0 {
		o.align = text.Start
	}
	if o.fullWidth {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: o.color}.Add(gtx.Ops)
	call := m.Stop()

	lbl := widget.Label{
		Alignment:       o.align,
		MaxLines:        o.lines,
		Truncator:       "…",
		WrapPolicy:      text.WrapWords,
		LineHeightScale: o.lineHeight,
	}
	fnt := font.Font{Typeface: "Manrope", Weight: o.weight}
	d := lbl.Layout(gtx, sh, fnt, o.size, s, call)
	if o.fullWidth {
		d.Size.X = gtx.Constraints.Max.X
	}
	return d
}

// vSpace returns a rigid vertical spacer.
func vSpace(h unit.Dp) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(0, gtx.Dp(h))}
	})
}

// hSpace returns a rigid horizontal spacer.
func hSpace(w unit.Dp) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Dp(w), 0)}
	})
}

// fullWidthWidget forces the widget to occupy the full available width.
func fullWidthWidget(gtx layout.Context, w layout.Widget) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	d := w(gtx)
	d.Size.X = gtx.Constraints.Max.X
	return d
}

// bgThenContent records content, draws the background sized to the content,
// then replays the content on top. This gives "auto-sized card" behaviour.
func bgThenContent(gtx layout.Context, content layout.Widget, bg func(gtx layout.Context, r image.Rectangle)) layout.Dimensions {
	m := op.Record(gtx.Ops)
	dims := content(gtx)
	call := m.Stop()
	if bg != nil {
		bg(gtx, image.Rectangle{Max: dims.Size})
	}
	call.Add(gtx.Ops)
	return dims
}

// clamp01 clamps a float to [0,1].
func clamp01(v float32) float32 {
	return float32(math.Max(0, math.Min(1, float64(v))))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
