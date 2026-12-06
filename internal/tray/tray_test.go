package tray

import (
	"encoding/binary"
	"testing"
)

func TestTrayIconICOValidHeader(t *testing.T) {
	data := trayIconICO()
	if len(data) < 62 {
		t.Fatalf("ICO payload too short: %d bytes", len(data))
	}

	reserved := binary.LittleEndian.Uint16(data[0:2])
	icoType := binary.LittleEndian.Uint16(data[2:4])
	count := binary.LittleEndian.Uint16(data[4:6])
	if reserved != 0 || icoType != 1 || count != 1 {
		t.Fatalf("invalid ICONDIR: reserved=%d type=%d count=%d", reserved, icoType, count)
	}

	width := data[6]
	height := data[7]
	bitCount := binary.LittleEndian.Uint16(data[12:14])
	bytesInRes := binary.LittleEndian.Uint32(data[14:18])
	offset := binary.LittleEndian.Uint32(data[18:22])
	if width != 32 || height != 32 || bitCount != 32 {
		t.Fatalf("unexpected icon dimensions: %dx%d %dbpp", width, height, bitCount)
	}
	if int(offset+bytesInRes) != len(data) {
		t.Fatalf("ICO size mismatch: offset(%d)+bytesInRes(%d) != len(%d)", offset, bytesInRes, len(data))
	}

	biSize := binary.LittleEndian.Uint32(data[offset : offset+4])
	biWidth := int32(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
	biHeight := int32(binary.LittleEndian.Uint32(data[offset+8 : offset+12]))
	if biSize != 40 || biWidth != 32 || biHeight != 64 {
		t.Fatalf("invalid BITMAPINFOHEADER: size=%d width=%d height=%d", biSize, biWidth, biHeight)
	}
}

func TestToggleLabelsAndQuitBeforeStart(t *testing.T) {
	if got := toggleMenuLabel(true); got != "Stop Proxy" {
		t.Fatalf("expected Stop Proxy, got %q", got)
	}
	if got := toggleMenuLabel(false); got != "Start Proxy" {
		t.Fatalf("expected Start Proxy, got %q", got)
	}

	// Calling Quit and SetProxyRunning before Start must be safe and non-panicking.
	ctrl := New(Callbacks{})
	ctrl.SetProxyRunning(true)
	ctrl.Quit()
}
