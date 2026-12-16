package attachments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func TestPrepareAndStore(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3000, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 3000; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 40, B: 40, A: 255})
		}
	}
	var src bytes.Buffer
	if err := png.Encode(&src, img); err != nil {
		t.Fatal(err)
	}
	data, w, h, err := Prepare(src.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if w != MaxSide || h != 683 {
		t.Fatalf("size = %dx%d", w, h)
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output is not an image: %v", err)
	}
	if decoded.Bounds().Dx() != w {
		t.Fatalf("decoded width = %d", decoded.Bounds().Dx())
	}

	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc, err := New(st, filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := svc.Add(ctx, "photo.png", "image/jpeg", data, w, h)
	if err != nil {
		t.Fatal(err)
	}
	got, blob, err := svc.Get(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sha256 != a.Sha256 || len(blob) != len(data) {
		t.Fatal("round trip mismatch")
	}

	sum := sha256.Sum256(data)
	if err := svc.PutBlob(hex.EncodeToString(sum[:]), data); err != nil {
		t.Fatalf("matching PutBlob failed: %v", err)
	}
	if err := svc.PutBlob(hex.EncodeToString(sum[:]), []byte("tampered")); err == nil || !strings.Contains(err.Error(), "content hash") {
		t.Fatalf("mismatched PutBlob error = %v", err)
	}
}
