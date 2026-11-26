// Package pngutil writes PNGs every Enigma2 build can load.
//
// image/png stores an opaque picture as RGB without alpha and rsc.io/qr
// writes 1-bit grayscale. Older Enigma2 builds (VTi on the Vu+ 4K boxes)
// only load 8-bit RGBA (and palette) PNGs reliably; anything else ends in
// "pixmap file … not found!" for skins or a missing picture in the plugin.
package pngutil

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
)

// Encode writes img as PNG: pictures with transparency the usual way,
// opaque ones as 8-bit RGBA instead of RGB.
func Encode(w io.Writer, img image.Image) error {
	if o, ok := img.(interface{ Opaque() bool }); ok && !o.Opaque() {
		return (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(w, img)
	}
	return EncodeRGBA(w, img)
}

// EncodeRGBA writes an 8-bit RGBA PNG (colour type 6), whatever the pixels.
func EncodeRGBA(w io.Writer, img image.Image) error {
	b := img.Bounds()
	var idat bytes.Buffer
	zw, err := zlib.NewWriterLevel(&idat, zlib.BestCompression)
	if err != nil {
		return err
	}
	row := make([]byte, 1+4*b.Dx()) // filter byte 0 (None) + pixels
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			copy(row[1+4*(x-b.Min.X):], []byte{c.R, c.G, c.B, c.A})
		}
		if _, err := zw.Write(row); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(b.Dx()))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(b.Dy()))
	ihdr[8], ihdr[9] = 8, 6 // bit depth, colour type RGBA; compression, filter, interlace 0
	if _, err := w.Write([]byte("\x89PNG\r\n\x1a\n")); err != nil {
		return err
	}
	for _, c := range []struct {
		typ  string
		data []byte
	}{{"IHDR", ihdr}, {"IDAT", idat.Bytes()}, {"IEND", nil}} {
		var head [8]byte
		binary.BigEndian.PutUint32(head[:4], uint32(len(c.data)))
		copy(head[4:], c.typ)
		crc := crc32.NewIEEE()
		crc.Write(head[4:])
		crc.Write(c.data)
		var sum [4]byte
		binary.BigEndian.PutUint32(sum[:], crc.Sum32())
		for _, part := range [][]byte{head[:], c.data, sum[:]} {
			if _, err := w.Write(part); err != nil {
				return err
			}
		}
	}
	return nil
}

// Header reports bit depth and colour type of a PNG (0, 0 if it is none).
func Header(data []byte) (depth, colorType byte) {
	if len(data) < 26 || string(data[:8]) != "\x89PNG\r\n\x1a\n" || string(data[12:16]) != "IHDR" {
		return 0, 0
	}
	return data[24], data[25]
}
