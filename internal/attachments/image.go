package attachments

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxSide is the longest side an image keeps when stored.
const MaxSide = 2048

var ErrTooLarge = errors.New("image is larger than 20 MB")

// Prepare decodes an image, scales it down to MaxSide, flattens transparency
// onto white, and encodes it as JPEG. It returns the encoded bytes and size.
func Prepare(data []byte) ([]byte, int, int, error) {
	if len(data) > 20<<20 {
		return nil, 0, 0, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, errors.New("image has no pixels")
	}
	scale := 1.0
	if w > MaxSide || h > MaxSide {
		scale = float64(MaxSide) / float64(max(w, h))
	}
	nw, nh := max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, xdraw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), nw, nh, nil
}
