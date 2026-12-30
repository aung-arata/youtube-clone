package avatar

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

// picture returns a w x h image that is red where first(x, y) is true and blue elsewhere.
func picture(w, h int, first func(x, y int) bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := blue
			if first(x, y) {
				c = red
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// encodeJPEG writes a JPEG with an EXIF block that holds only the orientation.
func encodeJPEG(t *testing.T, img image.Image, order binary.AppendByteOrder, orientation uint16) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	header := "MM\x00\x2a"
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		header = "II\x2a\x00"
	}
	tiff := order.AppendUint32([]byte(header), 8)
	tiff = order.AppendUint16(tiff, 1)
	tiff = order.AppendUint16(tiff, 0x0112)
	tiff = order.AppendUint16(tiff, 3)
	tiff = order.AppendUint32(tiff, 1)
	tiff = order.AppendUint16(tiff, orientation)
	tiff = order.AppendUint16(tiff, 0)
	tiff = order.AppendUint32(tiff, 0)
	exif := append([]byte("Exif\x00\x00"), tiff...)

	out := []byte{0xff, 0xd8, 0xff, 0xe1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(exif)+2))
	out = append(out, exif...)
	return append(out, b.Bytes()[2:]...)
}

func convert(t *testing.T, data []byte) image.Image {
	t.Helper()
	out, err := Convert(data)
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader(out))
	if err != nil || format != "jpeg" || img.Bounds() != image.Rect(0, 0, Size, Size) {
		t.Fatalf("got %s %v %v, want a %d x %d jpeg", format, img, err, Size, Size)
	}
	return img
}

func isRed(img image.Image, x, y int) bool {
	r, _, b, _ := img.At(x, y).RGBA()
	return r > b
}

func TestConvert_KeepsTheMiddleSquare(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
	}{{"wide", 900, 300}, {"tall", 300, 900}, {"tiny", 3, 1}, {"large", 3000, 1000}} {
		// The outer thirds are blue and the middle third is red.
		side := min(c.w, c.h)
		img := convert(t, encodePNG(t, picture(c.w, c.h, func(x, y int) bool {
			return max(x, y) >= side && max(x, y) < 2*side
		})))
		for _, p := range [][2]int{{4, 4}, {Size - 5, 4}, {Size / 2, Size / 2}, {4, Size - 5}, {Size - 5, Size - 5}} {
			if c.name != "tiny" && !isRed(img, p[0], p[1]) {
				t.Errorf("%s: pixel %v is not from the middle", c.name, p)
			}
		}
	}
}

func TestConvert_TransparentBecomesWhite(t *testing.T) {
	r, g, b, _ := convert(t, encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 50, 50)))).At(100, 100).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("got %d %d %d, want white", r>>8, g>>8, b>>8)
	}
}

// The stored pixels are red in the top left quarter only. The orientation says
// which corner that is once the photo is upright.
func TestConvert_AppliesPhoneRotation(t *testing.T) {
	stored := picture(400, 400, func(x, y int) bool { return x < 200 && y < 200 })
	topLeft, topRight := [2]int{40, 40}, [2]int{Size - 40, 40}
	bottomLeft, bottomRight := [2]int{40, Size - 40}, [2]int{Size - 40, Size - 40}
	want := map[uint16][2]int{
		0: topLeft, 1: topLeft, 2: topRight, 3: bottomRight, 4: bottomLeft,
		5: topLeft, 6: topRight, 7: bottomRight, 8: bottomLeft, 9: topLeft,
	}
	for orientation, corner := range want {
		for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			img := convert(t, encodeJPEG(t, stored, order, orientation))
			for _, p := range [][2]int{topLeft, topRight, bottomLeft, bottomRight} {
				if isRed(img, p[0], p[1]) != (p == corner) {
					t.Errorf("orientation %d %v: red at %v is %v, want red only at %v", orientation, order, p, !(p == corner), corner)
				}
			}
		}
	}
}

func TestConvert_DropsEverythingButThePixels(t *testing.T) {
	secret := []byte("<script>alert(1)</script>")
	data := append(encodeJPEG(t, picture(50, 50, func(x, y int) bool { return true }), binary.BigEndian, 1), secret...)
	out, err := Convert(data)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, secret) || bytes.Contains(out, []byte("Exif")) {
		t.Error("data from the upload is still in the stored file")
	}
}

func TestConvert_Refuses(t *testing.T) {
	good := encodePNG(t, picture(50, 50, func(x, y int) bool { return true }))
	// 36 megapixels of one color, which compress to a few kilobytes.
	bomb := encodePNG(t, image.NewPaletted(image.Rect(0, 0, 6000, 6000), color.Palette{red}))
	for _, c := range []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, ErrNotAnImage},
		{"html", []byte("<html><script>alert(1)</script></html>"), ErrNotAnImage},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), ErrNotAnImage},
		{"gif", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), ErrNotAnImage},
		{"cut off", good[:len(good)/2], ErrNotAnImage},
		{"small file, huge picture", bomb, ErrTooLarge},
	} {
		if out, err := Convert(c.data); !errors.Is(err, c.want) || out != nil {
			t.Errorf("%s: got %d bytes and error %v, want %v", c.name, len(out), err, c.want)
		}
	}
}

func TestSave_ReplacesTheFileAndLeavesNothingElse(t *testing.T) {
	dir := t.TempDir() + "/new/avatars"
	for _, content := range []string{"one", "two"} {
		if err := Save(dir, "1.jpg", []byte(content)); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(dir + "/1.jpg"); err != nil || string(got) != content {
			t.Errorf("got %q %v, want %q", got, err, content)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("got %d files, want 1", len(entries))
	}
}

func FuzzJpegOrientation(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00MM\x00\x2a\xff\xff\xff\xff"))
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x12Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\xff\xff"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if o := jpegOrientation(data); o < 1 || o > 8 {
			t.Errorf("got %d", o)
		}
	})
}
