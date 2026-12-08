package gui

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
)

// TrayIconPNG generates a 32x32 PNG icon (dark slate badge with emerald shrink mark).
func TrayIconPNG() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	bg := color.NRGBA{R: 15, G: 23, B: 42, A: 255}       // #0f172a
	border := color.NRGBA{R: 51, G: 65, B: 85, A: 255}   // #334155
	emerald := color.NRGBA{R: 16, G: 185, B: 129, A: 255} // #10b981
	cyan := color.NRGBA{R: 56, G: 189, B: 248, A: 255}    // #38bdf8

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			// Rounded corners (radius 6)
			if isCornerCut(x, y, size, 6) {
				continue
			}
			if x == 1 || y == 1 || x == size-2 || y == size-2 {
				img.SetNRGBA(x, y, border)
			} else {
				img.SetNRGBA(x, y, bg)
			}
		}
	}

	// Draw inward-pointing compression chevrons (top-down & bottom-up)
	for i := 0; i < 6; i++ {
		// Top chevron pointing down
		yTop := 7 + i
		for dx := -i; dx <= i; dx++ {
			if abs(dx) >= i-1 {
				img.SetNRGBA(16+dx, yTop, emerald)
			}
		}
		// Bottom chevron pointing up
		yBot := 24 - i
		for dx := -i; dx <= i; dx++ {
			if abs(dx) >= i-1 {
				img.SetNRGBA(16+dx, yBot, emerald)
			}
		}
	}

	// Center compression bar
	for x := 8; x <= 23; x++ {
		img.SetNRGBA(x, 15, cyan)
		img.SetNRGBA(x, 16, cyan)
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// TrayIconICO wraps the 32x32 PNG payload in a valid Windows .ico container.
func TrayIconICO() []byte {
	pngData := TrayIconPNG()
	var buf bytes.Buffer

	// ICONDIR (6 bytes): reserved=0, type=1 (ICO), count=1
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))

	// ICONDIRENTRY (16 bytes)
	buf.WriteByte(32) // width
	buf.WriteByte(32) // height
	buf.WriteByte(0)  // color count
	buf.WriteByte(0)  // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngData)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(6+16))

	buf.Write(pngData)
	return buf.Bytes()
}

func isCornerCut(x, y, size, r int) bool {
	if x < r && y < r {
		dx, dy := r-x, r-y
		return dx*dx+dy*dy > r*r
	}
	if x >= size-r && y < r {
		dx, dy := x-(size-1-r), r-y
		return dx*dx+dy*dy > r*r
	}
	if x < r && y >= size-r {
		dx, dy := r-x, y-(size-1-r)
		return dx*dx+dy*dy > r*r
	}
	if x >= size-r && y >= size-r {
		dx, dy := x-(size-1-r), y-(size-1-r)
		return dx*dx+dy*dy > r*r
	}
	return false
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
