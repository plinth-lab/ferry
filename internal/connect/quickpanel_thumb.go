package connect

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const quickThumbMaxWidth = 480

var (
	thumbMuMapMu sync.Mutex
	thumbMuMap   = make(map[string]*sync.Mutex)
)

func lockThumbID(id string) func() {
	thumbMuMapMu.Lock()
	mu, ok := thumbMuMap[id]
	if !ok {
		mu = &sync.Mutex{}
		thumbMuMap[id] = mu
	}
	thumbMuMapMu.Unlock()
	mu.Lock()
	return func() { mu.Unlock() }
}

// buildQuickThumbnail downscales PNG/JPEG image bytes into a compact ~480px wide JPEG thumbnail
// using direct pixel buffer indexing when possible so QuickPanel cards load in ~10-25ms.
func buildQuickThumbnail(raw []byte) []byte {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}

	dw, dh := sw, sh
	if sw > quickThumbMaxWidth {
		dw = quickThumbMaxWidth
		dh = (sh * dw) / sw
		if dh < 1 {
			dh = 1
		}
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if dw == sw && dh == sh {
		draw.Draw(dst, dst.Bounds(), src, sb.Min, draw.Src)
	} else {
		xMap := make([]int, dw)
		for x := 0; x < dw; x++ {
			sx := int((float64(x) + 0.5) * float64(sw) / float64(dw))
			if sx >= sw {
				sx = sw - 1
			}
			xMap[x] = sx
		}
		switch s := src.(type) {
		case *image.NRGBA:
			for y := 0; y < dh; y++ {
				sy := int((float64(y) + 0.5) * float64(sh) / float64(dh))
				if sy >= sh {
					sy = sh - 1
				}
				srcRow := (sy + sb.Min.Y - s.Rect.Min.Y) * s.Stride
				dstRow := y * dst.Stride
				for x := 0; x < dw; x++ {
					so := srcRow + (xMap[x]+sb.Min.X-s.Rect.Min.X)*4
					do := dstRow + x*4
					dst.Pix[do] = s.Pix[so]
					dst.Pix[do+1] = s.Pix[so+1]
					dst.Pix[do+2] = s.Pix[so+2]
					dst.Pix[do+3] = s.Pix[so+3]
				}
			}
		case *image.RGBA:
			for y := 0; y < dh; y++ {
				sy := int((float64(y) + 0.5) * float64(sh) / float64(dh))
				if sy >= sh {
					sy = sh - 1
				}
				srcRow := (sy + sb.Min.Y - s.Rect.Min.Y) * s.Stride
				dstRow := y * dst.Stride
				for x := 0; x < dw; x++ {
					so := srcRow + (xMap[x]+sb.Min.X-s.Rect.Min.X)*4
					do := dstRow + x*4
					dst.Pix[do] = s.Pix[so]
					dst.Pix[do+1] = s.Pix[so+1]
					dst.Pix[do+2] = s.Pix[so+2]
					dst.Pix[do+3] = s.Pix[so+3]
				}
			}
		default:
			for y := 0; y < dh; y++ {
				sy := sb.Min.Y + int((float64(y)+0.5)*float64(sh)/float64(dh))
				if sy >= sb.Max.Y {
					sy = sb.Max.Y - 1
				}
				for x := 0; x < dw; x++ {
					dst.Set(x, y, src.At(sb.Min.X+xMap[x], sy))
				}
			}
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 78}); err != nil {
		return nil
	}
	if buf.Len() >= len(raw) {
		return nil
	}
	return buf.Bytes()
}

// QuickThumbPath returns a cached JPEG thumbnail path for imageID, generating it once with per-ID locking.
func (m *Manager) QuickThumbPath(imageID string) (path string, contentType string) {
	fullPath := m.QuickImagePath(imageID)
	if fullPath == "" {
		return "", ""
	}
	clean := filepath.Base(strings.TrimSuffix(strings.TrimSpace(imageID), ".png"))
	thumbPath := filepath.Join(m.quickImagesDir(), clean+"_thumb.jpg")
	if _, err := os.Stat(thumbPath); err == nil {
		return thumbPath, "image/jpeg"
	}

	unlock := lockThumbID(clean)
	defer unlock()
	if _, err := os.Stat(thumbPath); err == nil {
		return thumbPath, "image/jpeg"
	}

	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return "", ""
	}
	if thumb := buildQuickThumbnail(raw); len(thumb) > 0 {
		tmp := thumbPath + ".tmp"
		if os.WriteFile(tmp, thumb, 0o600) == nil {
			chownToOwner(tmp, m.owner)
			_ = os.Rename(tmp, thumbPath)
			chownToOwner(thumbPath, m.owner)
			return thumbPath, "image/jpeg"
		}
	}
	return fullPath, "image/png"
}
