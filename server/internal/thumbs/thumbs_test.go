package thumbs

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestImageThumbAndCache(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	os.Mkdir(data, 0o755)
	img := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for x := 0; x < 800; x++ {
		img.Set(x, 10, color.RGBA{255, 0, 0, 255})
	}
	f, _ := os.Create(filepath.Join(data, "wide.png"))
	png.Encode(f, img)
	f.Close()
	os.WriteFile(filepath.Join(data, "notes.txt"), []byte("x"), 0o644)

	root, err := os.OpenRoot(data)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	g := New(filepath.Join(dir, "cache"), "off")
	fi, _ := root.Stat("wide.png")
	out, err := g.Get(context.Background(), root, "wide.png", fi, 200)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(out)
	out.Close()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 256 || cfg.Height != 128 {
		t.Fatalf("thumb %dx%d, want 256x128", cfg.Width, cfg.Height)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "cache", "*", "*.jpg"))
	if len(matches) != 1 {
		t.Fatalf("cache files %v", matches)
	}
	fi, _ = root.Stat("notes.txt")
	if _, err := g.Get(context.Background(), root, "notes.txt", fi, 128); err != ErrUnsupported {
		t.Fatalf("txt thumb err = %v", err)
	}
}

func TestOrientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	// 6 = rotate 90° clockwise: top-left goes to top-right.
	dst := orient(src, 6)
	if b := dst.Bounds(); b.Dx() != 2 || b.Dy() != 4 {
		t.Fatalf("bounds %v", b)
	}
	if r, _, _, _ := dst.At(1, 0).RGBA(); r>>8 != 255 {
		t.Fatal("pixel not moved to top-right")
	}
}

func TestVideoThumb(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	os.Mkdir(data, 0o755)
	cmd := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=duration=2:size=320x240:rate=10",
		"-pix_fmt", "yuv420p", filepath.Join(data, "clip.mp4"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot make test video: %v %s", err, out)
	}
	root, _ := os.OpenRoot(data)
	defer root.Close()
	g := New(filepath.Join(dir, "cache"), ff)
	fi, _ := root.Stat("clip.mp4")
	out, err := g.Get(context.Background(), root, "clip.mp4", fi, 128)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	cfg, err := jpeg.DecodeConfig(out)
	if err != nil || cfg.Width != 128 {
		t.Fatalf("video thumb %+v %v", cfg, err)
	}
}
