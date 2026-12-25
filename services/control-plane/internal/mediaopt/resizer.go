package mediaopt

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"sync"
	"time"
)

const (
	MaxImageDimension = 4096
	MaxImagePixels    = 16_777_216
)

var (
	ErrImageTooLarge     = errors.New("image dimensions exceed maximum safe limit (4096x4096)")
	ErrUnsupportedFormat = errors.New("unsupported image format; expected PNG or JPEG")
)

// TransformOptions controls how an image is resized and encoded.
type TransformOptions struct {
	Width   int
	Height  int
	Quality int
	Format  string // "auto" | "jpeg" | "png" | "webp"
	Fit     string // "scale-down" | "contain" | "cover"
}

// TransformResult holds the optimized image bytes and metadata.
type TransformResult struct {
	Bytes            []byte
	ContentType      string
	OutputFormat     string
	ETag             string
	OriginalBytes    int64
	TransformedBytes int64
	Width            int
	Height           int
	CacheStatus      string // "HIT" | "MISS"
}

// TransformImage decodes PNG/JPEG bytes, validates safe dimensions, resizes with bilinear
// interpolation according to Fit mode, and re-encodes to the requested format & quality.
func TransformImage(srcBytes []byte, opts TransformOptions) (TransformResult, error) {
	if len(srcBytes) == 0 {
		return TransformResult{}, ErrUnsupportedFormat
	}
	cfg, srcFormat, err := image.DecodeConfig(bytes.NewReader(srcBytes))
	if err != nil {
		return TransformResult{}, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImageDimension || cfg.Height > MaxImageDimension || int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return TransformResult{}, ErrImageTooLarge
	}

	img, _, err := image.Decode(bytes.NewReader(srcBytes))
	if err != nil {
		return TransformResult{}, fmt.Errorf("%w: %v", ErrUnsupportedFormat, err)
	}

	q := opts.Quality
	if q < 1 {
		q = 80
	}
	if q > 100 {
		q = 100
	}

	fit := opts.Fit
	if fit != "cover" && fit != "contain" && fit != "scale-down" {
		fit = "scale-down"
	}

	reqW, reqH := opts.Width, opts.Height
	if reqW > MaxImageDimension {
		reqW = MaxImageDimension
	}
	if reqH > MaxImageDimension {
		reqH = MaxImageDimension
	}

	resized := resizeWithFit(img, reqW, reqH, fit)
	b := resized.Bounds()

	outFmt := opts.Format
	switch outFmt {
	case "png":
		outFmt = "png"
	case "jpeg", "jpg":
		outFmt = "jpeg"
	default:
		// "auto" or "webp": prefer JPEG for smaller payload unless source PNG has alpha transparency.
		if srcFormat == "png" && hasTransparency(resized) {
			outFmt = "png"
		} else {
			outFmt = "jpeg"
		}
	}

	var buf bytes.Buffer
	contentType := "image/jpeg"
	if outFmt == "png" {
		contentType = "image/png"
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, resized); err != nil {
			return TransformResult{}, err
		}
	} else {
		if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: q}); err != nil {
			return TransformResult{}, err
		}
	}

	outBytes := buf.Bytes()
	sum := sha256.Sum256(outBytes)
	etag := fmt.Sprintf("%q", hex.EncodeToString(sum[:12]))

	return TransformResult{
		Bytes:            outBytes,
		ContentType:      contentType,
		OutputFormat:     outFmt,
		ETag:             etag,
		OriginalBytes:    int64(len(srcBytes)),
		TransformedBytes: int64(len(outBytes)),
		Width:            b.Dx(),
		Height:           b.Dy(),
		CacheStatus:      "MISS",
	}, nil
}

func resizeWithFit(src image.Image, reqW, reqH int, fit string) image.Image {
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	if (reqW <= 0 && reqH <= 0) || srcW == 0 || srcH == 0 {
		return src
	}

	if fit == "cover" && reqW > 0 && reqH > 0 {
		scale := math.Max(float64(reqW)/float64(srcW), float64(reqH)/float64(srcH))
		cropW := int(math.Round(float64(reqW) / scale))
		cropH := int(math.Round(float64(reqH) / scale))
		if cropW > srcW {
			cropW = srcW
		}
		if cropH > srcH {
			cropH = srcH
		}
		offX := sb.Min.X + (srcW-cropW)/2
		offY := sb.Min.Y + (srcH-cropH)/2
		return bilinearResize(src, image.Rect(offX, offY, offX+cropW, offY+cropH), reqW, reqH)
	}

	dstW, dstH := reqW, reqH
	if dstW > 0 && dstH <= 0 {
		dstH = int(math.Round(float64(srcH) * float64(dstW) / float64(srcW)))
	} else if dstH > 0 && dstW <= 0 {
		dstW = int(math.Round(float64(srcW) * float64(dstH) / float64(srcH)))
	} else if dstW > 0 && dstH > 0 {
		scale := math.Min(float64(dstW)/float64(srcW), float64(dstH)/float64(srcH))
		dstW = int(math.Round(float64(srcW) * scale))
		dstH = int(math.Round(float64(srcH) * scale))
	}

	if fit == "scale-down" && dstW >= srcW && dstH >= srcH {
		return src
	}
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	return bilinearResize(src, sb, dstW, dstH)
}

