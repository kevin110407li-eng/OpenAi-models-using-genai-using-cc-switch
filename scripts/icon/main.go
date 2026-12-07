// Regenerate desktop assets with: go run ./scripts/icon
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

type point struct{ x, y float64 }

type stroke struct{ start, end point }

func (s stroke) covers(x, y, radius float64) bool {
	dx, dy := s.end.x-s.start.x, s.end.y-s.start.y
	t := ((x-s.start.x)*dx + (y-s.start.y)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	x, y = x-s.start.x-t*dx, y-s.start.y-t*dy
	return x*x+y*y <= radius*radius
}

func gradient(start, end color.NRGBA, t float64) color.NRGBA {
	t = math.Max(0, math.Min(1, t))
	channel := func(a, b uint8) uint8 { return uint8(math.Round(float64(a)*(1-t) + float64(b)*t)) }
	return color.NRGBA{R: channel(start.R, end.R), G: channel(start.G, end.G), B: channel(start.B, end.B), A: 255}
}

func icon(size int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	arrows := [...]stroke{
		{point{15, 22}, point{49, 22}},
		{point{41, 14}, point{49, 22}},
		{point{49, 22}, point{41, 30}},
		{point{49, 42}, point{15, 42}},
		{point{23, 34}, point{15, 42}},
		{point{15, 42}, point{23, 50}},
	}
	const samples = 8
	pixelScale := 64 / float64(size)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, a float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/samples) * pixelScale
					y := (float64(py) + (float64(sy)+0.5)/samples) * pixelScale
					cx, cy := math.Max(15, math.Min(49, x)), math.Max(15, math.Min(49, y))
					corner := math.Hypot(x-cx, y-cy)
					if corner > 14 {
						continue
					}
					t := (x + y) / 128
					c := gradient(color.NRGBA{42, 44, 84, 255}, color.NRGBA{13, 12, 30, 255}, t)
					if corner > 12.5 {
						c = gradient(color.NRGBA{117, 130, 181, 255}, color.NRGBA{62, 49, 105, 255}, t)
					}
					for _, arrowStroke := range arrows {
						if arrowStroke.covers(x, y, 3) {
							c = color.NRGBA{255, 255, 255, 255}
							break
						}
					}
					r += float64(c.R)
					g += float64(c.G)
					b += float64(c.B)
					a++
				}
			}
			if a > 0 {
				out.SetNRGBA(px, py, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(math.Round(a * 255 / (samples * samples)))})
			}
		}
	}
	return out
}

func main() {
	var large bytes.Buffer
	if err := png.Encode(&large, icon(1024)); err != nil {
		panic(err)
	}
	if err := os.WriteFile("build/appicon.png", large.Bytes(), 0644); err != nil {
		panic(err)
	}
	var web bytes.Buffer
	if err := png.Encode(&web, icon(128)); err != nil {
		panic(err)
	}
	if err := os.WriteFile("frontend/public/icon.png", web.Bytes(), 0644); err != nil {
		panic(err)
	}
	if err := os.WriteFile("internal/tray/icon.ico", trayICO(icon(32)), 0644); err != nil {
		panic(err)
	}
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	frames := make([][]byte, len(sizes))
	for i, size := range sizes {
		var frame bytes.Buffer
		if err := png.Encode(&frame, icon(size)); err != nil {
			panic(err)
		}
		frames[i] = frame.Bytes()
	}
	var ico bytes.Buffer
	write := func(v any) {
		if err := binary.Write(&ico, binary.LittleEndian, v); err != nil {
			panic(err)
		}
	}
	write(uint16(0))
	write(uint16(1))
	write(uint16(len(sizes)))
	offset := 6 + 16*len(sizes)
	for i, size := range sizes {
		ico.Write([]byte{byte(size % 256), byte(size % 256), 0, 0})
		write(uint16(1))
		write(uint16(32))
		write(uint32(len(frames[i])))
		write(uint32(offset))
		offset += len(frames[i])
	}
	for _, frame := range frames {
		ico.Write(frame)
	}
	if err := os.WriteFile("build/windows/icon.ico", ico.Bytes(), 0644); err != nil {
		panic(err)
	}
}

// The tray loader uses a single 32-bit Windows bitmap with an AND mask.
func trayICO(img *image.NRGBA) []byte {
	const size = 32
	const offset = 22
	const header = 40
	const pixelBytes = size * size * 4
	const maskStride = size / 8
	data := make([]byte, offset+header+pixelBytes+maskStride*size)
	order := binary.LittleEndian
	order.PutUint16(data[2:], 1)
	order.PutUint16(data[4:], 1)
	data[6], data[7] = size, size
	order.PutUint16(data[10:], 1)
	order.PutUint16(data[12:], 32)
	order.PutUint32(data[14:], uint32(len(data)-offset))
	order.PutUint32(data[18:], offset)
	order.PutUint32(data[offset:], header)
	order.PutUint32(data[offset+4:], size)
	order.PutUint32(data[offset+8:], size*2)
	order.PutUint16(data[offset+12:], 1)
	order.PutUint16(data[offset+14:], 32)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := img.NRGBAAt(x, size-1-y)
			i := offset + header + 4*(y*size+x)
			data[i], data[i+1], data[i+2], data[i+3] = c.B, c.G, c.R, c.A
			if c.A == 0 {
				data[offset+header+pixelBytes+y*maskStride+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return data
}
