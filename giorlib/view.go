package giorlib

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

type Input struct {
	Text   string
	Images []string
}

func (in Input) record() (Record, error) {
	r := Record{Role: "user", Text: in.Text}
	if in.Text == "" && len(in.Images) == 0 {
		return r, fmt.Errorf("empty input")
	}
	for _, s := range in.Images {
		i, e := validateImage(s)
		if e != nil {
			return r, e
		}
		r.Images = append(r.Images, i)
	}
	return r, nil
}
func validateImage(data string) (Image, error) {
	const maxBytes, maxSide = 2 << 20, 2800
	if len(data) > base64.StdEncoding.EncodedLen(maxBytes) {
		return Image{}, fmt.Errorf("image exceeds 2 MiB")
	}
	b, err := base64.StdEncoding.DecodeString(data)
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
	if _, _, err = image.Decode(bytes.NewReader(b)); err != nil {
		return Image{}, err
	}
	return Image{MIME: "image/" + format, Data: base64.StdEncoding.EncodeToString(b)}, nil
}
