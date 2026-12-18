// Package gui implements the desktop window for happ-ru-split using Gio.
//
// Visual direction: flat matte black, crisp white typography, hairline
// dividers, generous negative space, no gradients or decorative chrome.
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

// App holds the GUI state. Fields are touched only on the window goroutine.
type App struct {
	version string
	shaper  *gtext.Shaper
	lang    string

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
	a := &App{
		version:   version,
		shaper:    shaper,
		lang:      detectLang(),
		statusCh:  make(chan control.Status, 2),
		actionCh:  make(chan actionMsg, 4),
		refreshCh: make(chan struct{}, 1),
	}

	w := new(app.Window)
	a.window = w
	w.Option(
		app.Title("Happ RU Split"),
		app.Size(unit.Dp(winW), unit.Dp(winH)),
		app.MinSize(unit.Dp(440), unit.Dp(660)),
		app.MaxSize(unit.Dp(560), unit.Dp(840)),
		app.StatusColor(colBG),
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
	if len(r) > 120 {
		s = string(r[:119]) + "…"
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

func (a *App) statusLabel() (string, bool) {
	t := a.t()
	switch {
	case a.busy:
		return t.StatusBusy, false
	case a.status.Enabled && a.status.RulesActive:
		return t.StatusActive, true
	case a.status.Enabled:
		return t.StatusWaiting, false
	default:
		return t.StatusOff, false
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

func formatNumber(n int) string {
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

func formatPrefixes(v4, v6 int) string {
	if v6 > 0 {
		return formatNumber(v4) + " / " + formatNumber(v6)
	}
	return formatNumber(v4)
}

func upper(s string) string { return strings.ToUpper(s) }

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
	if animating {
		gtx.Execute(op.InvalidateCmd{At: now.Add(16 * time.Millisecond)})
	}

	gtx.Constraints.Min = gtx.Constraints.Max
	// Flat matte black canvas (no gradients).
	paint.FillShape(gtx.Ops, colBG, clip.Rect{Max: gtx.Constraints.Max}.Op())

	layout.Inset{Top: unit.Dp(26), Bottom: unit.Dp(20), Left: unit.Dp(30), Right: unit.Dp(30)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.header(gtx) }),
			vSpace(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.hairline(gtx) }),
			vSpace(26),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.hero(gtx) }),
			vSpace(24),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.controlRow(gtx) }),
			vSpace(26),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.metaSection(gtx) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.footer(gtx) }),
		)
	})
}

func (a *App) hairline(gtx layout.Context) layout.Dimensions {
	h := 1
	if gtx.Metric.PxPerDp >= 2 {
		h = 1
	}
	fillRRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), 0, colLine)
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// Header: minimal wordmark and status indicator, no pills or badges.
func (a *App) header(gtx layout.Context) layout.Dimensions {
	label, active := a.statusLabel()
	dotCol := colDotIdle
	labelCol := colTextSecond
	if active {
		dotCol = colWhite
		labelCol = colText
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.logoMark(gtx) }),
		hSpace(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, "RU Split", textOpts{size: unit.Sp(15), weight: wExtraBold, color: colText, lines: 1})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.statusDot(gtx, dotCol) }),
		hSpace(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, upper(label), textOpts{size: unit.Sp(9.5), weight: wSemiBold, color: labelCol, lines: 1})
		}),
	)
}

// logoMark draws the split-route glyph directly on the canvas in crisp white.
func (a *App) logoMark(gtx layout.Context) layout.Dimensions {
	size := gtx.Dp(unit.Dp(24))
	x, y := 1, 1
	p1 := f32.Pt(float32(x)+float32(size)*0.12, float32(y)+float32(size)*0.50)
	p2 := f32.Pt(float32(x)+float32(size)*0.86, float32(y)+float32(size)*0.18)
	p3 := f32.Pt(float32(x)+float32(size)*0.86, float32(y)+float32(size)*0.82)
	stroke := float32(gtx.Dp(unit.Dp(1.8)))
	col := colWhite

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

	dot := gtx.Dp(unit.Dp(2.1))
	fillCircle(gtx, image.Pt(int(p1.X), int(p1.Y)), dot, col)
	fillCircle(gtx, image.Pt(int(p2.X), int(p2.Y)), dot, col)
	fillCircle(gtx, image.Pt(int(p3.X), int(p3.Y)), dot, col)
	return layout.Dimensions{Size: image.Pt(size, size)}
}

