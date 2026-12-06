package tray

import (
	"bytes"
	"encoding/binary"
)

// trayIconICO returns a valid 32x32 32-bit BGRA Windows .ico payload featuring
// a neutral dark badge with two opposing protocol-routing arrows.
func trayIconICO() []byte {
	const (
		width        = 32
		height       = 32
		xorRowBytes  = width * 4
		andRowBytes  = ((width + 31) / 32) * 4 // 4 bytes per row for 32px width
		xorSize      = xorRowBytes * height
		andSize      = andRowBytes * height
		headerSize   = 40
		imageBytes   = headerSize + xorSize + andSize
		imageOffset  = 6 + 16
		cornerRadius = 6
	)

	type rgba struct{ r, g, b, a uint8 }
	bg := rgba{23, 37, 54, 255}
	border := rgba{23, 37, 54, 255}
	forward := rgba{98, 204, 230, 255}
	backward := rgba{164, 183, 255, 255}

	pixels := make([]rgba, width*height)

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if !inRoundedRect(x, y, width, height, cornerRadius) {
				continue
			}
			if x == 0 || y == 0 || x == width-1 || y == height-1 ||
				!inRoundedRect(x-1, y-1, width-2, height-2, cornerRadius-1) {
				pixels[y*width+x] = border
			} else {
				pixels[y*width+x] = bg
			}
		}
	}

	for x := 8; x <= 24; x++ {
		for d := -1; d <= 1; d++ {
			pixels[(11+d)*width+x] = forward
			pixels[(21+d)*width+x] = backward
		}
	}
	for d := 0; d <= 5; d++ {
		for thickness := -1; thickness <= 1; thickness++ {
			pixels[(11-d+thickness)*width+24-d] = forward
			pixels[(11+d+thickness)*width+24-d] = forward
			pixels[(21-d+thickness)*width+8+d] = backward
			pixels[(21+d+thickness)*width+8+d] = backward
		}
	}

	var buf bytes.Buffer
	buf.Grow(imageOffset + imageBytes)

	// ICONDIR (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // Reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // Type = 1 (ICO)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // Count = 1

	// ICONDIRENTRY (16 bytes)
	buf.WriteByte(byte(width))
	buf.WriteByte(byte(height))
	buf.WriteByte(0)                                                // ColorCount
	buf.WriteByte(0)                                                // Reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))          // Planes
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))         // BitCount
	_ = binary.Write(&buf, binary.LittleEndian, uint32(imageBytes)) // BytesInRes
	_ = binary.Write(&buf, binary.LittleEndian, uint32(imageOffset))

	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(headerSize))      // biSize
	_ = binary.Write(&buf, binary.LittleEndian, int32(width))            // biWidth
	_ = binary.Write(&buf, binary.LittleEndian, int32(height*2))         // biHeight (XOR + AND)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))               // biPlanes
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))              // biBitCount
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))               // biCompression (BI_RGB)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(xorSize+andSize)) // biSizeImage
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))                // biXPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))                // biYPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))               // biClrUsed
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))               // biClrImportant

	// XOR mask: bottom-up BGRA pixels.
	for y := height - 1; y >= 0; y-- {
		for x := 0; x < width; x++ {
			p := pixels[y*width+x]
			buf.WriteByte(p.b)
			buf.WriteByte(p.g)
			buf.WriteByte(p.r)
			buf.WriteByte(p.a)
		}
	}

	// AND mask: bottom-up 1bpp transparency mask (1 = transparent, 0 = opaque).
	for y := height - 1; y >= 0; y-- {
		var row [andRowBytes]byte
		for x := 0; x < width; x++ {
			if pixels[y*width+x].a == 0 {
				row[x/8] |= 1 << uint(7-(x%8))
			}
		}
		buf.Write(row[:])
	}

	return buf.Bytes()
}

func inRoundedRect(x, y, w, h, r int) bool {
	if x < 0 || y < 0 || x >= w || y >= h {
		return false
	}
	if x < r && y < r {
		dx, dy := r-x, r-y
		return dx*dx+dy*dy <= r*r
	}
	if x >= w-r && y < r {
		dx, dy := x-(w-r-1), r-y
		return dx*dx+dy*dy <= r*r
	}
	if x < r && y >= h-r {
		dx, dy := r-x, y-(h-r-1)
		return dx*dx+dy*dy <= r*r
	}
	if x >= w-r && y >= h-r {
		dx, dy := x-(w-r-1), y-(h-r-1)
		return dx*dx+dy*dy <= r*r
	}
	return true
}
