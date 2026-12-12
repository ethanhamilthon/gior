package giorlib

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

func viewImage(path string) (Image, error) {
	const maxBytes, maxSide = 2 << 20, 2800
	f, err := os.Open(path)
	if err != nil {
		return Image{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Image{}, err
	}
	if info.Size() > maxBytes {
		return Image{}, fmt.Errorf("image is %d bytes; maximum is 2 MiB", info.Size())
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return Image{}, err
	}
	if len(b) > maxBytes {
		return Image{}, fmt.Errorf("image exceeds 2 MiB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return Image{}, fmt.Errorf("cannot read image dimensions: %w", err)
	}
	if max(cfg.Width, cfg.Height) > maxSide {
		return Image{}, fmt.Errorf("image is %dx%d; maximum is %d px per side", cfg.Width, cfg.Height, maxSide)
	}
	return Image{"image/" + format, base64.StdEncoding.EncodeToString(b)}, nil
}