func (a *App) statusDot(gtx layout.Context, col color.NRGBA) layout.Dimensions {
	size := gtx.Dp(unit.Dp(6))
	fillCircle(gtx, image.Pt(size/2, size/2), size/2, col)
	return layout.Dimensions{Size: image.Pt(size, size)}
}

// hero: editorial state headline and one sentence of explanation.
func (a *App) hero(gtx layout.Context) layout.Dimensions {
	t := a.t()
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, upper(t.HeroEyebrow), textOpts{size: unit.Sp(9.5), weight: wSemiBold, color: colTextTert, lines: 1})
		}),
		vSpace(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, a.heroTitle(), textOpts{size: unit.Sp(38), weight: wExtraBold, color: colText, lines: 1})
		}),
		vSpace(12),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, a.heroSubtitle(), textOpts{
				size: unit.Sp(13), weight: wRegular, color: colTextSecond,
				lines: 3, lineHeight: 1.4,
			})
		}),
	}
	if msg, isErr := a.visibleMessage(); msg != "" {
		col := colTextSecond
		if isErr {
			col = colText
		}
		children = append(children,
			vSpace(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, msg, textOpts{size: unit.Sp(11.5), weight: wMedium, color: col, lines: 2, lineHeight: 1.3})
			}),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// controlRow: hairline-framed settings row with the switch on the right.
func (a *App) controlRow(gtx layout.Context) layout.Dimensions {
	t := a.t()
	caption := t.ControlOff
	if a.status.Enabled {
		caption = t.ControlOn
	}
	if a.busy {
		caption = t.ControlBusy
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.hairline(gtx) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return drawText(gtx, a.shaper, t.ControlLabel, textOpts{size: unit.Sp(14.5), weight: wSemiBold, color: colText, lines: 1})
							}),
							vSpace(3),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return drawText(gtx, a.shaper, caption, textOpts{size: unit.Sp(11.5), weight: wRegular, color: colTextSecond, lines: 1})
							}),
						)
					}),
					hSpace(16),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.toggleWidget(gtx) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.hairline(gtx) }),
	)
}

const (
	toggleBoxW = 70
	toggleBoxH = 44
	trackW     = 54
	trackH     = 30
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
		// Right-aligned track inside the touch area.
		track := image.Rect(w-tw, (h-th)/2, w, (h+th)/2)
		rad := track.Dy() / 2

		// Track: dark outlined when off, solid white when on. Flat colors only.
		fillRRect(gtx, track, rad, colOffTrack)
		if a.knob > 0.001 {
			// Cross-fade flat fill by blending the track color.
			col := mixColor(colOffTrack, colOnTrack, smoothstep(a.knob))
			fillRRect(gtx, track, rad, col)
		}
		borderCol := mixColor(colLineStrong, colOnTrack, smoothstep(a.knob))
		if a.hover > 0.001 {
			borderCol = mixColor(borderCol, colWhite, 0.35*a.hover)
		}
		strokeRRect(gtx, track, rad, 1, withAlpha(borderCol, uint8(0xCC)))

		knobD := gtx.Dp(unit.Dp(24))
		inset := (track.Dy() - knobD) / 2
		travel := track.Dx() - knobD - 2*inset
		k := smoothstep(a.knob)
		kx := track.Min.X + inset + int(float32(travel)*k)
		ky := track.Min.Y + inset
		knobCol := mixColor(colKnob, colInk, k)

		// Soft shadow under the light knob only (invisible on dark knob).
		if k < 0.5 {
			sa := uint8((1 - k*2) * 70)
			fillCircle(gtx, image.Pt(kx+knobD/2, ky+knobD/2+gtx.Dp(1)), knobD/2, color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: sa})
		}
		fillCircle(gtx, image.Pt(kx+knobD/2, ky+knobD/2), knobD/2, knobCol)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})

	if clicked {
		a.startToggle()
	}
	return dims
}

