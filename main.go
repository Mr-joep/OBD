// CAN Monitor shows and saves live CAN bus traffic. With permission
// it also asks the engine control unit for data, from a read-only list.
package main

//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in build/winres.json --arch amd64

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"canmon/internal/about"
)

//go:embed frontend
var assets embed.FS

func main() {
	app := &App{}
	err := wails.Run(&options.App{
		Title:            about.Name,
		Width:            1100,
		Height:           720,
		MinWidth:         760,
		MinHeight:        420,
		BackgroundColour: options.NewRGB(20, 23, 28),
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
	})
	if err != nil {
		log.Fatal(err)
	}
}
