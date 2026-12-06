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

func distance(x, y, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := math.Max(0, math.Min(1, ((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-ax-t*dx, y-ay-t*dy)
}

func icon(size int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	segments := [][4]float64{{16, 22, 48, 22}, {39, 13, 48, 22}, {48, 22, 39, 31}, {48, 42, 16, 42}, {25, 33, 16, 42}, {16, 42, 25, 51}}
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, a float64
			for sy := 0; sy < 4; sy++ {
				for sx := 0; sx < 4; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/4) * 64 / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/4) * 64 / float64(size)
					cx, cy := math.Max(14, math.Min(50, x)), math.Max(14, math.Min(50, y))
					if math.Hypot(x-cx, y-cy) > 14 {
						continue
					}
					c := color.NRGBA{23, 37, 54, 255}
					for i, s := range segments {
						if distance(x, y, s[0], s[1], s[2], s[3]) <= 2.5 {
							if i < 3 {
								c = color.NRGBA{98, 204, 230, 255}
							} else {
								c = color.NRGBA{164, 183, 255, 255}
							}
						}
					}
					r += float64(c.R)
					g += float64(c.G)
					b += float64(c.B)
					a++
				}
			}
			if a > 0 {
				out.SetNRGBA(px, py, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(a / 16 * 255)})
			}
		}
	}
	return out
}

func main() {
	var large bytes.Buffer
	if err := png.Encode(&large, icon(512)); err != nil {
		panic(err)
	}
	if err := os.WriteFile("build/appicon.png", large.Bytes(), 0644); err != nil {
		panic(err)
	}
	sizes := []int{16, 32, 48, 64, 128, 256}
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
