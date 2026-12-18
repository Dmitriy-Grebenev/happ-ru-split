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
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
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

// App holds the GUI state. All fields are touched only on the window goroutine
// (except the channels and the immutable ops/window pointers).
type App struct {
	version string
	shaper  *gtext.Shaper

	bgOp paint.ImageOp
	bgW  int
	bgH  int

	window *app.Window

	toggle widget.Clickable

	status control.Status
	busy   bool
	errMsg string

	knob    float32
	hover   float32
	pulse   float32
	last    time.Time
	lastErr string

	statusCh  chan control.Status
	actionCh  chan error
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
		bgOp:      paint.NewImageOp(bg),
		bgW:       bg.Bounds().Dx(),
		bgH:       bg.Bounds().Dy(),
		statusCh:  make(chan control.Status, 2),
		actionCh:  make(chan error, 2),
		refreshCh: make(chan struct{}, 1),
	}

	w := new(app.Window)
	a.window = w
	w.Option(
		app.Title("Happ RU Split"),
		app.Size(unit.Dp(winW), unit.Dp(winH)),
		app.MinSize(unit.Dp(440), unit.Dp(650)),
		app.MaxSize(unit.Dp(560), unit.Dp(820)),
		app.StatusColor(color.NRGBA{R: 0x16, G: 0x0B, B: 0x33, A: 0xFF}),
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
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fetch()
		case <-a.refreshCh:
			fetch()
		}
	}
}

func (a *App) pushStatus(st control.Status) {
	// Keep the freshest value only.
	select {
	case <-a.statusCh:
	default:
	}
	select {
	case a.statusCh <- st:
	default:
	}
}

func (a *App) drain() {
	for {
		select {
		case st := <-a.statusCh:
			a.status = st
		case err := <-a.actionCh:
			a.busy = false
			if err != nil {
				if errors.Is(err, control.ErrCancelled) {
					a.errMsg = "Авторизация отменена"
				} else {
					a.errMsg = shortErr(err)
				}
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
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		err := control.SetEnabled(ctx, target)
		select {
		case a.actionCh <- err:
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

func (a *App) stateLabel() (text string, accent color.NRGBA) {
	switch {
	case a.busy:
		return "ПРИМЕНЯЕТСЯ", colVioletSoft
	case a.status.Enabled && a.status.RulesActive:
		return "АКТИВНО", colTealSoft
	case a.status.Enabled:
		return "ОЖИДАНИЕ HAPP", colVioletSoft
	default:
		return "ВЫКЛЮЧЕНО", colTextMuted
	}
}

func (a *App) heroTitle() string {
	if a.status.Enabled {
		if a.status.RulesActive {
			return "Разделение включено"
		}
		return "Ожидание Happ"
	}
	return "Разделение выключено"
}

func (a *App) heroSubtitle() string {
	switch {
	case a.busy:
		return "Подтвердите действие в системном окне…"
	case a.status.Enabled && a.status.RulesActive:
		return "Российские IPv4-адреса идут напрямую, минуя туннель. Остальной трафик — через Happ."
	case a.status.Enabled && a.status.HappTUN == "":
		return "Всё готово. Подключитесь к серверу в Happ — разделение включится автоматически."
	case a.status.Enabled:
		return "Туннель Happ найден, применяем маршруты…"
	default:
		return "Весь трафик идёт через Happ. Включите переключатель, чтобы российские адреса шли напрямую."
	}
}

func (a *App) visibleError() string {
	if a.errMsg != "" {
		return a.errMsg
	}
	if a.status.Error != "" {
		return shortErr(errors.New(a.status.Error))
	}
	return ""
}

func formatPrefixes(n int) string {
	if n <= 0 {
		return "—"
	}
	s := fmt.Sprintf("%d", n)
	// Thin grouping with non-breaking spaces: 8 706.
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune('\u202F')
		}
		b.WriteRune(r)
	}
	return b.String()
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

	// Animations: toggle knob, hover glow, gentle pulse of the status dot.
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
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.logo(gtx) }),
		hSpace(12),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, "RU Split", textOpts{size: unit.Sp(23), weight: wExtraBold, color: colText, lines: 1})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, "Happ · прямые российские IP", textOpts{size: unit.Sp(11.5), weight: wMedium, color: colTextMuted, lines: 1})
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
	fillGradientRRect(gtx, r, radius, colTeal, colViolet, false)
	// subtle inner highlight
	fillRRect(gtx, image.Rect(1, 1, size-1, size/2), radius/2, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x18})

	// Split-route glyph: one source dot branching to two destination dots.
	cx := float32(size) * 0.28
	cy := float32(size) * 0.50
	p1 := f32.Pt(cx, cy)
	p2 := f32.Pt(float32(size)*0.72, float32(size)*0.27)
	p3 := f32.Pt(float32(size)*0.72, float32(size)*0.73)
	stroke := float32(gtx.Dp(unit.Dp(2.4)))
	col := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xF2}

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
	fillRRect(gtx, image.Rect(int(p2.X)-dot, int(p2.Y)-dot, int(p2.X)+dot, int(p2.Y)+dot), dot, withAlpha(col, 0xF2))
	fillRRect(gtx, image.Rect(int(p3.X)-dot, int(p3.Y)-dot, int(p3.X)+dot, int(p3.Y)+dot), dot, withAlpha(col, 0xF2))

	return layout.Dimensions{Size: r.Size()}
}

