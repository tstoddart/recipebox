package recipes

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/image/draw"
)

func SaveAndOptimizeImage(imageBytes []byte, recipeID, imagesDir string) (string, error) {
	if len(imageBytes) == 0 {
		return "", fmt.Errorf("empty image bytes")
	}

	src, _, err := image.Decode(bytes.NewReader(imageBytes))
	if err != nil {
		return "", fmt.Errorf("decoding image: %w", err)
	}

	bounds := src.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	maxDim := 1200
	var finalImg image.Image = src

	if width > maxDim || height > maxDim {
		var newW, newH int
		if width > height {
			newW = maxDim
			newH = int(float64(height) * float64(maxDim) / float64(width))
		} else {
			newH = maxDim
			newW = int(float64(width) * float64(maxDim) / float64(height))
		}

		dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
		finalImg = dst
	}

	timestamp := time.Now().UTC().Format("20060102150405")
	filename := fmt.Sprintf("%s_%s.jpg", Slugify(recipeID), timestamp)
	targetPath := filepath.Join(imagesDir, filename)

	out, err := os.Create(targetPath)
	if err != nil {
		return "", fmt.Errorf("creating image file: %w", err)
	}
	defer out.Close()

	opts := &jpeg.Options{Quality: 82}
	if err := jpeg.Encode(out, finalImg, opts); err != nil {
		return "", fmt.Errorf("encoding jpeg: %w", err)
	}

	return filename, nil
}
