// Package thumbs generates thumbnails on demand and caches them outside the
// data root. Images are decoded in pure Go; video frames, audio cover art and
// HEIC images go through ffmpeg when it is installed.
package thumbs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	_ "image/gif"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// ErrUnsupported means no thumbnail can be made for this file.
var ErrUnsupported = errors.New("no thumbnail for this file type")

// Sizes are the thumbnail edge lengths that are generated; requests are
// rounded up to the next one.
var Sizes = []int{64, 128, 256, 512, 1024}

// MaxPixels limits decoded image size (memory guard for small containers).
const MaxPixels = 100_000_000

type Generator struct {
	cacheDir string
	ffmpeg   string
	sem      chan struct{}
}

// New creates a generator. ffmpegPath may be "" (look up in PATH) or "off".
func New(cacheDir, ffmpegPath string) *Generator {
	g := &Generator{cacheDir: cacheDir, sem: make(chan struct{}, 2)}
	switch ffmpegPath {
	case "off":
	case "":
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			g.ffmpeg = p
		}
	default:
		g.ffmpeg = ffmpegPath
	}
	return g
}

// FFmpeg returns the ffmpeg path in use ("" if none).
func (g *Generator) FFmpeg() string { return g.ffmpeg }

// RoundSize maps a requested size to one of Sizes.
func RoundSize(n int) int {
	if n <= 0 {
		return 256
	}
	for _, s := range Sizes {
		if n <= s {
			return s
		}
	}
	return Sizes[len(Sizes)-1]
}

type kind int

const (
	kindNone kind = iota
	kindImage
	kindFFImage // image formats Go can't decode (HEIC/AVIF)
	kindVideo
	kindAudio
)

func kindOf(name string) kind {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return kindImage
	case ".heic", ".heif", ".avif":
		return kindFFImage
	case ".mp4", ".m4v", ".mov", ".mkv", ".webm", ".avi", ".3gp", ".wmv", ".flv", ".mpg", ".mpeg", ".ts", ".mts", ".m2ts":
		return kindVideo
	case ".mp3", ".m4a", ".flac", ".ogg", ".opus":
		return kindAudio
	}
	return kindNone
}

// Supported reports whether a thumbnail may be available for name.
func (g *Generator) Supported(name string) bool {
	switch kindOf(name) {
	case kindImage:
		return true
	case kindFFImage, kindVideo, kindAudio:
		return g.ffmpeg != ""
	}
	return false
}

// Get returns an open cached JPEG thumbnail for the file rel inside root,
// generating it if needed. The caller closes the file.
func (g *Generator) Get(ctx context.Context, root *os.Root, rel string, fi fs.FileInfo, size int) (*os.File, error) {
	if !fi.Mode().IsRegular() || !g.Supported(fi.Name()) {
		return nil, ErrUnsupported
	}
	size = RoundSize(size)
	// The key covers the file's real identity (device+inode via the data root
	// name is not portable), its path, size and mtime.
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%d", root.Name(), rel, fi.Size(), fi.ModTime().UnixNano(), size)
	sum := sha256.Sum256([]byte(key))
	name := hex.EncodeToString(sum[:])
	dir := filepath.Join(g.cacheDir, name[:2])
	out := filepath.Join(dir, name+".jpg")
	fail := filepath.Join(dir, name+".fail")
	if f, err := os.Open(out); err == nil {
		return f, nil
	}
	if _, err := os.Stat(fail); err == nil {
		return nil, ErrUnsupported
	}
	select {
	case g.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-g.sem }()
	if f, err := os.Open(out); err == nil { // made while we waited
		return f, nil
	}
	data, err := g.generate(ctx, root, rel, fi.Name(), size)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	if err != nil {
		if ctx.Err() == nil {
			os.WriteFile(fail, []byte(err.Error()), 0o640)
		}
		return nil, ErrUnsupported
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return nil, err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, err
	}
	tmp.Close()
	if err := os.Rename(tmp.Name(), out); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return os.Open(out)
}

func (g *Generator) generate(ctx context.Context, root *os.Root, rel, name string, size int) ([]byte, error) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	switch kindOf(name) {
	case kindImage:
		data, err := imageThumb(f, size)
		if err != nil && g.ffmpeg != "" {
			f.Seek(0, io.SeekStart)
			return g.ffmpegThumb(ctx, f, size, "")
		}
		return data, err
	case kindVideo:
		data, err := g.ffmpegThumb(ctx, f, size, "3")
		if err != nil || len(data) == 0 {
			f.Seek(0, io.SeekStart)
			data, err = g.ffmpegThumb(ctx, f, size, "0")
		}
		return data, err
	case kindFFImage, kindAudio:
		return g.ffmpegThumb(ctx, f, size, "")
	}
	return nil, ErrUnsupported
}

func imageThumb(f *os.File, size int) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, errors.New("image too large")
	}
	orientation := 1
	if format == "jpeg" {
		f.Seek(0, io.SeekStart)
		orientation = jpegOrientation(f)
	}
	f.Seek(0, io.SeekStart)
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	dst := scale(src, size)
	dst = orient(dst, orientation)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// scale fits src into size×size, flattening transparency onto white.
func scale(src image.Image, size int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > size || h > size {
		if w >= h {
			h = max(1, h*size/w)
			w = size
		} else {
			w = max(1, w*size/h)
			h = size
		}
	}
	// Fast pre-shrink for big images, then a good kernel for the last step.
	if b.Dx() > 4*w && b.Dy() > 4*h {
		mid := image.NewRGBA(image.Rect(0, 0, w*2, h*2))
		draw.ApproxBiLinear.Scale(mid, mid.Bounds(), src, b, draw.Src, nil)
		src, b = mid, mid.Bounds()
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

// ffmpegFormats are the demuxers ffmpeg may use for thumbnails. "mov" also
// covers MP4, M4A, 3GP, HEIC and AVIF.
const ffmpegFormats = "mov,mp4,m4a,3gp,matroska,webm,avi,asf,flv,mpeg,mpegts,mpegvideo,mp3,ogg,flac,aac,wav"

// ffmpegThumb pipes the already-open file to ffmpeg as /dev/fd/3, so ffmpeg
// never resolves a path inside the data root by itself.
func (g *Generator) ffmpegThumb(ctx context.Context, f *os.File, size int, seek string) ([]byte, error) {
	if g.ffmpeg == "" {
		return nil, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Only real media containers, read only from the file we hand over: no
	// playlists (hls, concat), image sequences or network protocols, which a
	// crafted upload could otherwise use to make ffmpeg open other files or URLs.
	args := []string{"-nostdin", "-v", "error", "-format_whitelist", ffmpegFormats, "-protocol_whitelist", "file"}
	if seek != "" {
		args = append(args, "-ss", seek)
	}
	args = append(args, "-i", "/dev/fd/3", "-frames:v", "1", "-an",
		"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", size, size),
		"-f", "image2pipe", "-c:v", "mjpeg", "-q:v", "5", "pipe:1")
	cmd := exec.CommandContext(ctx, g.ffmpeg, args...)
	cmd.ExtraFiles = []*os.File{f}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	if out.Len() == 0 {
		return nil, errors.New("ffmpeg produced no frame")
	}
	return out.Bytes(), nil
}