func (a *App) statusPill(gtx layout.Context) layout.Dimensions {
	label, accent := a.stateLabel()
	return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(7), Bottom: unit.Dp(7), Left: unit.Dp(11), Right: unit.Dp(13)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.statusDot(gtx, accent) }),
				hSpace(7),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(10), weight: wBold, color: accent, lines: 1})
				}),
			)
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		rad := r.Dy() / 2
		fillRRect(gtx, r, rad, withAlpha(accent, 0x1F))
		strokeRRect(gtx, r, rad, gtx.Dp(1), withAlpha(accent, 0x66))
	})
}

func (a *App) statusDot(gtx layout.Context, accent color.NRGBA) layout.Dimensions {
	size := gtx.Dp(unit.Dp(10))
	center := image.Pt(size/2, size/2)
	// Gentle pulsing halo.
	p := 0.5 + 0.5*float32(math.Sin(float64(a.pulse)))
	haloA := uint8(40 + 45*p)
	if !a.status.Enabled {
		haloA = 25
	}
	fillCircle(gtx, center, center.X, withAlpha(accent, haloA))
	fillCircle(gtx, center, gtx.Dp(unit.Dp(3.2)), accent)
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
					if msg := a.visibleError(); msg != "" {
						return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return drawText(gtx, a.shaper, msg, textOpts{size: unit.Sp(10.5), weight: wSemiBold, color: colRose, lines: 2, fullWidth: true, lineHeight: 1.25})
						})
					}
					return layout.Dimensions{}
				}),
			)
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		rad := gtx.Dp(unit.Dp(26))
		fillRRect(gtx, r, rad, colCardGlass)
		// Top-edge sheen.
		sheen := image.Rect(r.Min.X+1, r.Min.Y+1, r.Max.X-1, r.Min.Y+gtx.Dp(unit.Dp(64)))
		fillGradientRRect(gtx, sheen, rad, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x12}, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x00}, false)
		strokeRRect(gtx, r, rad, gtx.Dp(1), colCardBorder)
	})
}

func (a *App) heroHeader(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, "УПРАВЛЕНИЕ", textOpts{size: unit.Sp(10), weight: wBold, color: colTealSoft, lines: 1})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.chip(gtx, "IPv4") }),
	)
}

func (a *App) chip(gtx layout.Context, label string) layout.Dimensions {
	return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(9), Right: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(9.5), weight: wBold, color: colVioletSoft, lines: 1})
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		fillRRect(gtx, r, r.Dy()/2, withAlpha(colViolet, 0x2C))
		strokeRRect(gtx, r, r.Dy()/2, gtx.Dp(1), withAlpha(colVioletSoft, 0x55))
	})
}

func (a *App) toggleRow(gtx layout.Context) layout.Dimensions {
	caption := "Нажмите, чтобы включить"
	if a.status.Enabled {
		caption = "Нажмите, чтобы выключить"
	}
	if a.busy {
		caption = "Применяется…"
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return drawText(gtx, a.shaper, "Разделение трафика", textOpts{size: unit.Sp(13.5), weight: wSemiBold, color: colText, lines: 1})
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

		// Quiet translucent track (off) and a soft teal->violet fill (on).
		offFill := color.NRGBA{R: 0x08, G: 0x05, B: 0x1E, A: 0x99}
		fillRRect(gtx, track, rad, offFill)
		if a.knob > 0.001 {
			stack := paint.PushOpacity(gtx.Ops, clamp01(a.knob))
			fillGradientRRect(gtx, track, rad, colTeal, colViolet, true)
			// Subtle depth: lighter top edge.
			sheen := image.Rect(track.Min.X+rad/2, track.Min.Y+gtx.Dp(1), track.Max.X-rad/2, track.Min.Y+track.Dy()/2)
			fillRRect(gtx, sheen, sheen.Dy()/2, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x18})
			stack.Pop()
		}
		borderA := uint8(0x30 + 0x30*a.knob + 0x20*a.hover)
		strokeRRect(gtx, track, rad, gtx.Dp(1), color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: borderA})

		// Minimal white knob with a soft drop shadow.
		knobD := gtx.Dp(unit.Dp(26))
		inset := (track.Dy() - knobD) / 2
		travel := track.Dx() - knobD - 2*inset
		k := smoothstep(a.knob)
		kx := track.Min.X + inset + int(float32(travel)*k)
		ky := track.Min.Y + inset
		shadowA := uint8(48 - 12*a.knob)
		fillCircle(gtx, image.Pt(kx+knobD/2, ky+knobD/2+gtx.Dp(1)), knobD/2, color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: shadowA})
		kr := image.Rect(kx, ky, kx+knobD, ky+knobD)
		fillGradientRRect(gtx, kr, knobD/2, color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}, color.NRGBA{R: 0xEA, G: 0xEE, B: 0xF8, A: 0xFF}, false)

		return layout.Dimensions{Size: image.Pt(w, h)}
	})

	if clicked {
		a.startToggle()
	}
	return dims
}

