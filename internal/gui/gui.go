// Package gui implements the desktop window for happ-ru-split using Gio
// (pure Go, no GTK/Qt runtime dependencies beyond X11/Wayland/EGL libraries
// already present on a desktop Linux system).
package gui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os/exec"
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	gtext "gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"example.com/happ-ru-split/internal/control"
)

const (
	winW = 480
	winH = 700
)

type actionMsg struct {
	kind string // "toggle" | "update"
	err  error
}

// App holds the GUI state. Fields are touched only on the window goroutine
// (except channels and immutable pointers).
type App struct {
	version string
	shaper  *gtext.Shaper
	lang    string

	bgOp paint.ImageOp
	bgW  int
	bgH  int

	window *app.Window

	toggle    widget.Clickable
	updateBtn widget.Clickable
	langBtn   widget.Clickable

	status control.Status

	busy     bool
	listBusy bool
	errMsg   string
	notice   string

	knob  float32
	hover float32
	pulse float32
	last  time.Time

	primed      bool
	prevEnabled bool
	prevRules   bool

	statusCh  chan control.Status
	actionCh  chan actionMsg
	refreshCh chan struct{}
}

// Run opens the GUI window and blocks until it is closed.
func Run(version string) error {
	shaper, err := newShaper()
	if err != nil {
		return err
	}
	bg := makeBackground(640, 960)
	a := &App{
		version:   version,
		shaper:    shaper,
		lang:      detectLang(),
		bgOp:      paint.NewImageOp(bg),
		bgW:       bg.Bounds().Dx(),
		bgH:       bg.Bounds().Dy(),
		statusCh:  make(chan control.Status, 2),
		actionCh:  make(chan actionMsg, 4),
		refreshCh: make(chan struct{}, 1),
	}

	w := new(app.Window)
	a.window = w
	w.Option(
		app.Title("Happ RU Split"),
		app.Size(unit.Dp(winW), unit.Dp(winH)),
		app.MinSize(unit.Dp(440), unit.Dp(650)),
		app.MaxSize(unit.Dp(560), unit.Dp(820)),
		app.StatusColor(color.NRGBA{R: 0x0B, G: 0x0B, B: 0x0D, A: 0xFF}),
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.statusLoop(ctx)

	done := make(chan error, 1)
	go func() {
		var ops op.Ops
		for {
			switch e := w.Event().(type) {
			case app.DestroyEvent:
				done <- e.Err
				return
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				a.layout(gtx)
				e.Frame(gtx.Ops)
			}
		}
	}()

	app.Main()
	cancel()
	return <-done
}

func (a *App) t() tr { return translations[a.lang] }

func (a *App) statusLoop(ctx context.Context) {
	fetch := func() {
		fctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		st := control.Current(fctx)
		cancel()
		a.pushStatus(st)
		if a.window != nil {
			a.window.Invalidate()
		}
	}
	fetch()
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			fetch()
		case <-a.refreshCh:
			fetch()
		}
	}
}

func (a *App) pushStatus(st control.Status) {
	select {
	case <-a.statusCh:
	default:
	}
	select {
	case a.statusCh <- st:
	default:
	}
}

func (a *App) applyStatus(st control.Status) {
	t := a.t()
	if a.primed {
		if st.Enabled && st.RulesActive && !a.prevRules {
			notify("Happ RU Split", t.NotifyOnBody)
		}
		if !st.Enabled && a.prevEnabled {
			notify("Happ RU Split", t.NotifyOffBody)
		}
	} else {
		a.primed = true
	}
	a.prevEnabled = st.Enabled
	a.prevRules = st.RulesActive
	a.status = st
}

func notify(title, body string) {
	if _, err := exec.LookPath("notify-send"); err != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "notify-send", "-a", "Happ RU Split", "-i", "happ-ru-split", title, body).Run()
	}()
}

