package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

// 图片的内存: 手机照片常有 3000 万像素, 原图解码后一张就是 100 多 MB。
// 所以界面上从不保留原图:
//   - 列表中的缩略图缩小到 thumbEdge, 并缓存为小的 JPEG 文件, 之后启动直接读取;
//   - 查看大图、分享卡片时按 viewEdge 缩小, 只保留正在看的几张, 关闭后释放;
//   - 同时最多解码两张原图, 解码大图后把内存还给系统。

const (
	thumbEdge = 480  // 缩略图的长边
	viewEdge  = 2560 // 查看大图的长边
	keepViews = 4    // 最多保留几张大图
)

// decodeSlots 限制同时解码的原图数量, 避免几张大图一起解码时内存冲高。
var decodeSlots = make(chan struct{}, 2)

// decodeScaled 解码图片并按 EXIF 方向转正, 长边超过 maxEdge 时缩小。
func decodeScaled(data []byte, maxEdge int) (image.Image, error) {
	decodeSlots <- struct{}{}
	defer func() { <-decodeSlots }()
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	big := b.Dx()*b.Dy() > 8_000_000
	out := src
	if w, h := b.Dx(), b.Dy(); max(w, h) > maxEdge {
		scale := float64(maxEdge) / float64(max(w, h))
		dw, dh := max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
		dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
		xdraw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
		out = dst
	}
	out = orient(out, jpegOrientation(data))
	if big {
		src = nil
		debug.FreeOSMemory() // 原图的像素用完了, 还给系统
	}
	return out, nil
}

// ---------- EXIF 方向 ----------

// jpegOrientation 读取 JPEG 的 EXIF 方向(1~8), 没有时返回 1。
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(tiff[4:]))
	if off+2 > len(tiff) {
		return 1
	}
	n := int(bo.Uint16(tiff[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(tiff) {
			return 1
		}
		if bo.Uint16(tiff[e:]) == 0x0112 {
			if v := int(bo.Uint16(tiff[e+8:])); v >= 1 && v <= 8 {
				return v
			}
		}
	}
	return 1
}

// orient 把图片按 EXIF 方向转正。
func orient(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// ---------- 缩略图 ----------

type bitmapEntry struct {
	bmp     *ui.Bitmap
	loading bool
	used    time.Time
}

func (a *App) thumbPath(key string) string {
	return filepath.Join(a.store.Dir(), "thumbs", key+".jpg")
}

// loadThumb 返回图片的缩略图: 先读缓存的小图, 没有时从原图生成并缓存。
func (a *App) loadThumb(key string) image.Image {
	if data, err := os.ReadFile(a.thumbPath(key)); err == nil {
		if img, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
			return img
		}
	}
	data, ok := a.store.ReadMedia(neno.KindPic, key)
	if !ok {
		return nil
	}
	img, err := decodeScaled(data, thumbEdge)
	if err != nil {
		return nil
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}) == nil {
		os.MkdirAll(filepath.Dir(a.thumbPath(key)), 0o755)
		os.WriteFile(a.thumbPath(key), buf.Bytes(), 0o644)
	}
	return img
}

// noteBitmap 返回笔记图片的缩略图, 第一次时在后台读取。
func (a *App) noteBitmap(img neno.Image) *ui.Bitmap {
	return a.cachedBitmap(a.bitmaps, img.Key, func() image.Image { return a.loadThumb(img.Key) })
}

// viewBitmap 返回查看大图、分享卡片用的图片(长边不超过 viewEdge), 只保留最近用过的几张。
func (a *App) viewBitmap(img neno.Image) *ui.Bitmap {
	bmp := a.cachedBitmap(a.views, img.Key, func() image.Image {
		data, ok := a.store.ReadMedia(neno.KindPic, img.Key)
		if !ok {
			return nil
		}
		im, _ := decodeScaled(data, viewEdge)
		return im
	})
	a.trimViews()
	return bmp
}

// releaseViews 释放所有大图(关闭查看器时)。
func (a *App) releaseViews() {
	for k, e := range a.views {
		if !e.loading {
			delete(a.views, k)
		}
	}
}

func (a *App) trimViews() {
	for len(a.views) > keepViews {
		oldest := ""
		for k, e := range a.views {
			if e.loading {
				continue
			}
			if oldest == "" || e.used.Before(a.views[oldest].used) {
				oldest = k
			}
		}
		if oldest == "" {
			return
		}
		delete(a.views, oldest)
	}
}

func (a *App) cachedBitmap(cache map[string]*bitmapEntry, key string, load func() image.Image) *ui.Bitmap {
	e := cache[key]
	if e == nil {
		e = &bitmapEntry{loading: true}
		cache[key] = e
		go func() {
			img := load()
			var bmp *ui.Bitmap
			if img != nil {
				bmp = ui.NewBitmap(img)
			}
			a.post(func() {
				e.loading = false
				e.bmp = bmp
				if bmp == nil {
					// 图片可能还没有同步下来, 稍后再试
					delete(cache, key)
					a.bitmapRetry = time.Now().Add(5 * time.Second)
				}
			})
		}()
	}
	e.used = time.Now()
	return e.bmp
}

// decodePending 解码刚添加到编辑器的图片(还没有保存), 只保留缩略图大小。
func decodePending(data []byte) (*ui.Bitmap, error) {
	img, err := decodeScaled(data, viewEdge)
	if err != nil {
		return nil, err
	}
	return ui.NewBitmap(img), nil
}
