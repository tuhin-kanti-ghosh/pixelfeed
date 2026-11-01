package media

import (
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/google/uuid"
)

const (
	maxDimension = 8000
	maxPixels    = 40_000_000
)

type Processor struct {
	dir      string
	maxBytes int64
}

type Images struct {
	DisplayPath string
	ThumbPath   string
}

func New(dir string, maxBytes int64) *Processor {
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	return &Processor{dir: dir, maxBytes: maxBytes}
}

func (p *Processor) ProcessPost(src io.ReadSeeker) (Images, error) {
	img, err := p.decode(src)
	if err != nil {
		return Images{}, err
	}

	id := uuid.NewString()
	displayRel := path.Join("posts", id+"_display.jpg")
	thumbRel := path.Join("posts", id+"_thumb.jpg")

	display := imaging.Fit(img, 1440, 1440, imaging.Lanczos)
	if err := p.save(displayRel, display); err != nil {
		return Images{}, err
	}
	thumb := imaging.Fill(img, 400, 400, imaging.Center, imaging.Lanczos)
	if err := p.save(thumbRel, thumb); err != nil {
		_ = p.Delete(displayRel)
		return Images{}, err
	}
	return Images{DisplayPath: displayRel, ThumbPath: thumbRel}, nil
}

func (p *Processor) ProcessAvatar(src io.ReadSeeker) (string, error) {
	img, err := p.decode(src)
	if err != nil {
		return "", err
	}
	rel := path.Join("avatars", uuid.NewString()+".jpg")
	avatar := imaging.Fill(img, 400, 400, imaging.Center, imaging.Lanczos)
	if err := p.save(rel, avatar); err != nil {
		return "", err
	}
	return rel, nil
}

func (p *Processor) decode(src io.ReadSeeker) (image.Image, error) {
	if p.maxBytes > 0 {
		size, err := src.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, fmt.Errorf("measure image: %w", err)
		}
		if size > p.maxBytes {
			return nil, fmt.Errorf("image is larger than %d bytes", p.maxBytes)
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return nil, fmt.Errorf("rewind image: %w", err)
		}
	}

	cfg, format, err := image.DecodeConfig(src)
	if err != nil {
		return nil, fmt.Errorf("decode image config: %w", err)
	}
	if format != "jpeg" && format != "png" {
		return nil, fmt.Errorf("unsupported image format %q", format)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errors.New("image has invalid dimensions")
	}
	if cfg.Width > maxDimension || cfg.Height > maxDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("image dimensions %dx%d are too large", cfg.Width, cfg.Height)
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind image: %w", err)
	}

	img, err := imaging.Decode(src, imaging.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	return img, nil
}

func (p *Processor) save(rel string, img image.Image) error {
	clean := path.Clean(rel)
	if clean == "." || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("invalid media path %q", rel)
	}
	full := filepath.Join(p.dir, filepath.FromSlash(clean))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("create media directory: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(full), "upload-*.jpg")
	if err != nil {
		return fmt.Errorf("create temporary image: %w", err)
	}
	tmpName := tmp.Name()
	tmp.Close()

	if err := imaging.Save(img, tmpName, imaging.JPEGQuality(85)); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("encode image: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("chmod image: %w", err)
	}
	f, err := os.Open(tmpName)
	if err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("open image for sync: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmpName)
		return fmt.Errorf("sync image: %w", err)
	}
	f.Close()
	if err := os.Rename(tmpName, full); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("rename image: %w", err)
	}
	return nil
}

func (p *Processor) Delete(paths ...string) error {
	for _, rel := range paths {
		if rel == "" {
			continue
		}
		clean := path.Clean(rel)
		if clean == "." || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("invalid media path %q", rel)
		}
		full := filepath.Join(p.dir, filepath.FromSlash(clean))
		inside, err := filepath.Rel(p.dir, full)
		if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("media path %q escapes media directory", rel)
		}
		if err := os.Remove(full); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
