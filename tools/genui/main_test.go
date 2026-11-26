package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// pngHeader returns bit depth, colour type and interlace method from IHDR.
func pngHeader(t *testing.T, data []byte) (depth, colorType, interlace byte) {
	t.Helper()
	if len(data) < 29 || string(data[:8]) != "\x89PNG\r\n\x1a\n" || string(data[12:16]) != "IHDR" {
		t.Fatalf("not a PNG")
	}
	return data[24], data[25], data[28]
}

// Every picture the plugin ships must be 8-bit RGBA: older Enigma2 builds
// (VTi) do not load RGB-only PNGs and the whole catalog screen fails with
// "pixmap file … not found!".
func TestShippedArtworkIsRGBA(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "plugin", "Dreaminator", "ui", "*", "*.png"))
	if len(files) == 0 {
		t.Fatal("no artwork found")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if d, c, i := pngHeader(t, data); d != 8 || c != 6 || i != 0 {
			t.Errorf("%s: bit depth %d, colour type %d, interlace %d; want 8-bit RGBA (6), not interlaced", f, d, c, i)
		}
	}
}

func TestOpaquePicturesAreWrittenAsRGBA(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 5, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 5; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(40 * x), uint8(70 * y), 200, 255})
		}
	}
	path := filepath.Join(t.TempDir(), "opaque.png")
	if err := write(path, img); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if _, c, _ := pngHeader(t, data); c != 6 {
		t.Fatalf("colour type %d, want 6 (RGBA)", c)
	}
	back, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 3; y++ {
		for x := 0; x < 5; x++ {
			if got := color.NRGBAModel.Convert(back.At(x, y)); got != img.NRGBAAt(x, y) {
				t.Fatalf("pixel %d,%d = %v, want %v", x, y, got, img.NRGBAAt(x, y))
			}
		}
	}
}
