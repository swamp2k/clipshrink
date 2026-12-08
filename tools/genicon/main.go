package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func main() {
	sizes := []int{16, 32, 48, 256}
	pngs := make([][]byte, len(sizes))
	for i, sz := range sizes {
		pngs[i] = renderIconPNG(sz)
	}

	if err := os.MkdirAll("assets", 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join("assets", "icon.png"), pngs[len(pngs)-1], 0o644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join("assets", "icon.ico"), buildICO(sizes, pngs), 0o644); err != nil {
		panic(err)
	}

	syso := buildRsrcSysoAMD64(sizes, pngs)
	targets := []string{
		filepath.Join("cmd", "clipshrink-gui", "rsrc_windows_amd64.syso"),
		filepath.Join("cmd", "clipshrink-cli", "rsrc_windows_amd64.syso"),
	}
	for _, t := range targets {
		if err := os.WriteFile(t, syso, 0o644); err != nil {
			panic(err)
		}
		fmt.Printf("wrote %s (%d bytes)\n", t, len(syso))
	}
}

func renderIconPNG(size int) []byte {
	// 2x supersampling for crisp anti-aliased edges
	ss := size * 2
	hi := image.NewNRGBA(image.Rect(0, 0, ss, ss))

	bg := color.NRGBA{R: 15, G: 23, B: 42, A: 255}
	border := color.NRGBA{R: 51, G: 65, B: 85, A: 255}
	emerald := color.NRGBA{R: 16, G: 185, B: 129, A: 255}
	cyan := color.NRGBA{R: 56, G: 189, B: 248, A: 255}

	fSize := float64(ss)
	radius := fSize * 0.22
	borderW := math.Max(2.0, fSize*0.04)

	for y := 0; y < ss; y++ {
		for x := 0; x < ss; x++ {
			fx := float64(x) + 0.5
			fy := float64(y) + 0.5
			if !inRoundedRect(fx, fy, fSize, fSize, radius) {
				continue
			}
			if !inRoundedRect(fx-borderW, fy-borderW, fSize-2*borderW, fSize-2*borderW, math.Max(1, radius-borderW)) {
				hi.SetNRGBA(x, y, border)
			} else {
				hi.SetNRGBA(x, y, bg)
			}
		}
	}

	cx := fSize / 2.0
	cy := fSize / 2.0
	stroke := math.Max(2.2, fSize*0.085)

	// Center cyan compression bar
	barHalfW := fSize * 0.26
	barHalfH := stroke * 0.52
	for y := 0; y < ss; y++ {
		for x := 0; x < ss; x++ {
			fx := float64(x) + 0.5
			fy := float64(y) + 0.5
			if math.Abs(fx-cx) <= barHalfW && math.Abs(fy-cy) <= barHalfH {
				hi.SetNRGBA(x, y, cyan)
			}
		}
	}

	// Top & bottom inward emerald chevrons
	chevW := fSize * 0.20
	chevH := fSize * 0.14
	topApexY := cy - fSize*0.10
	botApexY := cy + fSize*0.10

	for y := 0; y < ss; y++ {
		for x := 0; x < ss; x++ {
			fx := float64(x) + 0.5
			fy := float64(y) + 0.5
			if distToSegment(fx, fy, cx-chevW, topApexY-chevH, cx, topApexY) <= stroke*0.55 ||
				distToSegment(fx, fy, cx+chevW, topApexY-chevH, cx, topApexY) <= stroke*0.55 ||
				distToSegment(fx, fy, cx-chevW, botApexY+chevH, cx, botApexY) <= stroke*0.55 ||
				distToSegment(fx, fy, cx+chevW, botApexY+chevH, cx, botApexY) <= stroke*0.55 {
				hi.SetNRGBA(x, y, emerald)
			}
		}
	}

	// Downsample 2x2
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					c := hi.NRGBAAt(x*2+dx, y*2+dy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
				}
			}
			out.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r / 4),
				G: uint8(g / 4),
				B: uint8(b / 4),
				A: uint8(a / 4),
			})
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, out)
	return buf.Bytes()
}