func (a *App) drain() {
	t := a.t()
	for {
		select {
		case st := <-a.statusCh:
			a.applyStatus(st)
		case msg := <-a.actionCh:
			switch msg.kind {
			case "toggle":
				a.busy = false
			case "update":
				a.listBusy = false
			}
			if msg.err != nil {
				if errors.Is(msg.err, control.ErrCancelled) {
					a.errMsg = t.AuthCanceled
				} else {
					a.errMsg = shortErr(msg.err)
				}
			} else if msg.kind == "update" {
				a.notice = t.UpdatedDone
			}
		default:
			return
		}
	}
}

func shortErr(err error) string {
	s := strings.TrimSpace(err.Error())
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	r := []rune(s)
	if len(r) > 140 {
		s = string(r[:139]) + "…"
	}
	return s
}

func (a *App) startToggle() {
	target := !a.status.Enabled
	a.busy = true
	a.errMsg = ""
	a.notice = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		err := control.SetEnabled(ctx, target)
		select {
		case a.actionCh <- actionMsg{kind: "toggle", err: err}:
		default:
		}
		select {
		case a.refreshCh <- struct{}{}:
		default:
		}
		if a.window != nil {
			a.window.Invalidate()
		}
	}()
}

func (a *App) startUpdateList() {
	a.listBusy = true
	a.errMsg = ""
	a.notice = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		err := control.UpdateList(ctx)
		select {
		case a.actionCh <- actionMsg{kind: "update", err: err}:
		default:
		}
		select {
		case a.refreshCh <- struct{}{}:
		default:
		}
		if a.window != nil {
			a.window.Invalidate()
		}
	}()
}

// UI state helpers -----------------------------------------------------------

type pillStyle struct {
	label  string
	fg     color.NRGBA
	bg     color.NRGBA
	border color.NRGBA
	filled bool
}

func (a *App) pill() pillStyle {
	t := a.t()
	switch {
	case a.busy:
		return pillStyle{label: t.PillBusy, fg: colText, bg: withAlpha(colWhite, 0x16), border: withAlpha(colWhite, 0x55)}
	case a.status.Enabled && a.status.RulesActive:
		return pillStyle{label: t.PillActive, fg: colInk, bg: colText, border: colText, filled: true}
	case a.status.Enabled:
		return pillStyle{label: t.PillWaiting, fg: colText, bg: withAlpha(colWhite, 0x14), border: withAlpha(colWhite, 0x4A)}
	default:
		return pillStyle{label: t.PillOff, fg: colTextMuted, bg: withAlpha(colWhite, 0x0C), border: withAlpha(colWhite, 0x24)}
	}
}

func (a *App) heroTitle() string {
	t := a.t()
	if a.status.Enabled {
		if a.status.RulesActive {
			return t.HeroTitleOn
		}
		return t.HeroTitleWait
	}
	return t.HeroTitleOff
}

func (a *App) heroSubtitle() string {
	t := a.t()
	switch {
	case a.busy:
		return t.HeroSubBusy
	case a.status.Enabled && a.status.RulesActive:
		return t.HeroSubOn
	case a.status.Enabled:
		return t.HeroSubWait
	default:
		return t.HeroSubOff
	}
}

func (a *App) visibleMessage() (string, bool) {
	if a.errMsg != "" {
		return a.errMsg, true
	}
	if a.notice != "" {
		return a.notice, false
	}
	if a.status.Error != "" {
		return shortErr(errors.New(a.status.Error)), true
	}
	return "", false
}

