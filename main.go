package main

import (
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/service"
	"github.com/NekoKlee/api-switch/internal/winframe"
	"embed"
	"log"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	paths, err := env.Resolve()
	if err != nil {
		log.Fatal("Unable to resolve safe configuration paths")
	}
	webview := filepath.Join(paths.Data, "webview")
	if env.Check(webview) != nil {
		log.Fatal("Unsafe WebView path")
	}
	app := &App{core: service.New(paths)}
	err = wails.Run(&options.App{
		Title: "API Switch", Frameless: true, Width: 1100, Height: 760, MinWidth: 760, MinHeight: 540,
		BackgroundColour: options.NewRGB(247, 248, 250),
		AssetServer:      &assetserver.Options{Assets: assets},
		Windows:          &windows.Options{WebviewUserDataPath: webview, WindowClassName: winframe.Class, DisablePinchZoom: true},
		OnStartup:        app.desktop, Bind: []interface{}{app},
	})
	if err != nil {
		log.Fatal("Unable to start API Switch")
	}
}