func inRoundedRect(x, y, w, h, r float64) bool {
	if x < 0 || y < 0 || x > w || y > h {
		return false
	}
	if x < r && y < r {
		return (x-r)*(x-r)+(y-r)*(y-r) <= r*r
	}
	if x > w-r && y < r {
		return (x-(w-r))*(x-(w-r))+(y-r)*(y-r) <= r*r
	}
	if x < r && y > h-r {
		return (x-r)*(x-r)+(y-(h-r))*(y-(h-r)) <= r*r
	}
	if x > w-r && y > h-r {
		return (x-(w-r))*(x-(w-r))+(y-(h-r))*(y-(h-r)) <= r*r
	}
	return true
}

func distToSegment(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

func buildICO(sizes []int, pngs [][]byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + 16*len(sizes))
	for i, sz := range sizes {
		var w, h byte
		if sz < 256 {
			w, h = byte(sz), byte(sz)
		}
		buf.WriteByte(w)
		buf.WriteByte(h)
		buf.WriteByte(0)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngs[i])))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(pngs[i]))
	}
	for _, p := range pngs {
		buf.Write(p)
	}
	return buf.Bytes()
}

// buildRsrcSysoAMD64 builds a minimal AMD64 COFF .rsrc object containing RT_ICON (3) and RT_GROUP_ICON (14).
func buildRsrcSysoAMD64(sizes []int, pngs [][]byte) []byte {
	nIcons := len(sizes)

	// Build GRPICONDIR + nIcons * GRPICONDIRENTRY (6 + 14*nIcons bytes)
	var grp bytes.Buffer
	_ = binary.Write(&grp, binary.LittleEndian, uint16(0))
	_ = binary.Write(&grp, binary.LittleEndian, uint16(1))
	_ = binary.Write(&grp, binary.LittleEndian, uint16(nIcons))
	for i, sz := range sizes {
		var w, h byte
		if sz < 256 {
			w, h = byte(sz), byte(sz)
		}
		grp.WriteByte(w)
		grp.WriteByte(h)
		grp.WriteByte(0)
		grp.WriteByte(0)
		_ = binary.Write(&grp, binary.LittleEndian, uint16(1))
		_ = binary.Write(&grp, binary.LittleEndian, uint16(32))
		_ = binary.Write(&grp, binary.LittleEndian, uint32(len(pngs[i])))
		_ = binary.Write(&grp, binary.LittleEndian, uint16(i+1))
	}
	grpBytes := grp.Bytes()

	// Layout .rsrc section:
	// 1. Root dir: 16 + 2*8 = 32 bytes (Type 3, Type 14)
	// 2. Type 3 (RT_ICON) dir: 16 + nIcons*8
	// 3. Type 14 (RT_GROUP_ICON) dir: 16 + 1*8 = 24
	// 4. (nIcons + 1) Lang dirs: each 16 + 1*8 = 24
	// 5. (nIcons + 1) IMAGE_RESOURCE_DATA_ENTRY: each 16 bytes
	// 6. Raw data (4-byte aligned): pngs[0..n-1] + grpBytes
	rootOff := uint32(0)
	type3Off := rootOff + 32
	type14Off := type3Off + uint32(16+nIcons*8)
	langOffs := make([]uint32, nIcons+1)
	cur := type14Off + 24
	for i := 0; i < nIcons+1; i++ {
		langOffs[i] = cur
		cur += 24
	}
	dataEntryOffs := make([]uint32, nIcons+1)
	for i := 0; i < nIcons+1; i++ {
		dataEntryOffs[i] = cur
		cur += 16
	}

	rawOffs := make([]uint32, nIcons+1)
	for i := 0; i < nIcons; i++ {
		rawOffs[i] = cur
		cur += uint32((len(pngs[i]) + 3) &^ 3)
	}
	rawOffs[nIcons] = cur
	cur += uint32((len(grpBytes) + 3) &^ 3)

	rsrc := make([]byte, cur)
	writeDir := func(off uint32, entries [][2]uint32) {
		binary.LittleEndian.PutUint16(rsrc[off+14:], uint16(len(entries)))
		for i, e := range entries {
			eo := off + 16 + uint32(i*8)
			binary.LittleEndian.PutUint32(rsrc[eo:], e[0])
			binary.LittleEndian.PutUint32(rsrc[eo+4:], e[1])
		}
	}

	// Root: Type 3 (RT_ICON), Type 14 (RT_GROUP_ICON)
	writeDir(rootOff, [][2]uint32{
		{3, 0x80000000 | type3Off},
		{14, 0x80000000 | type14Off},
	})
	// Type 3 -> IDs 1..nIcons
	t3Entries := make([][2]uint32, nIcons)
	for i := 0; i < nIcons; i++ {
		t3Entries[i] = [2]uint32{uint32(i + 1), 0x80000000 | langOffs[i]}
	}
	writeDir(type3Off, t3Entries)
	// Type 14 -> ID 1
	writeDir(type14Off, [][2]uint32{
		{1, 0x80000000 | langOffs[nIcons]},
	})
	// Lang dirs (0x0409)
	for i := 0; i < nIcons+1; i++ {
		writeDir(langOffs[i], [][2]uint32{
			{0x0409, dataEntryOffs[i]},
		})
	}
	// Data entries + raw payloads
	for i := 0; i < nIcons; i++ {
		eo := dataEntryOffs[i]
		binary.LittleEndian.PutUint32(rsrc[eo:], rawOffs[i])
		binary.LittleEndian.PutUint32(rsrc[eo+4:], uint32(len(pngs[i])))
		copy(rsrc[rawOffs[i]:], pngs[i])
	}
	eo := dataEntryOffs[nIcons]
	binary.LittleEndian.PutUint32(rsrc[eo:], rawOffs[nIcons])
	binary.LittleEndian.PutUint32(rsrc[eo+4:], uint32(len(grpBytes)))
	copy(rsrc[rawOffs[nIcons]:], grpBytes)

	// COFF Header (20) + Section Header (40) + .rsrc + Relocs (10*(nIcons+1)) + Symbol (18) + StringTable (4)
	nRelocs := nIcons + 1
	secDataOff := uint32(20 + 40)
	relocOff := secDataOff + uint32(len(rsrc))
	symOff := relocOff + uint32(nRelocs*10)

	var out bytes.Buffer
	// COFF File Header
	_ = binary.Write(&out, binary.LittleEndian, uint16(0x8664)) // IMAGE_FILE_MACHINE_AMD64
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))      // NumberOfSections
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))      // TimeDateStamp
	_ = binary.Write(&out, binary.LittleEndian, symOff)         // PointerToSymbolTable
	_ = binary.Write(&out, binary.LittleEndian, uint32(1))      // NumberOfSymbols
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))      // SizeOfOptionalHeader
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))      // Characteristics

	// Section Header (.rsrc)
	var secName [8]byte
	copy(secName[:], ".rsrc")
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))          // VirtualSize
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))          // VirtualAddress
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(rsrc)))  // SizeOfRawData
	_ = binary.Write(&out, binary.LittleEndian, secDataOff)         // PointerToRawData
	_ = binary.Write(&out, binary.LittleEndian, relocOff)           // PointerToRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))          // PointerToLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint16(nRelocs))    // NumberOfRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))          // NumberOfLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x40000040)) // INITIALIZED_DATA | MEM_READ

	// Section Data
	out.Write(rsrc)

	// Relocations (IMAGE_REL_AMD64_ADDR32NB = 0x0003)
	for i := 0; i < nRelocs; i++ {
		_ = binary.Write(&out, binary.LittleEndian, dataEntryOffs[i])
		_ = binary.Write(&out, binary.LittleEndian, uint32(0)) // SymbolTableIndex 0 (.rsrc)
		_ = binary.Write(&out, binary.LittleEndian, uint16(0x0003))
	}

	// Symbol Table (18 bytes): .rsrc section symbol
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0)) // Value
	_ = binary.Write(&out, binary.LittleEndian, int16(1))  // SectionNumber (1-based)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0)) // Type
	out.WriteByte(3)                                       // StorageClass = IMAGE_SYM_CLASS_STATIC
	out.WriteByte(0)                                       // NumberOfAuxSymbols

	// String Table (4 bytes = length 4)
	_ = binary.Write(&out, binary.LittleEndian, uint32(4))

	return out.Bytes()
}