func formatPrefixes(n int) string {
	if n <= 0 {
		return "—"
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune('\u00A0')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func formatPrefixesBoth(v4, v6 int) string {
	if v6 > 0 {
		return formatPrefixes(v4) + " + " + formatPrefixes(v6) + " v6"
	}
	return formatPrefixes(v4)
}

// Layout ---------------------------------------------------------------------

func (a *App) layout(gtx layout.Context) {
	a.drain()

	now := gtx.Now
	if a.last.IsZero() {
		a.last = now
	}
	dt := float32(now.Sub(a.last).Seconds())
	a.last = now
	if dt < 0 {
		dt = 0
	}
	if dt > 0.1 {
		dt = 0.1
	}

	target := float32(0)
	if a.status.Enabled {
		target = 1
	}
	a.knob += (target - a.knob) * clamp01(dt*10)
	animating := false
	if math.Abs(float64(target-a.knob)) < 0.002 {
		a.knob = target
	} else {
		animating = true
	}

	hoverTarget := float32(0)
	if a.toggle.Hovered() && !a.busy {
		hoverTarget = 1
	}
	a.hover += (hoverTarget - a.hover) * clamp01(dt*14)
	if math.Abs(float64(hoverTarget-a.hover)) < 0.002 {
		a.hover = hoverTarget
	} else {
		animating = true
	}
	a.pulse += dt * 2.2
	if animating {
		gtx.Execute(op.InvalidateCmd{At: now.Add(16 * time.Millisecond)})
	} else if a.status.RulesActive || a.status.Enabled {
		gtx.Execute(op.InvalidateCmd{At: now.Add(70 * time.Millisecond)})
	}

	gtx.Constraints.Min = gtx.Constraints.Max
	a.drawBackground(gtx)

	layout.Inset{Top: unit.Dp(22), Bottom: unit.Dp(16), Left: unit.Dp(22), Right: unit.Dp(22)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.header(gtx) }),
			vSpace(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.heroCard(gtx) }),
			vSpace(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.infoCard(gtx) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.footer(gtx) }),
		)
	})
}

func (a *App) drawBackground(gtx layout.Context) {
	w := gtx.Constraints.Max.X
	h := gtx.Constraints.Max.Y
	if w <= 0 || h <= 0 {
		return
	}
	defer clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops).Pop()
	scale := float32(w) / float32(a.bgW)
	if sy := float32(h) / float32(a.bgH); sy > scale {
		scale = sy
	}
	ox := (float32(w) - float32(a.bgW)*scale) / 2
	oy := (float32(h) - float32(a.bgH)*scale) / 2
	aff := f32.Affine2D{}.Scale(f32.Point{}, f32.Point{X: scale, Y: scale}).Offset(f32.Point{X: ox, Y: oy})
	defer op.Affine(aff).Push(gtx.Ops).Pop()
	a.bgOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// Header: logo, title and status pill.
func (a *App) header(gtx layout.Context) layout.Dimensions {
	t := a.t()
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.logo(gtx) }),
		hSpace(12),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, "RU Split", textOpts{size: unit.Sp(23), weight: wExtraBold, color: colText, lines: 1})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, t.Subtitle, textOpts{size: unit.Sp(11.5), weight: wMedium, color: colTextMuted, lines: 1})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.statusPill(gtx) }),
	)
}

func (a *App) logo(gtx layout.Context) layout.Dimensions {
	size := gtx.Dp(unit.Dp(46))
	r := image.Rect(0, 0, size, size)
	radius := gtx.Dp(unit.Dp(15))
	fillGradientRRect(gtx, r, radius, colOnTrackTop, colOnTrackBot, false)
	fillRRect(gtx, image.Rect(1, 1, size-1, size/2), radius/2, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x40})

	cx := float32(size) * 0.30
	cy := float32(size) * 0.50
	p1 := f32.Pt(cx, cy)
	p2 := f32.Pt(float32(size)*0.72, float32(size)*0.27)
	p3 := f32.Pt(float32(size)*0.72, float32(size)*0.73)
	stroke := float32(gtx.Dp(unit.Dp(2.4)))
	col := colInk

	var path clip.Path
	path.Begin(gtx.Ops)
	path.MoveTo(p1)
	path.LineTo(p2)
	spec := path.End()
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: spec, Width: stroke}.Op())

	var path2 clip.Path
	path2.Begin(gtx.Ops)
	path2.MoveTo(p1)
	path2.LineTo(p3)
	spec2 := path2.End()
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: spec2, Width: stroke}.Op())

	dot := gtx.Dp(unit.Dp(3.2))
	fillCircle(gtx, image.Pt(int(cx), int(cy)), dot, col)
	fillRRect(gtx, image.Rect(int(p2.X)-dot, int(p2.Y)-dot, int(p2.X)+dot, int(p2.Y)+dot), dot, col)
	fillRRect(gtx, image.Rect(int(p3.X)-dot, int(p3.Y)-dot, int(p3.X)+dot, int(p3.Y)+dot), dot, col)

	return layout.Dimensions{Size: r.Size()}
}