// metaSection: clean hairline-separated definition rows, no cards or icons.
func (a *App) metaSection(gtx layout.Context) layout.Dimensions {
	t := a.t()
	tun := t.ValueNotConn
	tunCol := colTextTert
	if a.status.HappTUN != "" {
		tun = a.status.HappTUN
		tunCol = colText
	}
	uplink := t.ValueNone
	if a.status.Gateway != "" && a.status.Device != "" {
		uplink = a.status.Gateway + " · " + a.status.Device
	} else if a.status.Device != "" {
		uplink = a.status.Device
	}
	uplink6 := t.ValueNoIPv6
	uplink6Col := colTextTert
	if a.status.Gateway6 != "" && a.status.Device6 != "" {
		uplink6 = a.status.Gateway6 + " · " + a.status.Device6
		uplink6Col = colText
	}
	svc := t.ValueStopped
	svcCol := colTextTert
	if a.status.ServiceActive {
		svc = t.ValueRunning
		svcCol = colText
	}
	date := t.ValueNone
	if a.status.ListUpdated != "" {
		date = a.status.ListUpdated
	}

	type row struct {
		label string
		value string
		col   color.NRGBA
	}
	rows := []row{
		{upper(t.RowTun), tun, tunCol},
		{upper(t.RowGateway), uplink, colText},
		{upper(t.RowGateway6), uplink6, uplink6Col},
		{upper(t.RowPrefixes), formatPrefixes(a.status.Prefixes, a.status.Prefixes6), colText},
		{upper(t.RowService), svc, svcCol},
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, upper(t.MetaEyebrow), textOpts{size: unit.Sp(9.5), weight: wSemiBold, color: colTextTert, lines: 1})
		}),
		vSpace(6),
	}
	for _, rr := range rows {
		rr := rr
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.metaRow(gtx, rr.label, rr.value, rr.col) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.hairline(gtx) }),
		)
	}
	// Last row: list date + update action.
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return a.listRow(gtx, upper(t.RowList), date)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (a *App) metaRow(gtx layout.Context, label, value string, col color.NRGBA) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(11), Bottom: unit.Dp(11)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(9.5), weight: wSemiBold, color: colTextTert, lines: 1})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				maxW := gtx.Dp(unit.Dp(280))
				if gtx.Constraints.Max.X > maxW {
					gtx.Constraints.Max.X = maxW
				}
				return drawText(gtx, a.shaper, value, textOpts{size: unit.Sp(12.5), weight: wMedium, color: col, lines: 1, align: gtext.End})
			}),
		)
	})
}

func (a *App) listRow(gtx layout.Context, label, date string) layout.Dimensions {
	t := a.t()
	return layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(9.5), weight: wSemiBold, color: colTextTert, lines: 1})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, date, textOpts{size: unit.Sp(12.5), weight: wMedium, color: colTextSecond, lines: 1})
			}),
			hSpace(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.updateLink(gtx, t) }),
		)
	})
}

// updateLink is a minimal text action (no button box).
func (a *App) updateLink(gtx layout.Context, t tr) layout.Dimensions {
	clicked := false
	if !a.listBusy {
		clicked = a.updateBtn.Clicked(gtx)
	}
	hovered := a.updateBtn.Hovered() && !a.listBusy
	if hovered {
		pointer.CursorPointer.Add(gtx.Ops)
	}
	col := colTextSecond
	if hovered {
		col = colWhite
	}
	if a.listBusy {
		col = colTextTert
	}
	label := t.UpdateBtn
	if a.listBusy {
		label = t.Updating
	}
	dims := a.updateBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(9.5), weight: wSemiBold, color: col, lines: 1})
		})
	})
	if clicked {
		a.startUpdateList()
	}
	return dims
}

func (a *App) footer(gtx layout.Context) layout.Dimensions {
	t := a.t()
	text := upper(t.Footer)
	if a.version != "" && a.version != "dev" {
		text += " · v" + a.version
	}
	return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return drawText(gtx, a.shaper, text, textOpts{size: unit.Sp(9), weight: wSemiBold, color: colTextTert, lines: 1})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.langLink(gtx) }),
		)
	})
}

func (a *App) langLink(gtx layout.Context) layout.Dimensions {
	clicked := a.langBtn.Clicked(gtx)
	hovered := a.langBtn.Hovered()
	if hovered {
		pointer.CursorPointer.Add(gtx.Ops)
	}
	col := colTextTert
	if hovered {
		col = colWhite
	}
	label := upper(a.lang)
	dims := a.langBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return drawText(gtx, a.shaper, label, textOpts{size: unit.Sp(9), weight: wSemiBold, color: col, lines: 1})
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
