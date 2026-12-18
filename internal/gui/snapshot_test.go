package gui

import (
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/gpu/headless"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"example.com/happ-ru-split/internal/control"
)

// TestSnapshot renders the window offscreen. It is a manual visual check:
//
//	SNAPSHOT=$PWD/docs/screenshot.png go test -tags novulkan ./internal/gui -run TestSnapshot
func TestSnapshot(t *testing.T) {
	out := os.Getenv("SNAPSHOT")
	if out == "" {
		t.Skip("set SNAPSHOT=file.png to render the UI")
	}
	shaper, err := newShaper()
	if err != nil {
		t.Fatal(err)
	}
	bg := makeBackground(640, 960)
	lang := os.Getenv("SNAPSHOT_LANG")
	if lang == "" {
		lang = "ru"
	}
	a := &App{
		version: "0.3.0",
		shaper:  shaper,
		lang:    lang,
		bgOp:    paint.NewImageOp(bg),
		bgW:     bg.Bounds().Dx(),
		bgH:     bg.Bounds().Dy(),
		status: control.Status{
			Enabled:       os.Getenv("SNAPSHOT_STATE") != "off",
			ServiceActive: true,
			RulesActive:   os.Getenv("SNAPSHOT_STATE") == "" || os.Getenv("SNAPSHOT_STATE") == "on",
			HappTUN:       "happ-xray",
			Gateway:       "192.168.2.1",
			Device:        "wlp2s0",
			Prefixes:      8706,
			Prefixes6:     1240,
			ListUpdated:   "18.12.2026",
		},
	}
	if a.status.Enabled {
		a.knob = 1
	}

	w, err := headless.NewWindow(winW, winH)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Release()

	var ops op.Ops
	e := app.FrameEvent{
		Now: time.Now(),
		Metric: unit.Metric{
			PxPerDp: 1,
			PxPerSp: 1,
		},
		Size: image.Pt(winW, winH),
	}
	gtx := app.NewContext(&ops, e)
	a.layout(gtx)

	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, winW, winH))
	if err := w.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
