// Package avatar turns an uploaded picture into a profile picture. Uploads are
// not trusted: nothing of the original file is stored, only pixels that were
// decoded and encoded again.
package avatar

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
)

const (
	// MaxFileSize is the largest accepted upload (5 MB). Keep it in sync with
	// frontend/src/components/UserProfile.jsx.
	MaxFileSize = 5 << 20
	// maxPixels limits the memory for decoding. A small file can claim to be a
	// huge picture.
	maxPixels = 25_000_000
	// Size is the width and height of a stored avatar.
	Size = 256
)

var (
	ErrNotAnImage = errors.New("the file is not a JPEG or PNG picture")
	ErrTooLarge   = fmt.Errorf("the picture has more than %d megapixels", maxPixels/1_000_000)
)

// decoding lets two pictures at a time into memory.
var decoding = make(chan struct{}, 2)

// Convert returns the middle square of a JPEG or PNG picture as a Size x Size
// JPEG. The type is read from the content, never from the file name.
func Convert(data []byte) ([]byte, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 {
		return nil, ErrNotAnImage
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return nil, ErrTooLarge
	}

	decoding <- struct{}{}
	defer func() { <-decoding }()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotAnImage
	}

	square := shrink(img)
	if format == "jpeg" {
		square = turnUpright(square, jpegOrientation(data))
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, square, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Save writes the avatar in one step, so that nobody is served half a file.
func Save(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

// shrink scales the middle square of img to Size x Size, on a white background.
// Each pixel is the average of up to 8 x 8 evenly spread samples.
func shrink(img image.Image) *image.RGBA {
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	left, top := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	samples := min(max(side/Size, 1), 8)
	steps := Size * samples

	out := image.NewRGBA(image.Rect(0, 0, Size, Size))
	for y := range Size {
		for x := range Size {
			var red, green, blue uint32
			for sy := range samples {
				for sx := range samples {
					// The middle of the sample's own area in the source.
					px := left + (2*(x*samples+sx)+1)*side/(2*steps)
					py := top + (2*(y*samples+sy)+1)*side/(2*steps)
					r, g, b, a := img.At(px, py).RGBA()
					red += (r + 0xffff - a) >> 8
					green += (g + 0xffff - a) >> 8
					blue += (b + 0xffff - a) >> 8
				}
			}
			n := uint32(samples * samples)
			out.SetRGBA(x, y, color.RGBA{uint8(red / n), uint8(green / n), uint8(blue / n), 255})
		}
	}
	return out
}

// turnUpright applies an EXIF orientation. Phones store photos the way the
// sensor was held and only note the rotation in the metadata, which is dropped.
func turnUpright(img *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return img
	}
	const last = Size - 1
	out := image.NewRGBA(img.Bounds())
	for y := range Size {
		for x := range Size {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx, sy = last-x, y
			case 3:
				sx, sy = last-x, last-y
			case 4:
				sx, sy = x, last-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, last-x
			case 7:
				sx, sy = last-y, last-x
			case 8:
				sx, sy = last-y, x
			}
			out.SetRGBA(x, y, img.RGBAAt(sx, sy))
		}
	}
	return out
}

// jpegOrientation returns the EXIF orientation (1 to 8), or 1 when there is none.
func jpegOrientation(data []byte) int {
	// Walk the segments that come before the picture itself.
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xff; {
		marker := data[pos+1]
		length := int(binary.BigEndian.Uint16(data[pos+2:]))
		end := pos + 2 + length
		if marker == 0xda || length < 2 || end > len(data) {
			break
		}
		if segment := data[pos+4 : end]; marker == 0xe1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			return exifOrientation(segment[6:])
		}
		pos = end
	}
	return 1
}

// exifOrientation looks up tag 0x0112 in the first directory of a TIFF header.
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if tiff[0] == 'I' {
		order = binary.LittleEndian
	}
	start := int64(order.Uint32(tiff[4:]))
	if start+2 > int64(len(tiff)) {
		return 1
	}
	entries := tiff[start+2:]
	for range order.Uint16(tiff[start:]) {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x0112 {
			if value := int(order.Uint16(entries[8:])); value >= 1 && value <= 8 {
				return value
			}
			break
		}
		entries = entries[12:]
	}
	return 1
}
