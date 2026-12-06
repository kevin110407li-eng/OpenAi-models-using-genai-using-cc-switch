package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	err := wails.Run(&options.App{
		Title:            "GenAI → OpenAI Proxy",
		Width:            1080,
		Height:           720,
		MinWidth:         920,
		MinHeight:        620,
		BackgroundColour: options.NewRGBA(15, 23, 42, 255),
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
			Theme:                windows.Dark,
			CustomTheme: &windows.ThemeSettings{
				DarkModeTitleBar:         windows.RGB(15, 23, 42),
				DarkModeTitleBarInactive: windows.RGB(15, 23, 42),
				DarkModeTitleText:        windows.RGB(241, 245, 249),
				DarkModeBorder:           windows.RGB(30, 41, 59),
			},
			ResizeDebounceMS: 16,
		},
	})
	if err != nil {
		log.Fatalf("wails runtime error: %v", err)
	}
}
