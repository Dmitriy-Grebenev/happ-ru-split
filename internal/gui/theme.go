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

// Palette: monochrome dark theme inspired by Happ (black/white/graphite).
var (
	colText      = color.NRGBA{R: 0xFA, G: 0xFA, B: 0xFB, A: 0xFF}
	colTextSoft  = color.NRGBA{R: 0xD4, G: 0xD4, B: 0xD8, A: 0xE6}
	colTextMuted = color.NRGBA{R: 0xA1, G: 0xA1, B: 0xAA, A: 0xCC}

	colWhite      = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	colInk        = color.NRGBA{R: 0x0A, G: 0x0A, B: 0x0C, A: 0xFF}
	colCardGlass  = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x14}
	colCardBorder = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x2E}
	colInfoGlass  = color.NRGBA{R: 0x0A, G: 0x0A, B: 0x0C, A: 0xB8}
	colInfoBorder = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x22}
	colDivider    = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x1A}
	colOffTrack   = color.NRGBA{R: 0x1C, G: 0x1C, B: 0x20, A: 0xFF}
	colOffKnob    = color.NRGBA{R: 0xF4, G: 0xF4, B: 0xF5, A: 0xFF}
	colOnTrackTop = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	colOnTrackBot = color.NRGBA{R: 0xC8, G: 0xC8, B: 0xCF, A: 0xFF}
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