func (a *App) statusPill(gtx layout.Context) layout.Dimensions {
	ps := a.pill()
	return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(7), Bottom: unit.Dp(7), Left: unit.Dp(11), Right: unit.Dp(13)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.statusDot(gtx, ps) }),
				hSpace(7),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, ps.label, textOpts{size: unit.Sp(10), weight: wBold, color: ps.fg, lines: 1})
				}),
			)
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		rad := r.Dy() / 2
		fillRRect(gtx, r, rad, ps.bg)
		strokeRRect(gtx, r, rad, gtx.Dp(1), ps.border)
	})
}

func (a *App) statusDot(gtx layout.Context, ps pillStyle) layout.Dimensions {
	size := gtx.Dp(unit.Dp(10))
	center := image.Pt(size/2, size/2)
	p := 0.5 + 0.5*float32(math.Sin(float64(a.pulse)))
	haloA := uint8(40 + 45*p)
	if !ps.filled {
		haloA = 28
	}
	halo := withAlpha(ps.fg, haloA)
	if ps.filled {
		halo = withAlpha(colInk, haloA)
	}
	fillCircle(gtx, center, center.X, halo)
	fillCircle(gtx, center, gtx.Dp(unit.Dp(3.2)), ps.fg)
	return layout.Dimensions{Size: image.Pt(size, size)}
}

// Hero card with the main switch.
func (a *App) heroCard(gtx layout.Context) layout.Dimensions {
	return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(18), Left: unit.Dp(22), Right: unit.Dp(22)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.heroHeader(gtx) }),
				vSpace(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, a.heroTitle(), textOpts{size: unit.Sp(27), weight: wExtraBold, color: colText, lines: 1, fullWidth: true})
				}),
				vSpace(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, a.heroSubtitle(), textOpts{size: unit.Sp(12.5), weight: wMedium, color: colTextSoft, lines: 3, fullWidth: true, lineHeight: 1.35})
				}),
				vSpace(16),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					h := gtx.Dp(unit.Dp(1))
					fillRRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), 0, colDivider)
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
				}),
				vSpace(12),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.toggleRow(gtx) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if msg, isErr := a.visibleMessage(); msg != "" {
						col := colTextMuted
						if isErr {
							col = colText
						}
						return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return drawText(gtx, a.shaper, msg, textOpts{size: unit.Sp(10.5), weight: wSemiBold, color: col, lines: 2, fullWidth: true, lineHeight: 1.25})
						})
					}
					return layout.Dimensions{}
				}),
			)
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		rad := gtx.Dp(unit.Dp(26))
		fillRRect(gtx, r, rad, colCardGlass)
		sheen := image.Rect(r.Min.X+1, r.Min.Y+1, r.Max.X-1, r.Min.Y+gtx.Dp(unit.Dp(64)))
		fillGradientRRect(gtx, sheen, rad, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x10}, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x00}, false)
		strokeRRect(gtx, r, rad, gtx.Dp(1), colCardBorder)
	})
}

func (a *App) heroHeader(gtx layout.Context) layout.Dimensions {
	t := a.t()
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, t.Eyebrow, textOpts{size: unit.Sp(10), weight: wBold, color: colTextMuted, lines: 1})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.chip(gtx, "IPv4 · IPv6") }),
	)
}

func (a *App) chip(gtx layout.Context, label string) layout.Dimensions {
	return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(9), Right: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(9.5), weight: wBold, color: colTextSoft, lines: 1})
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		fillRRect(gtx, r, r.Dy()/2, withAlpha(colWhite, 0x12))
		strokeRRect(gtx, r, r.Dy()/2, gtx.Dp(1), withAlpha(colWhite, 0x30))
	})
}

