package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func jpegBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 200, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodeFile(t *testing.T, dir, rel string) (image.Image, []byte) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img, data
}

func assertNoFiles(t *testing.T, dir string) {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("files left behind: %v", files)
	}
}

func TestProcessPostJPEG(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 8<<20)
	images, err := p.ProcessPost(bytes.NewReader(jpegBytes(t, 2000, 1000)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(images.DisplayPath, "posts/") || !strings.HasSuffix(images.DisplayPath, "_display.jpg") {
		t.Fatalf("display path = %q", images.DisplayPath)
	}
	if !strings.HasPrefix(images.ThumbPath, "posts/") || !strings.HasSuffix(images.ThumbPath, "_thumb.jpg") {
		t.Fatalf("thumb path = %q", images.ThumbPath)
	}

	display, _ := decodeFile(t, dir, images.DisplayPath)
	if b := display.Bounds(); b.Dx() != 1440 || b.Dy() != 720 {
		t.Fatalf("display = %dx%d, want 1440x720", b.Dx(), b.Dy())
	}
	thumb, _ := decodeFile(t, dir, images.ThumbPath)
	if b := thumb.Bounds(); b.Dx() != 400 || b.Dy() != 400 {
		t.Fatalf("thumb = %dx%d, want 400x400", b.Dx(), b.Dy())
	}
}

func TestProcessPostPNG(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 8<<20)
	images, err := p.ProcessPost(bytes.NewReader(pngBytes(t, 800, 600)))
	if err != nil {
		t.Fatal(err)
	}
	_, data := decodeFile(t, dir, images.DisplayPath)
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Fatal("display output is not JPEG")
	}
	if b, _ := decodeFile(t, dir, images.ThumbPath); b.Bounds().Dx() != 400 || b.Bounds().Dy() != 400 {
		t.Fatalf("thumb bounds = %v", b.Bounds())
	}
}

func orientedJPEG(t *testing.T) []byte {
	t.Helper()
	base := jpegBytes(t, 2, 1)

	// APP1: FF E1, big-endian length, "Exif\0\0", little-endian TIFF header,
	// one IFD0 entry for orientation (0x0112, SHORT, count 1, value 6).
	payload := []byte("Exif\x00\x00")
	payload = append(payload, 'I', 'I', 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00)
	payload = append(payload, 0x01, 0x00)
	payload = append(payload, 0x12, 0x01, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00, 0x06, 0x00, 0x00, 0x00)
	payload = append(payload, 0x00, 0x00, 0x00, 0x00)

	segLen := len(payload) + 2
	app1 := []byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)}
	app1 = append(app1, payload...)
	out := make([]byte, 0, len(base)+len(app1))
	out = append(out, base[:2]...)
	out = append(out, app1...)
	out = append(out, base[2:]...)
	return out
}

func TestProcessPostOrientation(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 8<<20)
	images, err := p.ProcessPost(bytes.NewReader(orientedJPEG(t)))
	if err != nil {
		t.Fatal(err)
	}
	display, displayData := decodeFile(t, dir, images.DisplayPath)
	if b := display.Bounds(); b.Dx() != 1 || b.Dy() != 2 {
		t.Fatalf("oriented display = %dx%d, want 1x2", b.Dx(), b.Dy())
	}
	if bytes.Contains(displayData, []byte("Exif")) {
		t.Fatal("display still contains EXIF")
	}
	_, thumbData := decodeFile(t, dir, images.ThumbPath)
	if bytes.Contains(thumbData, []byte("Exif")) {
		t.Fatal("thumbnail still contains EXIF")
	}
}

func TestProcessPostRejectsText(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 8<<20)
	if _, err := p.ProcessPost(strings.NewReader("not an image")); err == nil {
		t.Fatal("want error")
	}
	assertNoFiles(t, dir)
}

func TestProcessPostRejectsGIF(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 8<<20)
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	if _, err := p.ProcessPost(bytes.NewReader(gif)); err == nil {
		t.Fatal("want error")
	}
	assertNoFiles(t, dir)
}

func TestProcessPostRejectsOversizeDimensions(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 8<<20)
	if _, err := p.ProcessPost(bytes.NewReader(pngBytes(t, 9000, 1))); err == nil {
		t.Fatal("want error")
	}
	assertNoFiles(t, dir)
}

func TestProcessPostRejectsOversizeFile(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 1024)
	if _, err := p.ProcessPost(bytes.NewReader(make([]byte, 2048))); err == nil {
		t.Fatal("want error")
	}
	assertNoFiles(t, dir)
}

func TestProcessAvatarSquare(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 8<<20)
	rel, err := p.ProcessAvatar(bytes.NewReader(jpegBytes(t, 800, 400)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rel, "avatars/") || !strings.HasSuffix(rel, ".jpg") {
		t.Fatalf("avatar path = %q", rel)
	}
	img, _ := decodeFile(t, dir, rel)
	if b := img.Bounds(); b.Dx() != 400 || b.Dy() != 400 {
		t.Fatalf("avatar = %dx%d, want 400x400", b.Dx(), b.Dy())
	}
}

func TestDeleteRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	mediaDir := filepath.Join(root, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := New(mediaDir, 8<<20)
	if err := p.Delete("../outside.txt"); err == nil {
		t.Fatal("want error")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("outside file was deleted")
	}
}

func TestDeleteIgnoresMissing(t *testing.T) {
	p := New(t.TempDir(), 8<<20)
	if err := p.Delete("posts/missing.jpg"); err != nil {
		t.Fatal(err)
	}
}
