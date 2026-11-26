package server

import (
	"bytes"
	"image/png"

	"rsc.io/qr"

	"dreaminator/internal/pngutil"
)

// qrPNG renders text as a QR code no larger than size pixels (quiet zone
// included), so the plugin can show it at a predictable size on the TV.
func qrPNG(text string, size int) ([]byte, error) {
	if size < 100 || size > 1200 {
		size = 400
	}
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	// rsc.io/qr adds a 4-module border on each side.
	code.Scale = size / (code.Size + 8)
	if code.Scale < 1 {
		code.Scale = 1
	}
	// rsc.io/qr writes 1-bit grayscale; the plugin shows the code on the
	// TV, and older Enigma2 builds (VTi) only load 8-bit RGBA reliably.
	img, err := png.Decode(bytes.NewReader(code.PNG()))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := pngutil.EncodeRGBA(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