func (a *App) toggleRow(gtx layout.Context) layout.Dimensions {
	t := a.t()
	caption := t.ToggleOff
	if a.status.Enabled {
		caption = t.ToggleOn
	}
	if a.busy {
		caption = t.ToggleBusy
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, t.ToggleLabel, textOpts{size: unit.Sp(13.5), weight: wSemiBold, color: colText, lines: 1})
				}),
				vSpace(2),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, caption, textOpts{size: unit.Sp(11), weight: wMedium, color: colTextMuted, lines: 1})
				}),
			)
		}),
		hSpace(12),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.toggleWidget(gtx) }),
	)
}

const (
	toggleBoxW = 78
	toggleBoxH = 48
	trackW     = 62
	trackH     = 34
)

func (a *App) toggleWidget(gtx layout.Context) layout.Dimensions {
	boxW := gtx.Dp(unit.Dp(toggleBoxW))
	boxH := gtx.Dp(unit.Dp(toggleBoxH))

	clicked := false
	if !a.busy {
		clicked = a.toggle.Clicked(gtx)
	}
	if a.toggle.Hovered() && !a.busy {
		pointer.CursorPointer.Add(gtx.Ops)
	}

	dims := a.toggle.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w, h := boxW, boxH
		tw := gtx.Dp(unit.Dp(trackW))
		th := gtx.Dp(unit.Dp(trackH))
		track := image.Rect((w-tw)/2, (h-th)/2, (w+tw)/2, (h+th)/2)
		rad := track.Dy() / 2

		// Off: dark graphite track. On: bright white/silver track.
		fillRRect(gtx, track, rad, colOffTrack)
		if a.knob > 0.001 {
			stack := paint.PushOpacity(gtx.Ops, clamp01(a.knob))
			fillGradientRRect(gtx, track, rad, colOnTrackTop, colOnTrackBot, true)
			stack.Pop()
		}
		// Fine border, brightening on hover.
		borderA := uint8(0x30 + 0x20*a.knob + 0x24*a.hover)
		strokeRRect(gtx, track, rad, gtx.Dp(1), color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: borderA})

		knobD := gtx.Dp(unit.Dp(26))
		inset := (track.Dy() - knobD) / 2
		travel := track.Dx() - knobD - 2*inset
		k := smoothstep(a.knob)
		kx := track.Min.X + inset + int(float32(travel)*k)
		ky := track.Min.Y + inset

		// Knob: light on dark track, ink on light track.
		knobCol := mixColor(colOffKnob, colInk, k)
		shadowA := uint8(60 + 20*k)
		fillCircle(gtx, image.Pt(kx+knobD/2, ky+knobD/2+gtx.Dp(1)), knobD/2, color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: shadowA})
		kr := image.Rect(kx, ky, kx+knobD, ky+knobD)
		fillCircle(gtx, image.Pt(kx+knobD/2, ky+knobD/2), knobD/2, knobCol)
		if k < 0.5 {
			hi := image.Rect(kr.Min.X+2, kr.Min.Y+2, kr.Max.X-2, kr.Min.Y+knobD/2)
			fillGradientRRect(gtx, hi, hi.Dy()/2, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x80}, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x00}, false)
		}
		return layout.Dimensions{Size: image.Pt(w, h)}
	})

	if clicked {
		a.startToggle()
	}
	return dims
}

