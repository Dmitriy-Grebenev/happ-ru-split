package gui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

// Palette: flat matte black, crisp white typography, hairline dividers.
// No gradients, no grey haze — strictly monochrome.
var (
	colBG         = color.NRGBA{R: 0x07, G: 0x07, B: 0x08, A: 0xFF}
	colText       = color.NRGBA{R: 0xF5, G: 0xF5, B: 0xF7, A: 0xFF}
	colTextSecond = color.NRGBA{R: 0x9A, G: 0x9A, B: 0xA2, A: 0xFF}
	colTextTert   = color.NRGBA{R: 0x67, G: 0x67, B: 0x6E, A: 0xFF}
	colLine       = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x14}
	colLineStrong = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x2C}
	colWhite      = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	colInk        = color.NRGBA{R: 0x08, G: 0x08, B: 0x0A, A: 0xFF}
	colOnTrack    = color.NRGBA{R: 0xF5, G: 0xF5, B: 0xF7, A: 0xFF}
	colOffTrack   = color.NRGBA{R: 0x11, G: 0x11, B: 0x13, A: 0xFF}
	colKnob       = color.NRGBA{R: 0xF5, G: 0xF5, B: 0xF7, A: 0xFF}
	colDotIdle    = color.NRGBA{R: 0x55, G: 0x55, B: 0x5B, A: 0xFF}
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

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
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

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type textOpts struct {
	size       unit.Sp
	weight     font.Weight
	color      color.NRGBA
	lines      int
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
	return lbl.Layout(gtx, sh, fnt, o.size, s, call)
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
