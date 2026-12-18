package gui

import (
	"image"
	"math"
)

// makeBackground builds a rich diagonal gradient with soft turquoise/violet
// glows and a subtle vignette. It is rendered once at startup and painted
// scaled to the window, so the per-frame cost is a single textured quad.
func makeBackground(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	type orb struct {
		cx, cy float32 // relative center
		rx, ry float32 // relative radii
		col    [3]float32
		amp    float32
	}
	orbs := []orb{
		{cx: 0.82, cy: 0.08, rx: 0.66, ry: 0.44, col: [3]float32{0xE8, 0xE8, 0xEC}, amp: 0.13},
		{cx: 0.08, cy: 0.55, rx: 0.62, ry: 0.46, col: [3]float32{0x9A, 0x9A, 0xA4}, amp: 0.10},
		{cx: 0.88, cy: 0.88, rx: 0.55, ry: 0.42, col: [3]float32{0xB8, 0xB8, 0xC0}, amp: 0.07},
		{cx: 0.22, cy: 0.10, rx: 0.45, ry: 0.30, col: [3]float32{0xFF, 0xFF, 0xFF}, amp: 0.05},
	}

	// Base diagonal gradient: near-black graphite.
	c0 := [3]float32{0x0B, 0x0B, 0x0D}
	c1 := [3]float32{0x16, 0x16, 0x1A}
	c2 := [3]float32{0x07, 0x07, 0x09}

	for y := 0; y < h; y++ {
		fy := float32(y) / float32(h-1)
		for x := 0; x < w; x++ {
			fx := float32(x) / float32(w-1)
			t := clamp01(0.58*fx + 0.42*fy)

			var r, g, b float32
			if t < 0.55 {
				k := smoothstep(t / 0.55)
				r = c0[0] + (c1[0]-c0[0])*k
				g = c0[1] + (c1[1]-c0[1])*k
				b = c0[2] + (c1[2]-c0[2])*k
			} else {
				k := smoothstep((t - 0.55) / 0.45)
				r = c1[0] + (c2[0]-c1[0])*k
				g = c1[1] + (c2[1]-c1[1])*k
				b = c1[2] + (c2[2]-c1[2])*k
			}

			// Soft glows (screen-ish additive blend).
			for _, o := range orbs {
				dx := (fx - o.cx) / o.rx
				dy := (fy - o.cy) / o.ry
				d2 := dx*dx + dy*dy
				if d2 > 4.5 {
					continue
				}
				a := o.amp * float32(math.Exp(float64(-d2*1.9)))
				// Soft-light style mix keeps highlights from clipping harshly.
				r += (o.col[0] - r*0.35) * a
				g += (o.col[1] - g*0.35) * a
				b += (o.col[2] - b*0.35) * a
			}

			// Vignette: gently darken corners.
			vx := (fx - 0.5) * 2
			vy := (fy - 0.5) * 2
			vig := 1 - 0.16*clamp01(vx*vx+vy*vy)*0.5
			r *= vig
			g *= vig
			b *= vig

			// Very subtle 8-bit dithering to avoid banding in smooth gradients.
			// Deterministic hash, amplitude < 1 level.
			n := float32((x*73856093 ^ y*19349663) & 0xFF)
			dith := (n/255 - 0.5) * 0.9

			i := y*img.Stride + x*4
			img.Pix[i+0] = clampByte(r + dith)
			img.Pix[i+1] = clampByte(g + dith)
			img.Pix[i+2] = clampByte(b + dith)
			img.Pix[i+3] = 0xFF
		}
	}
	return img
}

func clampByte(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}
