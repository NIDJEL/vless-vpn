//go:build ignore

package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const size = 1024

func main() {
	canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if !insideRoundedRect(x, y, 24, 24, 976, 976, 224) {
				continue
			}
			t := float64(x+y) / float64(2*size)
			base := mix(color.NRGBA{17, 28, 52, 255}, color.NRGBA{6, 10, 20, 255}, t)
			glow := math.Max(0, 1-math.Hypot(float64(x-690), float64(y-260))/560)
			base.R = clamp(float64(base.R) + 10*glow)
			base.G = clamp(float64(base.G) + 18*glow)
			base.B = clamp(float64(base.B) + 42*glow)
			canvas.SetNRGBA(x, y, base)
		}
	}
	drawRing(canvas, 512, 512, 310, 3, color.NRGBA{69, 217, 255, 28})
	// Soft glow beneath the main ribbon.
	for width := 176.0; width >= 112; width -= 8 {
		alpha := uint8(2 + (176-width)/8)
		drawLine(canvas, 266, 300, 512, 748, width, color.NRGBA{69, 217, 255, alpha})
		drawLine(canvas, 512, 748, 758, 300, width, color.NRGBA{123, 92, 246, alpha})
	}
	drawGradientLine(canvas, 266, 300, 512, 748, 112, color.NRGBA{69, 217, 255, 255}, color.NRGBA{90, 125, 255, 255})
	drawGradientLine(canvas, 512, 748, 758, 300, 112, color.NRGBA{90, 125, 255, 255}, color.NRGBA{155, 104, 255, 255})
	drawLine(canvas, 367, 301, 510, 570, 24, color.NRGBA{243, 251, 255, 235})
	drawLine(canvas, 510, 570, 655, 301, 24, color.NRGBA{243, 251, 255, 235})
	if err := os.MkdirAll("build", 0o755); err != nil { panic(err) }
	output, err := os.Create("build/appicon.png")
	if err != nil { panic(err) }
	defer output.Close()
	if err := png.Encode(output, canvas); err != nil { panic(err) }
}

func insideRoundedRect(x, y, left, top, width, height, radius int) bool {
	right, bottom := left+width, top+height
	if x < left || x >= right || y < top || y >= bottom { return false }
	cx := min(max(x, left+radius), right-radius)
	cy := min(max(y, top+radius), bottom-radius)
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= radius*radius
}

func drawRing(img *image.NRGBA, cx, cy, radius, width int, c color.NRGBA) {
	for y := cy-radius-width; y <= cy+radius+width; y++ {
		for x := cx-radius-width; x <= cx+radius+width; x++ {
			d := math.Hypot(float64(x-cx), float64(y-cy))
			if math.Abs(d-float64(radius)) <= float64(width) { blend(img, x, y, c) }
		}
	}
}

func drawLine(img *image.NRGBA, x1, y1, x2, y2 int, width float64, c color.NRGBA) {
	drawGradientLine(img, x1, y1, x2, y2, width, c, c)
}

func drawGradientLine(img *image.NRGBA, x1, y1, x2, y2 int, width float64, a, b color.NRGBA) {
	minX, maxX := min(x1, x2)-int(width), max(x1, x2)+int(width)
	minY, maxY := min(y1, y2)-int(width), max(y1, y2)+int(width)
	vx, vy := float64(x2-x1), float64(y2-y1)
	lengthSquared := vx*vx + vy*vy
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			t := ((float64(x-x1)*vx)+(float64(y-y1)*vy))/lengthSquared
			t = math.Max(0, math.Min(1, t))
			px, py := float64(x1)+t*vx, float64(y1)+t*vy
			distance := math.Hypot(float64(x)-px, float64(y)-py)
			if distance <= width/2 { blend(img, x, y, mix(a, b, t)) }
		}
	}
}

func blend(img *image.NRGBA, x, y int, top color.NRGBA) {
	if !image.Pt(x, y).In(img.Bounds()) { return }
	bottom := img.NRGBAAt(x, y)
	a := float64(top.A) / 255
	inv := 1 - a
	img.SetNRGBA(x, y, color.NRGBA{
		R: clamp(float64(top.R)*a + float64(bottom.R)*inv),
		G: clamp(float64(top.G)*a + float64(bottom.G)*inv),
		B: clamp(float64(top.B)*a + float64(bottom.B)*inv),
		A: clamp(float64(top.A) + float64(bottom.A)*inv),
	})
}

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	return color.NRGBA{R: clamp(float64(a.R)*(1-t)+float64(b.R)*t), G: clamp(float64(a.G)*(1-t)+float64(b.G)*t), B: clamp(float64(a.B)*(1-t)+float64(b.B)*t), A: clamp(float64(a.A)*(1-t)+float64(b.A)*t)}
}

func clamp(value float64) uint8 { if value < 0 { return 0 }; if value > 255 { return 255 }; return uint8(value + .5) }