// Info card with status rows and the list update control.
func (a *App) infoCard(gtx layout.Context) layout.Dimensions {
	t := a.t()

	tun := t.TunNotConnected
	tunCol := colTextMuted
	if a.status.HappTUN != "" {
		tun = a.status.HappTUN
		tunCol = colText
	}
	uplink := "—"
	if a.status.Gateway != "" && a.status.Device != "" {
		uplink = a.status.Gateway + " · " + a.status.Device
		if a.status.Gateway6 != "" {
			uplink += " / IPv6"
		}
	} else if a.status.Device != "" {
		uplink = a.status.Device
	}
	service := t.ServiceStopped
	svcCol := colTextMuted
	if a.status.ServiceActive {
		service = t.ServiceRunning
		svcCol = colText
	}
	rows := []struct {
		kind  int
		label string
		value string
		col   color.NRGBA
	}{
		{0, t.RowTun, tun, tunCol},
		{1, t.RowGateway, uplink, colTextSoft},
		{2, t.RowPrefixes, formatPrefixesBoth(a.status.Prefixes, a.status.Prefixes6), colText},
		{3, t.RowService, service, svcCol},
	}

	return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, len(rows)*2+3)
			for i, rr := range rows {
				rr := rr
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.infoRow(gtx, rr.kind, rr.label, rr.value, rr.col)
				}))
				if i < len(rows)-1 {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.divider(gtx, 40)
					}))
				}
			}
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.divider(gtx, 0) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.updateRow(gtx) }),
			)
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		rad := gtx.Dp(unit.Dp(22))
		fillRRect(gtx, r, rad, colInfoGlass)
		strokeRRect(gtx, r, rad, gtx.Dp(1), colInfoBorder)
	})
}

func (a *App) divider(gtx layout.Context, indent unit.Dp) layout.Dimensions {
	h := gtx.Dp(unit.Dp(1))
	return layout.Inset{Left: indent}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		fillRRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), 0, colDivider)
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
	})
}

func (a *App) infoRow(gtx layout.Context, kind int, label, value string, col color.NRGBA) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.infoBadge(gtx, kind, col) }),
			hSpace(10),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(12), weight: wMedium, color: colTextMuted, lines: 1})
			}),
			hSpace(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				maxW := gtx.Dp(unit.Dp(190))
				if gtx.Constraints.Max.X > maxW {
					gtx.Constraints.Max.X = maxW
				}
				return drawText(gtx, a.shaper, value, textOpts{size: unit.Sp(12), weight: wSemiBold, color: col, lines: 1, align: gtext.End})
			}),
		)
	})
}

func (a *App) updateRow(gtx layout.Context) layout.Dimensions {
	t := a.t()
	updated := t.UpdatedAt
	if a.status.ListUpdated != "" {
		updated = fmt.Sprintf(t.UpdatedAt, a.status.ListUpdated)
	} else {
		updated = ""
	}
	return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if updated == "" {
					return layout.Dimensions{Size: image.Pt(0, 0)}
				}
				return drawText(gtx, a.shaper, updated, textOpts{size: unit.Sp(10.5), weight: wMedium, color: colTextMuted, lines: 1})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.updateButton(gtx) }),
		)
	})
}

func (a *App) updateButton(gtx layout.Context) layout.Dimensions {
	t := a.t()
	clicked := false
	if !a.listBusy {
		clicked = a.updateBtn.Clicked(gtx)
	}
	hovered := a.updateBtn.Hovered() && !a.listBusy
	if hovered || a.listBusy {
		pointer.CursorPointer.Add(gtx.Ops)
	}
	label := t.UpdateBtn
	if a.listBusy {
		label = t.Updating
	}
	dims := a.updateBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		hv := uint8(0)
		if hovered {
			hv = 1
		}
		return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(11), Right: unit.Dp(11)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(10.5), weight: wSemiBold, color: colText, lines: 1})
			})
		}, func(gtx layout.Context, r image.Rectangle) {
			rad := r.Dy() / 2
			bgA := uint8(0x12 + 0x0E*hv)
			borderA := uint8(0x28 + 0x24*hv)
			if a.listBusy {
				bgA = 0x08
				borderA = 0x1A
			}
			fillRRect(gtx, r, rad, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: bgA})
			strokeRRect(gtx, r, rad, gtx.Dp(1), color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: borderA})
		})
	})
	if clicked {
		a.startUpdateList()
	}
	return dims
}