// Info card with status rows.
func (a *App) infoCard(gtx layout.Context) layout.Dimensions {
	type row struct {
		kind   int
		label  string
		value  string
		accent color.NRGBA
	}
	tun := "Не подключён"
	tunAccent := colTextMuted
	if a.status.HappTUN != "" {
		tun = a.status.HappTUN
		tunAccent = colTealSoft
	}
	uplink := "—"
	if a.status.Gateway != "" && a.status.Device != "" {
		uplink = a.status.Gateway + " · " + a.status.Device
	} else if a.status.Device != "" {
		uplink = a.status.Device
	}
	service := "остановлена"
	svcAccent := colTextMuted
	if a.status.ServiceActive {
		service = "работает"
		svcAccent = colTealSoft
	}
	rows := []row{
		{kind: 0, label: "Туннель Happ", value: tun, accent: tunAccent},
		{kind: 1, label: "Физический шлюз", value: uplink, accent: colVioletSoft},
		{kind: 2, label: "Российские префиксы", value: formatPrefixes(a.status.Prefixes), accent: colTealSoft},
		{kind: 3, label: "Служба", value: service, accent: svcAccent},
	}

	return bgThenContent(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, len(rows)*2)
			for i, rr := range rows {
				rr := rr
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.infoRow(gtx, rr.kind, rr.label, rr.value, rr.accent)
				}))
				if i < len(rows)-1 {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(40)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							h := gtx.Dp(unit.Dp(1))
							fillRRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), 0, colDivider)
							return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
						})
					}))
				}
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	}, func(gtx layout.Context, r image.Rectangle) {
		rad := gtx.Dp(unit.Dp(22))
		fillRRect(gtx, r, rad, colInfoGlass)
		strokeRRect(gtx, r, rad, gtx.Dp(1), colInfoBorder)
	})
}

func (a *App) infoRow(gtx layout.Context, kind int, label, value string, accent color.NRGBA) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.infoBadge(gtx, kind, accent) }),
			hSpace(10),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(12), weight: wMedium, color: colTextMuted, lines: 1})
			}),
			hSpace(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// Constrain value width so long interface names truncate.
				maxW := gtx.Dp(unit.Dp(185))
				if gtx.Constraints.Max.X > maxW {
					gtx.Constraints.Max.X = maxW
				}
				d := drawText(gtx, a.shaper, value, textOpts{size: unit.Sp(12), weight: wSemiBold, color: accent, lines: 1, align: gtext.End})
				return d
			}),
		)
	})
}

func (a *App) infoBadge(gtx layout.Context, kind int, accent color.NRGBA) layout.Dimensions {
	size := gtx.Dp(unit.Dp(30))
	r := image.Rect(0, 0, size, size)
	rad := gtx.Dp(unit.Dp(9))
	fillRRect(gtx, r, rad, withAlpha(accent, 0x22))
	strokeRRect(gtx, r, rad, gtx.Dp(1), withAlpha(accent, 0x40))
	drawGlyph(gtx, r, kind, accent)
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
		bars := []struct {
			w, dy int
		}{{12, -5}, {8, 0}, {4, 5}}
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
	text := "Работает в TUN-режиме Happ"
	if a.version != "" && a.version != "dev" {
		text += " · v" + a.version
	}
	return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return drawText(gtx, a.shaper, text, textOpts{
			size: unit.Sp(10.5), weight: wSemiBold, color: color.NRGBA{R: 0xE2, G: 0xE8, B: 0xF0, A: 0x8A},
			lines: 1, fullWidth: true, align: gtext.Middle,
		})
	})
}

// font helper placeholder to keep font package referenced if needed later.
var _ = font.Normal
