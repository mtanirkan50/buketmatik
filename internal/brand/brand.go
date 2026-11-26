// Package brand renders the BuketMatik mark for the web and Enigma2: a list
// of three channels with a play sign, on an indigo-to-violet tile.
package brand

import (
	"image"
	"image/color"
	"math"
)

// SVG uses the same 64-unit geometry and palette as Render.
const SVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
  <defs>
    <linearGradient id="bm" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="#4f46e5"/>
      <stop offset="1" stop-color="#9333ea"/>
    </linearGradient>
  </defs>
  <rect width="64" height="64" rx="14" fill="url(#bm)"/>
  <rect x="14" y="17" width="22" height="6" rx="3" fill="#ffffff"/>
  <rect x="14" y="29" width="28" height="6" rx="3" fill="#ffffff"/>
  <rect x="14" y="41" width="16" height="6" rx="3" fill="#ffffff"/>
  <path d="M36 37v14l14-7z" fill="#ffffff"/>
</svg>
`

var (
	from  = [3]float64{0x4f, 0x46, 0xe5} // indigo, top left
	to    = [3]float64{0x93, 0x33, 0xea} // violet, bottom right
	white = color.NRGBA{0xff, 0xff, 0xff, 255}
)

// Render supersamples the mark, including its transparent rounded corners.
//
// The generated PNGs are checked byte for byte on ARM64 (see CI), so every
// product is converted explicitly: Go may otherwise fuse a multiply and an
// add into one FMA instruction on ARM64 and round differently than on AMD64.
func Render(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, a uint32
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(float64(px)+(float64(sx)+0.5)/ss) * 64 / float64(size)
					y := float64(float64(py)+(float64(sy)+0.5)/ss) * 64 / float64(size)
					c := sample(x, y)
					if c.A != 0 {
						r += uint32(c.R)
						g += uint32(c.G)
						b += uint32(c.B)
						a++
					}
				}
			}
			if a != 0 {
				img.SetNRGBA(px, py, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(a * 255 / (ss * ss))})
			}
		}
	}
	return img
}

func sample(x, y float64) color.NRGBA {
	if !roundRect(x, y, 0, 0, 64, 64, 14) {
		return color.NRGBA{}
	}
	lines := roundRect(x, y, 14, 17, 36, 23, 3) || roundRect(x, y, 14, 29, 42, 35, 3) || roundRect(x, y, 14, 41, 30, 47, 3)
	play := x >= 36 && x <= 50 && math.Abs(y-44) <= (50-x)/2
	if lines || play {
		return white
	}
	t := (x + y) / 128
	var c [3]uint8
	for i := range c {
		c[i] = uint8(math.Round(from[i] + float64((to[i]-from[i])*t)))
	}
	return color.NRGBA{c[0], c[1], c[2], 255}
}

// roundRect compares squared distances instead of math.Hypot, which has an
// assembly version on AMD64 only.
func roundRect(x, y, x0, y0, x1, y1, r float64) bool {
	if x < x0 || x > x1 || y < y0 || y > y1 {
		return false
	}
	dx := x - math.Max(x0+r, math.Min(x, x1-r))
	dy := y - math.Max(y0+r, math.Min(y, y1-r))
	return float64(dx*dx)+float64(dy*dy) <= float64(r*r)
}
