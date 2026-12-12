package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := &App{}
	if err := wails.Run(&options.App{
		Title: "明日方舟攻略助手", Width: 1280, Height: 850, MinWidth: 650, MinHeight: 560,
		BackgroundColour:   options.NewRGB(15, 20, 23),
		AssetServer:        &assetserver.Options{Assets: assets},
		OnStartup:          app.startup,
		OnDomReady:         app.startUpdater,
		OnShutdown:         app.shutdown,
		Bind:               []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "com.cnuo774.arknights-assistant"},
		Mac:                &mac.Options{TitleBar: mac.TitleBarDefault(), Appearance: mac.NSAppearanceNameDarkAqua},
	}); err != nil {
		log.Fatal(err)
	}
}
