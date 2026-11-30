package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// withOrientation 在 JPEG 中插入只含方向标签的 EXIF 段。
func withOrientation(jpg []byte, o uint16) []byte {
	var tiff bytes.Buffer
	tiff.WriteString("MM\x00\x2a")
	binary.Write(&tiff, binary.BigEndian, uint32(8))
	binary.Write(&tiff, binary.BigEndian, uint16(1))
	binary.Write(&tiff, binary.BigEndian, []uint16{0x0112, 3})
	binary.Write(&tiff, binary.BigEndian, uint32(1))
	binary.Write(&tiff, binary.BigEndian, []uint16{o, 0})
	binary.Write(&tiff, binary.BigEndian, uint32(0))
	seg := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(jpg[:2])
	out.Write([]byte{0xFF, 0xE1})
	binary.Write(&out, binary.BigEndian, uint16(len(seg)+2))
	out.Write(seg)
	out.Write(jpg[2:])
	return out.Bytes()
}

func TestDecodeScaled(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4000, 1000))
	for x := 0; x < 2000; x++ {
		for y := 0; y < 1000; y++ {
			src.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, src, nil)

	img, err := decodeScaled(buf.Bytes(), thumbEdge)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != thumbEdge || b.Dy() != 120 {
		t.Fatalf("scaled to %v", b)
	}
	// 方向 6: 顺时针旋转 90 度, 宽高互换, 原来在左边的红色到了上面
	rot, err := decodeScaled(withOrientation(buf.Bytes(), 6), thumbEdge)
	if err != nil {
		t.Fatal(err)
	}
	if b := rot.Bounds(); b.Dx() != 120 || b.Dy() != thumbEdge {
		t.Fatalf("rotated to %v", b)
	}
	if r, g, _, _ := rot.At(60, 10).RGBA(); r < 0xc000 || g > 0x4000 {
		t.Fatal("rotation went the wrong way")
	}
	if jpegOrientation(buf.Bytes()) != 1 {
		t.Fatal("orientation without EXIF")
	}
}
