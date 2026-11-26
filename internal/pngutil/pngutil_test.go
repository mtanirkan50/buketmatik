package pngutil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func roundTrip(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	back, err := png.Decode(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			want := color.NRGBAModel.Convert(img.At(x, y))
			if got := color.NRGBAModel.Convert(back.At(x-b.Min.X, y-b.Min.Y)); got != want {
				t.Fatalf("pixel %d,%d = %v, want %v", x, y, got, want)
			}
		}
	}
	return buf.Bytes()
}

func TestOpaquePicturesBecomeRGBA(t *testing.T) {
	opaque := image.NewNRGBA(image.Rect(0, 0, 7, 4))
	gray := image.NewGray(image.Rect(2, 3, 9, 8)) // also an offset origin
	for y := 0; y < 4; y++ {
		for x := 0; x < 7; x++ {
			opaque.SetNRGBA(x, y, color.NRGBA{uint8(30 * x), uint8(60 * y), 99, 255})
			gray.SetGray(x+2, y+3, color.Gray{uint8(35 * x)})
		}
	}
	for name, img := range map[string]image.Image{"opaque NRGBA": opaque, "gray": gray} {
		if d, c := Header(roundTrip(t, img)); d != 8 || c != 6 {
			t.Errorf("%s: depth %d colour type %d, want 8-bit RGBA", name, d, c)
		}
	}
}

func TestTransparentPicturesKeepAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 3))
	img.SetNRGBA(1, 1, color.NRGBA{200, 10, 10, 128})
	if d, c := Header(roundTrip(t, img)); d != 8 || c != 6 {
		t.Fatalf("depth %d colour type %d", d, c)
	}
}
