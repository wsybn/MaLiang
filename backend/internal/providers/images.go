package providers

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

func splitDataURL(url string) (string, []byte, error) {
	header, encoded, ok := strings.Cut(url, ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
		return "", nil, fmt.Errorf("invalid base64 media URL")
	}
	b, err := base64.StdEncoding.DecodeString(encoded)
	return strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64"), b, err
}
func resizeImage(img image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}
func fitPatches(url string, limit int) string {
	mime, b, err := splitDataURL(url)
	if err != nil {
		return url
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return url
	}
	patches := func(w, h int) int { return ((w + 31) / 32) * ((h + 31) / 32) }
	width, height := cfg.Width, cfg.Height
	if patches(width, height) <= limit {
		return url
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return url
	}
	scale := math.Sqrt(float64(limit) / float64(patches(width, height)))
	w, h := width, height
	for patches(w, h) > limit {
		w = max(1, int(float64(width)*scale))
		h = max(1, int(float64(height)*scale))
		scale *= 0.99
	}
	resized := resizeImage(img, w, h)
	var out bytes.Buffer
	if mime == "image/jpeg" {
		err = jpeg.Encode(&out, resized, &jpeg.Options{Quality: 75})
	} else {
		mime = "image/png"
		err = png.Encode(&out, resized)
	}
	if err != nil {
		return url
	}
	return Media{Bytes: out.Bytes(), MIME: mime}.DataURL()
}
func claudeImage(url string, limit int) (Object, error) {
	mime, b, err := splitDataURL(url)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if max(cfg.Width, cfg.Height) > limit || base64.StdEncoding.EncodedLen(len(b)) > 5*1024*1024 {
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if longest := max(cfg.Width, cfg.Height); longest > limit {
			img = resizeImage(img, max(1, cfg.Width*limit/longest), max(1, cfg.Height*limit/longest))
		}
		var out bytes.Buffer
		for quality := 95; quality >= 10; quality -= 5 {
			out.Reset()
			if err = jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
				return nil, err
			}
			if base64.StdEncoding.EncodedLen(out.Len()) <= 5*1024*1024 {
				break
			}
		}
		mime = "image/jpeg"
		b = out.Bytes()
	}
	return Object{"type": "image", "source": Object{"type": "base64", "media_type": mime, "data": base64.StdEncoding.EncodeToString(b)}}, nil
}