func bilinearResize(src image.Image, srcRect image.Rectangle, dstW, dstH int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	srcW := srcRect.Dx()
	srcH := srcRect.Dy()
	if srcW <= 0 || srcH <= 0 {
		return dst
	}

	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y0 >= srcH {
			y0 = srcH - 1
		}
		if y1 >= srcH {
			y1 = srcH - 1
		}
		fy := sy - float64(y0)
		if fy < 0 {
			fy = 0
		}

		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*xRatio - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x0 >= srcW {
				x0 = srcW - 1
			}
			if x1 >= srcW {
				x1 = srcW - 1
			}
			fx := sx - float64(x0)
			if fx < 0 {
				fx = 0
			}

			c00 := color.NRGBAModel.Convert(src.At(srcRect.Min.X+x0, srcRect.Min.Y+y0)).(color.NRGBA)
			c10 := color.NRGBAModel.Convert(src.At(srcRect.Min.X+x1, srcRect.Min.Y+y0)).(color.NRGBA)
			c01 := color.NRGBAModel.Convert(src.At(srcRect.Min.X+x0, srcRect.Min.Y+y1)).(color.NRGBA)
			c11 := color.NRGBAModel.Convert(src.At(srcRect.Min.X+x1, srcRect.Min.Y+y1)).(color.NRGBA)

			r := bilerp(c00.R, c10.R, c01.R, c11.R, fx, fy)
			g := bilerp(c00.G, c10.G, c01.G, c11.G, fx, fy)
			bl := bilerp(c00.B, c10.B, c01.B, c11.B, fx, fy)
			a := bilerp(c00.A, c10.A, c01.A, c11.A, fx, fy)

			dst.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: bl, A: a})
		}
	}
	return dst
}

func bilerp(c00, c10, c01, c11 uint8, fx, fy float64) uint8 {
	top := float64(c00)*(1-fx) + float64(c10)*fx
	bot := float64(c01)*(1-fx) + float64(c11)*fx
	v := top*(1-fy) + bot*fy
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func hasTransparency(img image.Image) bool {
	b := img.Bounds()
	stepX := max(1, b.Dx()/32)
	stepY := max(1, b.Dy()/32)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			_, _, _, a := img.At(x, y).RGBA()
			if a < 0xffff {
				return true
			}
		}
	}
	return false
}

// TransformCache is a thread-safe in-memory LRU+TTL cache for optimized image responses.
type TransformCache struct {
	mu      sync.Mutex
	maxSize int
	entries map[string]*list.Element
	order   *list.List
}

type cacheEntry struct {
	key       string
	result    TransformResult
	expiresAt time.Time
}

func NewTransformCache(maxEntries int) *TransformCache {
	if maxEntries <= 0 {
		maxEntries = 256
	}
	return &TransformCache{
		maxSize: maxEntries,
		entries: make(map[string]*list.Element, maxEntries),
		order:   list.New(),
	}
}

func (c *TransformCache) Get(key string) (TransformResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return TransformResult{}, false
	}
	entry := el.Value.(*cacheEntry)
	if time.Now().UTC().After(entry.expiresAt) {
		c.order.Remove(el)
		delete(c.entries, key)
		return TransformResult{}, false
	}
	c.order.MoveToFront(el)
	res := entry.result
	res.CacheStatus = "HIT"
	return res, true
}

func (c *TransformCache) Put(key string, res TransformResult, ttl time.Duration) {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		entry := el.Value.(*cacheEntry)
		entry.result = res
		entry.expiresAt = time.Now().UTC().Add(ttl)
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(&cacheEntry{
		key:       key,
		result:    res,
		expiresAt: time.Now().UTC().Add(ttl),
	})
	c.entries[key] = el
	for c.order.Len() > c.maxSize {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*cacheEntry).key)
	}
}

// InvalidatePrefix removes cached transforms for a specific object after a fresh upload.
func (c *TransformCache) InvalidateObject(projectID, bucket, key string) {
	prefix := fmt.Sprintf("%s|%s|%s|", projectID, bucket, key)
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, el := range c.entries {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			c.order.Remove(el)
			delete(c.entries, k)
		}
	}
}
