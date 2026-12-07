package tray

import _ "embed"

//go:embed icon.ico
var trayIcon []byte

func trayIconICO() []byte {
	return trayIcon
}