func (a *App) infoBadge(gtx layout.Context, kind int, _ color.NRGBA) layout.Dimensions {
	size := gtx.Dp(unit.Dp(30))
	r := image.Rect(0, 0, size, size)
	rad := gtx.Dp(unit.Dp(9))
	fillRRect(gtx, r, rad, withAlpha(colWhite, 0x10))
	strokeRRect(gtx, r, rad, gtx.Dp(1), withAlpha(colWhite, 0x26))
	drawGlyph(gtx, r, kind, colTextSoft)
	return layout.Dimensions{Size: r.Size()}
}

func drawGlyph(gtx layout.Context, box image.Rectangle, kind int, col color.NRGBA) {
	cx := box.Min.X + box.Dx()/2
	cy := box.Min.Y + box.Dy()/2
	switch kind {
	case 0: // tunnel portal: arch with a dot inside
		w := gtx.Dp(unit.Dp(12))
		h := gtx.Dp(unit.Dp(11))
		rr := image.Rect(cx-w/2, cy-h/2, cx+w/2, cy+h/2)
		strokeRRect(gtx, rr, w/2, gtx.Dp(unit.Dp(1.5)), col)
		fillCircle(gtx, image.Pt(cx, cy+h/4), gtx.Dp(unit.Dp(1.7)), col)
	case 1: // uplink: three descending bars
		bars := []struct{ w, dy int }{{12, -5}, {8, 0}, {4, 5}}
		barH := gtx.Dp(unit.Dp(2.2))
		for _, b := range bars {
			bw := gtx.Dp(unit.Dp(float32(b.w)))
			dy := gtx.Dp(unit.Dp(float32(b.dy)))
			fillRRect(gtx, image.Rect(cx-bw/2, cy+dy-barH/2, cx+bw/2, cy+dy+barH/2), barH/2, col)
		}
	case 2: // prefixes: small 2x2 grid of dots
		d := gtx.Dp(unit.Dp(2.6))
		gap := gtx.Dp(unit.Dp(4.5))
		for _, dx := range []int{-gap, gap} {
			for _, dy := range []int{-gap, gap} {
				fillCircle(gtx, image.Pt(cx+dx, cy+dy), d, col)
			}
		}
	case 3: // service: power-style ring and stem
		rad := gtx.Dp(unit.Dp(5.5))
		rr := image.Rect(cx-rad, cy-rad, cx+rad, cy+rad)
		strokeRRect(gtx, rr, rad, gtx.Dp(unit.Dp(1.6)), col)
		stemW := gtx.Dp(unit.Dp(1.8))
		stemH := gtx.Dp(unit.Dp(7))
		fillRRect(gtx, image.Rect(cx-stemW/2, cy-rad-1, cx+stemW/2, cy-rad+stemH), stemW/2, col)
	}
}

func (a *App) footer(gtx layout.Context) layout.Dimensions {
	t := a.t()
	text := t.Footer
	if a.version != "" && a.version != "dev" {
		text += " · v" + a.version
	}
	return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, text, textOpts{
					size: unit.Sp(10.5), weight: wSemiBold, color: color.NRGBA{R: 0xE4, G: 0xE4, B: 0xE7, A: 0x8A},
					lines: 1,
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.langButton(gtx) }),
		)
	})
}

func (a *App) langButton(gtx layout.Context) layout.Dimensions {
	clicked := a.langBtn.Clicked(gtx)
	hovered := a.langBtn.Hovered()
	if hovered {
		pointer.CursorPointer.Add(gtx.Ops)
	}
	label := strings.ToUpper(a.lang)
	dims := a.langBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		hv := uint8(0)
		if hovered {
			hv = 1
		}
		return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(9.5), weight: wBold, color: colTextMuted, lines: 1})
			})
		}, func(gtx layout.Context, r image.Rectangle) {
			rad := r.Dy() / 2
			fillRRect(gtx, r, rad, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x0C + 0x0A*hv})
			strokeRRect(gtx, r, rad, gtx.Dp(1), color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x22 + 0x1E*hv})
		})
	})
	if clicked {
		if a.lang == "ru" {
			a.lang = "en"
		} else {
			a.lang = "ru"
		}
	}
	return dims
}
